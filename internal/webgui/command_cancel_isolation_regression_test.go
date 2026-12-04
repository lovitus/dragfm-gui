//go:build !windows

package webgui

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lovitus/dragfm-gui/internal/config"
	"github.com/lovitus/dragfm-gui/internal/endpoint"
)

// A real child command, SSH/SFTP transport and OS PTY share the production
// workspace. Only the command's next real reply is held; cancellation must
// close its owned transport without invalidating the displayed endpoint or
// the copy that was already waiting for this command to finish.
func TestQueuedSSHCommandCancellationKeepsWorkspaceAndPendingTransfer(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	profile := "printf '%s' \"${BASH_SOURCE[1]}\" > \"$HOME/fixture-startup-path\"\nstty -echo\nPS1='cancel-fixture> '\n"
	if err := os.WriteFile(filepath.Join(home, ".bash_profile"), []byte(profile), 0600); err != nil {
		t.Fatal(err)
	}
	address, pin := passwordRouteFixture(t, "cancel-fixture-password", nil, lockFixtureCommand(home, false), lockFixtureCommand(home, true))
	gated, pauseNext := paneWireGate(t, address, 45*time.Second)
	app := unlockedTestApp(t)
	events := make(chan outputJobWire, 1024)
	prompts := make(chan terminalCWDModel, 16)
	terminal := make(chan terminalDataModel, 128)
	app.mu.Lock()
	app.document.Hosts = []config.Host{{ID: "cancel-ssh", Name: "cancel-ssh", RouteSpec: fmt.Sprintf("tester:cancel-fixture-password@%s", gated), HopFingerprints: []string{pin}, LastDirectory: home, Shell: "/bin/bash"}}
	app.eventSink = func(name string, value any) {
		switch name {
		case "job:update":
			events <- commandWire(value)
		case "terminal:cwd":
			prompts <- value.(terminalCWDModel)
		case "terminal:data":
			terminal <- value.(terminalDataModel)
		case "challenge":
			challenge := value.(ChallengeModel)
			app.ResolveChallenge(challenge.ID, false, "", false)
		}
	}
	app.mu.Unlock()
	listing, err := app.ChangeEndpoint(RightPane, "cancel-ssh", "本机", 1)
	if err != nil {
		t.Fatal(err)
	}
	pane, err := app.pane(RightPane)
	if err != nil {
		t.Fatal(err)
	}
	remote, ok := pane.endpoint.(*endpoint.Remote)
	if !ok || remote.SFTPError() != nil {
		t.Fatal("fixture did not establish a real SSH/SFTP browsing endpoint")
	}
	t.Cleanup(func() { _ = remote.Close() })
	terminalID, err := app.StartTerminal(RightPane, home, 24, 80, listing.ConnectionID)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.TerminalReady(terminalID); err != nil {
		t.Fatal(err)
	}
	select {
	case prompt := <-prompts:
		if prompt.Session != terminalID || prompt.Path != home {
			t.Fatal("real PTY did not report the fixture directory")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("real PTY did not become ready")
	}
	startup, err := os.ReadFile(filepath.Join(home, "fixture-startup-path"))
	if err != nil {
		t.Fatal(err)
	}
	rcPath := string(startup)
	startupDirectory := filepath.Dir(rcPath)
	if !filepath.IsAbs(rcPath) || filepath.Base(rcPath) != "bashrc" || !strings.HasPrefix(filepath.Base(startupDirectory), ".dragfm-shell-") {
		t.Fatal("real shell did not identify its owned startup file")
	}
	// The old behavior deliberately kills this shared transport. Retain an
	// exact cleanup path even when the production PTY cannot remove its file.
	t.Cleanup(func() {
		app.CloseTerminal(terminalID)
		_ = os.Remove(rcPath)
		_ = os.Remove(startupDirectory)
	})
	awaitTerminal := func(want string) {
		t.Helper()
		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
		var observed strings.Builder
		for {
			select {
			case chunk := <-terminal:
				if chunk.Session != terminalID {
					t.Fatal("terminal output came from a replacement session")
				}
				decoded, err := base64.StdEncoding.DecodeString(chunk.Data)
				if err != nil {
					t.Fatal(err)
				}
				observed.Write(decoded)
				if strings.Contains(observed.String(), want) && strings.HasSuffix(observed.String(), "cancel-fixture> ") {
					return
				}
			case <-deadline.C:
				t.Fatal("original PTY did not deliver fresh command output and its next prompt")
			}
		}
	}
	// Drain the complete initial prompt before arming a next-write wire gate.
	// There are no frontend refreshes or outstanding browsing requests here.
	awaitTerminal("cancel-fixture> ")

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	if err := listener.(*net.TCPListener).SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// Reuse the existing real process gate. Its acknowledgements travel over
	// a separate fixture socket and cannot be held by the SSH reply gate.
	command := fmt.Sprintf("DRAGFM_COMMAND_OUTPUT_FIXTURE=%s %s -test.run=^TestQueuedCommandFixtureProcess$", shellQuote(listener.Addr().String()), shellQuote(executable))
	commandID, err := app.QueueCommand("右栏", command, listing.ConnectionID, home)
	if err != nil {
		t.Fatal(err)
	}
	control, err := listener.Accept()
	if err != nil {
		t.Fatal("real queued SSH child did not reach its control socket: ", err)
	}
	t.Cleanup(func() { _ = control.Close() })
	encoder, decoder := json.NewEncoder(control), json.NewDecoder(control)
	write := func(value string) {
		t.Helper()
		_ = control.SetDeadline(time.Now().Add(5 * time.Second))
		if err := encoder.Encode(commandFixtureStep{Stdout: []byte(value)}); err != nil {
			t.Fatal(err)
		}
		var acknowledged bool
		if err := decoder.Decode(&acknowledged); err != nil || !acknowledged {
			t.Fatal("real command child did not acknowledge its output")
		}
	}
	write("CANCEL_COMMAND_RUNNING\n")
	awaitCommandEvent(t, events, commandID, func(job outputJobWire) bool {
		return job.State == "running" && strings.Contains(job.Output, "CANCEL_COMMAND_RUNNING")
	})

	source := filepath.Join(t.TempDir(), "pending-copy.bin")
	content := []byte(strings.Repeat("queued-copy-after-ssh-cancel\n", 1024))
	if err := os.WriteFile(source, content, 0600); err != nil {
		t.Fatal(err)
	}
	preview, err := app.PrepareDrop(LeftPane, source, RightPane, home, testPaneConnection(t, app, LeftPane), listing.ConnectionID)
	if err != nil {
		t.Fatal(err)
	}
	copyID, err := app.QueueTransfer(TransferRequest{DropPreview: preview})
	if err != nil {
		t.Fatal(err)
	}
	awaitCommandEvent(t, events, copyID, func(job outputJobWire) bool { return job.State == "pending" })
	if _, err := os.Stat(preview.TargetPath); !os.IsNotExist(err) {
		t.Fatal("queued copy wrote its destination before the running command was cancelled")
	}

	pause := pauseNext()
	defer pause.resume()
	write("CANCEL_COMMAND_HELD_REPLY\n")
	select {
	case <-pause.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("command output did not reach the real SSH reply gate")
	}
	// No unrelated connection has performed I/O since the gate was armed.
	// Keep it closed through TERM/KILL/channel-close so only the transport
	// fallback can finish; a fixture deadline or setup failure is not red.
	app.CancelJob(commandID)
	cancelled := awaitCommandEvent(t, events, commandID, func(job outputJobWire) bool {
		return job.State == "cancelled" || job.State == "failed" || job.State == "succeeded"
	})
	if cancelled.State != "cancelled" || !strings.Contains(cancelled.Message, endpoint.ErrCommandExitUnconfirmed.Error()) || !strings.Contains(cancelled.Output, "CANCEL_COMMAND_RUNNING") {
		t.Fatal("command cancellation lost its unknown-exit error or live output")
	}
	if remote.IsClosed() {
		t.Fatal("SSH_COMMAND_CANCEL_CLOSED_WORKSPACE: cancelling the command closed the browsing/PTY endpoint retained by the pending copy")
	}
	// The owned child is stopped through its fixture control socket, never by
	// process-name matching. Release held bytes before any teardown waits.
	_ = control.Close()
	pause.resume()
	copyResult := awaitCommandEvent(t, events, copyID, func(job outputJobWire) bool {
		return job.State == "succeeded" || job.State == "failed" || job.State == "cancelled"
	})
	if copyResult.State != "succeeded" {
		t.Fatalf("pending copy failed after command cancellation: %s", copyResult.Message)
	}
	actual, err := os.ReadFile(preview.TargetPath)
	if err != nil || sha256.Sum256(actual) != sha256.Sum256(content) {
		t.Fatal("independent filesystem readback did not match the queued source SHA-256")
	}
	current, err := app.pane(RightPane)
	if err != nil || current.endpoint != remote || current.connection != listing.ConnectionID {
		t.Fatal("cancellation replaced the displayed connection instead of preserving it")
	}
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	probe := filepath.Join(home, "fresh-sftp.bin")
	writer, err := remote.CreateAtomic(ctx, probe, 0600)
	if err != nil {
		t.Fatal("original SFTP connection could not start a new write: ", err)
	}
	defer writer.Abort()
	if _, err := writer.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Commit(); err != nil {
		t.Fatal(err)
	}
	reader, err := remote.Open(ctx, probe)
	if err != nil {
		t.Fatal(err)
	}
	actual, err = io.ReadAll(reader)
	closeErr := reader.Close()
	if err != nil || closeErr != nil || sha256.Sum256(actual) != sha256.Sum256(content) {
		t.Fatal("fresh SFTP read/write on the original connection did not preserve content")
	}
	if err := app.TerminalInput(terminalID, "printf 'PTY_%s\\n' AFTER_CANCEL\n"); err != nil {
		t.Fatal(err)
	}
	awaitTerminal("PTY_AFTER_CANCEL\r\n")
	t.Log("real SSH cancellation retained its unknown-exit error; original SFTP and PTY accepted fresh I/O; the pending copy completed with matching SHA-256")
}
