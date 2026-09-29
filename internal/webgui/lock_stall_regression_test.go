//go:build !windows

package webgui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/lovitus/dragfm-gui/internal/config"
	"github.com/lovitus/dragfm-gui/internal/endpoint"
	"golang.org/x/crypto/ssh"
)

// The existing loopback SSH fixture delegates execution to an actual OS PTY.
// Neither the endpoint, the terminal Close, nor Lock is replaced by a fake.
func lockFixtureCommand(home string, usePTY bool) func(ssh.Channel, string) int {
	return func(channel ssh.Channel, command string) int {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		child := exec.CommandContext(ctx, "/bin/sh", "-c", command)
		child.Env = append(os.Environ(), "HOME="+home, "SHELL=/bin/bash", "TERM=xterm-256color")
		if !usePTY {
			child.Stdin, child.Stdout, child.Stderr = channel, channel, channel.Stderr()
			if err := child.Run(); err != nil {
				var exited *exec.ExitError
				if errors.As(err, &exited) {
					return exited.ExitCode()
				}
				return 255
			}
			return 0
		}
		file, err := pty.StartWithSize(child, &pty.Winsize{Rows: 24, Cols: 80})
		if err != nil {
			return 255
		}
		// StartWithSize's ioctl calls Fd(), which restores blocking I/O.
		// A blocked master Read then keeps the descriptor alive after Close,
		// preventing channel EOF from hanging up the idle fixture shell.
		// Follow creack/pty's nonblocking contract before starting either copy.
		if err := syscall.SetNonblock(int(file.Fd()), true); err != nil {
			_, _ = fmt.Fprintf(channel.Stderr(), "fixture PTY nonblocking setup: %v\n", err)
			_ = file.Close()
			_ = child.Process.Kill()
			_ = child.Wait()
			return 255
		}
		outputDone := make(chan struct{})
		go func() {
			_, _ = io.Copy(file, channel)
			_ = file.Close() // Channel EOF releases the real shell via PTY hangup.
		}()
		go func() { _, _ = io.Copy(channel, file); close(outputDone) }()
		err = child.Wait()
		_ = file.Close()
		<-outputDone
		// The owning SSH fixture sends the actual exit status and closes the
		// channel after this return, also releasing the stdin copier if needed.
		if err != nil {
			var exited *exec.ExitError
			if errors.As(err, &exited) {
				return exited.ExitCode()
			}
			return 255
		}
		return 0
	}
}

func TestLockCompletesWithStalledRemotePTYCleanup(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// BASH_SOURCE is shell-owned evidence that the generated startup file was
	// actually loaded, and supplies the exact fixture cleanup target.
	profile := "printf '%s' \"${BASH_SOURCE[1]}\" > \"$HOME/fixture-startup-path\"\nPS1='lock-fixture> '\n"
	if err := os.WriteFile(filepath.Join(home, ".bash_profile"), []byte(profile), 0600); err != nil {
		t.Fatal(err)
	}
	address, pin := passwordRouteFixture(t, "lock-fixture-password", nil, lockFixtureCommand(home, false), lockFixtureCommand(home, true))
	// The fault must outlive both the production 10+2-second close budget and
	// the test's designated failure boundary; the fixture deadline is not red.
	gated, pauseNext := paneWireGate(t, address, 45*time.Second)
	app := unlockedTestApp(t)
	prompts, challenges := make(chan terminalCWDModel, 8), make(chan ChallengeModel, 8)
	type withdrawal struct {
		id string
		at time.Time
	}
	withdrawals := make(chan withdrawal, 8)
	locked := make(chan struct{}, 8)
	app.mu.Lock()
	app.document.Hosts = []config.Host{
		{ID: "lock-pty", Name: "lock-pty", RouteSpec: fmt.Sprintf("tester:lock-fixture-password@%s", gated), HopFingerprints: []string{pin}, LastDirectory: home, Shell: "/bin/bash"},
		// A separate direct route asks a real TOFU question while the browsing
		// route's PTY is open. Its cancellation must not consume the wire gate.
		{ID: "lock-tofu", Name: "lock-tofu", RouteSpec: fmt.Sprintf("tester:lock-fixture-password@%s", address), LastDirectory: home},
	}
	app.eventSink = func(name string, value any) {
		switch name {
		case "terminal:cwd":
			prompts <- value.(terminalCWDModel)
		case "challenge":
			challenges <- value.(ChallengeModel)
		case "challenge:closed":
			withdrawals <- withdrawal{value.(map[string]string)["id"], time.Now()}
		case "locked":
			locked <- struct{}{}
		}
	}
	app.mu.Unlock()
	listing, err := app.ChangeEndpoint(LeftPane, "lock-pty", "本机", 1)
	if err != nil {
		t.Fatal(err)
	}
	pane, err := app.pane(LeftPane)
	if err != nil {
		t.Fatal(err)
	}
	remote, ok := pane.endpoint.(*endpoint.Remote)
	if !ok {
		t.Fatal("fixture did not publish a real SSH endpoint")
	}
	// Teardown forcibly releases the real socket even on old-code failure,
	// before unlockedTestApp's cleanup attempts a second Lock.
	t.Cleanup(func() { _ = remote.Close() })
	id, err := app.StartTerminal(LeftPane, home, 24, 80, listing.ConnectionID)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.TerminalReady(id); err != nil {
		t.Fatal(err)
	}
	select {
	case prompt := <-prompts:
		if prompt.Session != id || prompt.Path != home {
			t.Fatal("real PTY did not report the fixture working directory")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("real PTY did not produce its initial shell-owned prompt")
	}
	startup, err := os.ReadFile(filepath.Join(home, "fixture-startup-path"))
	if err != nil {
		t.Fatal("real shell did not record its generated startup file: ", err)
	}
	rcPath := string(startup)
	startupDirectory := filepath.Dir(rcPath)
	if !filepath.IsAbs(rcPath) || filepath.Base(rcPath) != "bashrc" || !strings.HasPrefix(filepath.Base(startupDirectory), ".dragfm-shell-") {
		t.Fatal("shell did not load a generated dragfm startup file")
	}
	if info, err := os.Stat(rcPath); err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		t.Fatal("actual remote startup file is missing or has unexpected permissions")
	}
	// Remove only the two verified fixture paths, never sweep remote /tmp.
	t.Cleanup(func() { _ = os.Remove(rcPath); _ = os.Remove(startupDirectory) })
	overview, err := app.GetConnectionOverview()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.QueueConnectionTest(ConnectionTestRequest{Kind: "ssh", ID: "lock-tofu", Revision: overview.Revision}); err != nil {
		t.Fatal(err)
	}
	var challenge ChallengeModel
	select {
	case challenge = <-challenges:
		if challenge.Kind != "confirm-host-key" {
			t.Fatal("queued route did not reach actual SSH fingerprint confirmation")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("queued SSH route did not produce a TOFU challenge")
	}
	pause := pauseNext()
	defer pause.resume()
	done := make(chan error, 1)
	started := time.Now()
	deadline := time.NewTimer(16 * time.Second)
	defer deadline.Stop()
	go func() { done <- app.Lock() }()
	select {
	case <-pause.entered:
	case err := <-done:
		t.Fatalf("Lock returned before the fixture held real cleanup response bytes: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("fixture did not hold the real PTY cleanup response")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("forced cleanup lost its timeout/uncertain-cleanup error: %v", err)
		}
	case <-deadline.C:
		// Release and join the original invocation BEFORE reporting red. A
		// package timeout or a hung cleanup is never accepted as the failure.
		pause.resume()
		_ = remote.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("fixture could not release the old Lock after resuming the wire")
		}
		t.Fatal("lock-pty-cleanup-budget-ignored: observed remote PTY cleanup prevented Lock from completing")
	}
	app.mu.RLock()
	cleared := app.locking && app.store == nil && len(app.password) == 0 && len(app.document.Hosts) == 0 && len(app.document.Keys) == 0 && len(app.panes) == 0 && len(app.navigation) == 0 && len(app.terminals) == 0 && len(app.challenges) == 0 && len(app.retired) == 0 && len(app.runtimePasswords) == 0 && len(app.sessionSSH) == 0
	app.mu.RUnlock()
	if !cleared {
		t.Fatal("Lock returned without clearing vault secrets, sessions, or endpoint bindings")
	}
	select {
	case <-locked:
	default:
		t.Fatal("Lock did not notify the UI after clearing sensitive state")
	}
	select {
	case event := <-withdrawals:
		if event.id != challenge.ID || event.at.Sub(started) > 3*time.Second {
			t.Fatal("locking did not immediately withdraw the outstanding TOFU prompt")
		}
	default:
		t.Fatal("locking suppressed challenge withdrawal")
	}
	if !remote.IsClosed() {
		t.Fatal("Lock did not close its collected SSH endpoint")
	}
	waited := make(chan struct{})
	go func() { _ = remote.SSHClient().Wait(); close(waited) }()
	select {
	case <-waited:
	case <-time.After(2 * time.Second):
		t.Fatal("the real SSH transport remained open after Lock returned")
	}
}
