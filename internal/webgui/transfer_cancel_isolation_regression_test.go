//go:build !windows

package webgui

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lovitus/dragfm-gui/internal/config"
	"github.com/lovitus/dragfm-gui/internal/endpoint"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type heldTransferPacket struct {
	kind byte
	id   uint32
	path string
}

// Only this fixture's payload READ/WRITE is held. The real SFTP server still
// handles every request against real files; SSH authentication, stat, machine
// identity, preflight and the persistent OS PTY are not substituted or stalled.
type transferPacketGate struct {
	kind        byte
	path        string
	writePrefix []byte
	claimed     atomic.Bool
	entered     chan heldTransferPacket
	release     chan struct{}
	once        sync.Once
}

func (g *transferPacketGate) resume() { g.once.Do(func() { close(g.release) }) }

type transferPacketChannel struct {
	ssh.Channel
	gate   *transferPacketGate
	frame  []byte
	opened string
}

func (c *transferPacketChannel) Read(data []byte) (int, error) {
	if len(data) == 0 {
		return 0, nil
	}
	if len(c.frame) == 0 {
		var header [4]byte
		if _, err := io.ReadFull(c.Channel, header[:]); err != nil {
			return 0, err
		}
		size := binary.BigEndian.Uint32(header[:])
		if size < 1 || size > 1<<20 {
			return 0, fmt.Errorf("invalid fixture SFTP frame size %d", size)
		}
		c.frame = make([]byte, 4+int(size))
		copy(c.frame, header[:])
		if _, err := io.ReadFull(c.Channel, c.frame[4:]); err != nil {
			return 0, err
		}
		kind := c.frame[4]
		if kind == 3 && len(c.frame) >= 13 { // SSH_FXP_OPEN
			length := int(binary.BigEndian.Uint32(c.frame[9:13]))
			if length > len(c.frame)-13 {
				return 0, fmt.Errorf("invalid fixture SFTP filename length")
			}
			c.opened = string(c.frame[13 : 13+length])
		}
		// Each payload channel has one open data file at a time. Match its
		// actual OPEN path, so identity-file reads cannot satisfy this gate.
		matches := c.opened == c.gate.path
		if kind == 6 && c.gate.kind == 6 { // SSH_FXP_WRITE into this operation's atomic file
			matches = filepath.Dir(c.opened) == c.gate.path && strings.HasPrefix(filepath.Base(c.opened), ".dragfm-partial-")
			// Overlap protection also writes a 32-byte token to a partial in
			// this directory before copy. Match the real payload's first block,
			// not that probe; all unmatched frames still reach the SFTP server.
			if len(c.frame) < 25 {
				return 0, fmt.Errorf("short fixture SFTP WRITE frame")
			}
			handleLength := int(binary.BigEndian.Uint32(c.frame[9:13]))
			if handleLength > len(c.frame)-25 {
				return 0, fmt.Errorf("invalid fixture SFTP WRITE handle length")
			}
			body := c.frame[13+handleLength:]
			offset := binary.BigEndian.Uint64(body[:8])
			length := int(binary.BigEndian.Uint32(body[8:12]))
			if length != len(body)-12 {
				return 0, fmt.Errorf("invalid fixture SFTP WRITE data length")
			}
			matches = matches && offset == 0 && len(c.gate.writePrefix) > 32 && bytes.HasPrefix(body[12:], c.gate.writePrefix)
		}
		if kind == c.gate.kind && len(c.frame) >= 9 && matches && c.gate.claimed.CompareAndSwap(false, true) {
			c.gate.entered <- heldTransferPacket{kind, binary.BigEndian.Uint32(c.frame[5:9]), c.opened}
			<-c.gate.release
		}
	}
	n := copy(data, c.frame)
	c.frame = c.frame[n:]
	return n, nil
}

func TestQueuedSFTPTransferCancellationKeepsWorkspaceAndPending(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	for _, direction := range []string{"remote-read", "remote-write"} {
		t.Run(direction, func(t *testing.T) {
			home, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			localRoot := filepath.Join(home, "local")
			remoteRoot := filepath.Join(home, "remote")
			for _, root := range []string{localRoot, remoteRoot} {
				for _, tree := range []string{"cancel-tree", "pending-tree"} {
					if err := os.MkdirAll(filepath.Join(root, tree), 0700); err != nil {
						t.Fatal(err)
					}
				}
			}
			fromPane, toPane := RightPane, LeftPane
			fromRoot, toRoot := remoteRoot, localRoot
			kind := byte(5) // SSH_FXP_READ
			gatePath := filepath.Join(remoteRoot, "cancel-tree", "payload.bin")
			if direction == "remote-write" {
				fromPane, toPane = LeftPane, RightPane
				fromRoot, toRoot = localRoot, remoteRoot
				kind, gatePath = 6, filepath.Join(remoteRoot, "cancel-tree")
			}
			content := []byte(strings.Repeat("cancelled-stream-source\n", 4096))
			pendingContent := []byte(strings.Repeat("pending-stream-survives\n", 1024))
			oldContent := []byte("existing target must survive cancellation\n")
			for path, value := range map[string][]byte{
				filepath.Join(fromRoot, "cancel-tree", "payload.bin"): content,
				filepath.Join(fromRoot, "pending-tree", "next.bin"):   pendingContent,
				filepath.Join(toRoot, "cancel-tree", "payload.bin"):   oldContent,
			} {
				if err := os.WriteFile(path, value, 0600); err != nil {
					t.Fatal(err)
				}
			}
			profile := "printf '%s' \"${BASH_SOURCE[1]}\" > \"$HOME/fixture-startup-path\"\nstty -echo\nPS1='transfer-fixture> '\n"
			if err := os.WriteFile(filepath.Join(home, ".bash_profile"), []byte(profile), 0600); err != nil {
				t.Fatal(err)
			}
			gate := &transferPacketGate{kind: kind, path: gatePath, writePrefix: content[:64], entered: make(chan heldTransferPacket, 1), release: make(chan struct{})}
			defer gate.resume() // release before fixture cleanup joins its server
			serveSFTP := func(channel ssh.Channel, _ string) int {
				server, err := sftp.NewServer(&transferPacketChannel{Channel: channel, gate: gate})
				if err != nil {
					return 255
				}
				defer server.Close()
				_ = server.Serve()
				return 0
			}
			address, pin := passwordRouteFixture(t, "transfer-fixture-password", nil, lockFixtureCommand(home, false), lockFixtureCommand(home, true), serveSFTP)
			app := unlockedTestApp(t)
			events := make(chan outputJobWire, 1024)
			terminal := make(chan terminalDataModel, 128)
			prompts := make(chan terminalCWDModel, 16)
			app.mu.Lock()
			app.document.Hosts = []config.Host{{ID: "transfer-ssh", Name: "transfer-ssh", RouteSpec: fmt.Sprintf("tester:transfer-fixture-password@%s", address), HopFingerprints: []string{pin}, LastDirectory: home, Shell: "/bin/bash"}}
			app.eventSink = func(name string, value any) {
				switch name {
				case "job:update":
					events <- commandWire(value)
				case "terminal:data":
					terminal <- value.(terminalDataModel)
				case "terminal:cwd":
					prompts <- value.(terminalCWDModel)
				case "challenge":
					challenge := value.(ChallengeModel)
					// The current local↔SSH plan includes encrypted-stream and
					// ncat-tar listener candidates before the controller relay.
					// Approve only their listener risk so each candidate can
					// perform its normal destination-conflict check and fall
					// through to the SFTP relay exercised by this cancellation
					// fixture. Other optional risk classes, especially Hans,
					// must be skipped rather than declined. A decline means the
					// user cancelled the whole task and correctly stops strategy
					// execution before the controller relay.
					accepted := challenge.Kind == "confirm" && strings.Contains(challenge.Title+"\n"+challenge.Message, "监听")
					if accepted {
						app.ResolveChallenge(challenge.ID, true, "", false)
					} else if challenge.AllowSkip {
						app.SkipChallenge(challenge.ID)
					} else {
						app.ResolveChallenge(challenge.ID, false, "", false)
					}
				}
			}
			app.mu.Unlock()
			listing, err := app.ChangeEndpoint(RightPane, "transfer-ssh", "本机", 1)
			if err != nil {
				t.Fatal(err)
			}
			pane, err := app.pane(RightPane)
			if err != nil {
				t.Fatal(err)
			}
			remote, ok := pane.endpoint.(*endpoint.Remote)
			if !ok || remote.SFTPError() != nil {
				t.Fatal("fixture did not establish real SSH/SFTP")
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
					t.Fatal("original PTY reported an unexpected directory")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("original PTY did not become ready")
			}
			startup, err := os.ReadFile(filepath.Join(home, "fixture-startup-path"))
			if err != nil {
				t.Fatal(err)
			}
			rcPath := string(startup)
			if !filepath.IsAbs(rcPath) || filepath.Base(rcPath) != "bashrc" || !strings.HasPrefix(filepath.Base(filepath.Dir(rcPath)), ".dragfm-shell-") {
				t.Fatal("fixture shell did not identify its actual owned startup file")
			}
			t.Cleanup(func() { app.CloseTerminal(terminalID); _ = os.Remove(rcPath); _ = os.Remove(filepath.Dir(rcPath)) })
			awaitPTY := func(marker string) {
				t.Helper()
				deadline := time.NewTimer(5 * time.Second)
				defer deadline.Stop()
				var output strings.Builder
				for {
					select {
					case chunk := <-terminal:
						if chunk.Session != terminalID {
							t.Fatal("output came from a replacement PTY")
						}
						data, err := base64.StdEncoding.DecodeString(chunk.Data)
						if err != nil {
							t.Fatal(err)
						}
						output.Write(data)
						if strings.Contains(output.String(), marker) && strings.HasSuffix(output.String(), "transfer-fixture> ") {
							return
						}
					case <-deadline.C:
						t.Fatal("original PTY did not deliver fresh output and its complete prompt")
					}
				}
			}
			awaitPTY("transfer-fixture> ")
			previews := make([]DropPreview, 2)
			for i, tree := range []string{"cancel-tree", "pending-tree"} {
				previews[i], err = app.PrepareDrop(fromPane, filepath.Join(fromRoot, tree), toPane, toRoot, testPaneConnection(t, app, fromPane), testPaneConnection(t, app, toPane))
				if err != nil || !previews[i].Conflict {
					t.Fatalf("real directory-merge preview not established: %v", err)
				}
			}
			firstID, err := app.QueueTransfer(TransferRequest{DropPreview: previews[0], Overwrite: true})
			if err != nil {
				t.Fatal(err)
			}
			select {
			case held := <-gate.entered:
				if held.kind != kind || held.id == 0 {
					t.Fatal("gate did not observe the designated real SFTP data request")
				}
			case <-time.After(45 * time.Second):
				// The production queue deliberately exhausts native, SOCKS, jump,
				// and approved-risk candidates before controller relay. The fixture
				// shell and SSH server already use a 45-second lifetime, so the gate
				// must allow the same route-local cleanup budget instead of turning
				// slow but valid fallback selection into a false regression.
				// Keep a ring of the most recent events. The direct four-method
				// sequence already consumes twelve running/failed records, so a
				// fixed first-N dump hides whether the SOCKS, jump, Hans or
				// controller-relay attempt actually started afterward.
				recent := make([]string, 0, 64)
				for {
					select {
					case update := <-events:
						recent = append(recent, fmt.Sprintf("%s/%s/%s", update.State, update.Stage, update.Message))
						if len(recent) > 64 {
							recent = recent[len(recent)-64:]
						}
					default:
						if len(recent) == 0 {
							recent = append(recent, "no queued job update")
						}
						goto drained

					}
				}
			drained:
				t.Fatalf("real queued relay did not reach its payload READ/WRITE gate; recent=%s", strings.Join(recent, " | "))
			}
			awaitCommandEvent(t, events, firstID, func(job outputJobWire) bool {
				return job.State == "running" && job.Stage == "copy"
			})
			pendingID, err := app.QueueTransfer(TransferRequest{DropPreview: previews[1], Overwrite: true})
			if err != nil {
				t.Fatal(err)
			}
			awaitCommandEvent(t, events, pendingID, func(job outputJobWire) bool { return job.State == "pending" })
			pendingPath := filepath.Join(toRoot, "pending-tree", "next.bin")
			if _, err := os.Stat(pendingPath); !os.IsNotExist(err) {
				t.Fatal("pending transfer wrote its target before cancellation")
			}
			app.CancelJob(firstID)
			cancelled := awaitCommandEvent(t, events, firstID, func(job outputJobWire) bool {
				return job.State == "cancelled" || job.State == "failed" || job.State == "succeeded"
			})
			if cancelled.State != "cancelled" || !strings.Contains(cancelled.Message, "context canceled") {
				t.Fatal("in-flight transfer cancellation lost its cancelled state/error")
			}
			if remote.IsClosed() {
				t.Fatal("SFTP_CANCEL_CLOSED_WORKSPACE: cancelling an in-flight transfer closed the original browsing/PTY connection")
			}
			if direction == "remote-write" && !strings.Contains(cancelled.Message, "abort destination") {
				t.Fatal("closed task transport silently discarded its unconfirmed partial cleanup")
			}
			gate.resume()
			result := awaitCommandEvent(t, events, pendingID, func(job outputJobWire) bool {
				return job.State == "succeeded" || job.State == "failed" || job.State == "cancelled"
			})
			if result.State != "succeeded" {
				t.Fatalf("previously pending relay failed after cancellation: %s", result.Message)
			}
			for path, expected := range map[string][]byte{
				pendingPath: pendingContent,
				filepath.Join(fromRoot, "cancel-tree", "payload.bin"): content,
				filepath.Join(toRoot, "cancel-tree", "payload.bin"):   oldContent,
			} {
				actual, err := os.ReadFile(path)
				if err != nil || sha256.Sum256(actual) != sha256.Sum256(expected) {
					t.Fatalf("independent source/target readback changed %q: %v", path, err)
				}
			}
			current, err := app.pane(RightPane)
			if err != nil || current.endpoint != remote || current.connection != listing.ConnectionID {
				t.Fatal("cancellation replaced the displayed connection")
			}
			ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
			defer stop()
			writer, err := remote.CreateAtomic(ctx, filepath.Join(remoteRoot, "fresh.bin"), 0600)
			if err != nil {
				t.Fatal("original SFTP could not accept a fresh write: ", err)
			}
			defer writer.Abort()
			if _, err := writer.Write(pendingContent); err != nil {
				t.Fatal(err)
			}
			if err := writer.Commit(); err != nil {
				t.Fatal(err)
			}
			reader, err := remote.Open(ctx, filepath.Join(remoteRoot, "fresh.bin"))
			if err != nil {
				t.Fatal(err)
			}
			actual, readErr := io.ReadAll(reader)
			closeErr := reader.Close()
			if readErr != nil || closeErr != nil || sha256.Sum256(actual) != sha256.Sum256(pendingContent) {
				t.Fatal("fresh original-connection SFTP read/write changed content")
			}
			if err := app.TerminalInput(terminalID, "printf 'PTY_%s\\n' AFTER_TRANSFER_CANCEL\n"); err != nil {
				t.Fatal(err)
			}
			awaitPTY("PTY_AFTER_TRANSFER_CANCEL\r\n")
			t.Log("real SFTP data request cancelled; original SFTP/PTY and pending directory relay survived; source/old target preserved; cleanup uncertainty retained")
		})
	}
}
