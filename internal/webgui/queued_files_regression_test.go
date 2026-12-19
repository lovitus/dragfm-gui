//go:build !windows

package webgui

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lovitus/dragfm-gui/internal/config"
	"github.com/lovitus/dragfm-gui/internal/endpoint"
	"github.com/lovitus/dragfm-gui/internal/jobs"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

func fileJobDone(job outputJobWire) bool {
	return job.State == "succeeded" || job.State == "failed" || job.State == "cancelled"
}

func TestQueuedDeleteBindsConfirmedEntry(t *testing.T) {
	app := unlockedTestApp(t)
	events := observeCommands(t, app)
	for _, scenario := range []string{"dialog", "pending", "directory", "link-swap", "modified", "unchanged", "unchanged-dir", "unlink"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			target, held := filepath.Join(root, "chosen"), filepath.Join(root, "held")
			sibling := filepath.Join(root, "sibling")
			stamp := time.Unix(1700000000, 0)
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			write := func(name, data string) {
				t.Helper()
				must(os.WriteFile(name, []byte(data), 0600))
				must(os.Chtimes(name, stamp, stamp))
			}
			write(sibling, "untouched")
			directory := scenario == "directory" || scenario == "link-swap" || scenario == "unchanged-dir"
			switch {
			case directory:
				must(os.Mkdir(target, 0700))
				write(filepath.Join(target, "child"), "original")
				must(os.Chtimes(target, stamp, stamp))
			case scenario == "unlink":
				must(os.Symlink(sibling, target))
			default:
				write(target, "original")
			}
			list, err := app.List(LeftPane, "本机", root, 0)
			must(err)
			var row FileEntryModel
			for _, item := range list.Entries {
				if item.Path == target {
					row = item
				}
			}
			if row.Name != "chosen" || row.Directory != directory {
				t.Fatal("missing real listing entry")
			}
			version, err := app.PrepareDelete(LeftPane, row, list.ConnectionID)
			must(err)
			if scenario == "dialog" {
				must(os.Rename(target, held))
				write(target, "replaced")
			}
			// Hold the production queue until the filesystem mutation is complete.
			release := make(chan struct{})
			_, err = app.queue.Submit(jobs.Job{Description: "gate", Run: func(ctx context.Context, _ func(jobs.Update)) error {
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}})
			must(err)
			id, err := app.QueueDelete(LeftPane, target, directory, list.ConnectionID, version)
			must(err)
			awaitCommandEvent(t, events, id, func(j outputJobWire) bool { return j.State == "pending" })
			switch scenario {
			case "pending":
				must(os.Rename(target, held))
				write(target, "replaced")
			case "directory":
				must(os.Rename(target, held))
				must(os.Mkdir(target, 0700))
				write(filepath.Join(target, "child"), "replaced")
				must(os.Chtimes(target, stamp, stamp))
			case "link-swap":
				must(os.Rename(target, held))
				must(os.Symlink(held, target))
			case "modified":
				write(target, "new contents")
			}
			before, err := os.Lstat(target)
			must(err)
			close(release)
			job := awaitCommandEvent(t, events, id, fileJobDone)
			if contents, err := os.ReadFile(sibling); err != nil || string(contents) != "untouched" {
				t.Fatal("unrelated sibling changed")
			}
			after, err := os.Lstat(target)
			if scenario == "unchanged" || scenario == "unchanged-dir" || scenario == "unlink" {
				if job.State != "succeeded" || !os.IsNotExist(err) {
					t.Fatalf("confirmed deletion did not complete: %s", job.Message)
				}
				return
			}
			if job.State == "succeeded" && os.IsNotExist(err) {
				t.Fatal("REPLACEMENT_DELETED: removed an entry the user never confirmed")
			}
			if err != nil || !os.SameFile(before, after) || job.State != "failed" || !strings.Contains(job.Message, "未删除") {
				t.Fatalf("changed entry not safely refused: %s (%v)", job.Message, err)
			}
			if scenario == "directory" {
				if child, err := os.ReadFile(filepath.Join(target, "child")); err != nil || string(child) != "replaced" {
					t.Fatal("replacement directory lost its child")
				}
			}
		})
	}
}

func TestQueuedHashCancellationPreservesBrowsing(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "hash.bin")
	data := []byte("hash cancellation control")
	if err := os.WriteFile(target, data, 0600); err != nil {
		t.Fatal(err)
	}
	gate := &transferPacketGate{kind: 5, path: target, entered: make(chan heldTransferPacket, 1), release: make(chan struct{})}
	defer gate.resume()
	serve := func(ch ssh.Channel, _ string) int {
		server, err := sftp.NewServer(&transferPacketChannel{Channel: ch, gate: gate})
		if err != nil {
			return 255
		}
		defer server.Close()
		_ = server.Serve()
		return 0
	}
	address, pin := passwordRouteFixture(t, "hash-fixture", nil, lockFixtureCommand(root, false), lockFixtureCommand(root, true), serve)
	app := unlockedTestApp(t)
	events := observeCommands(t, app)
	app.mu.Lock()
	app.document.Hosts = []config.Host{{ID: "hash", Name: "hash", RouteSpec: "tester:hash-fixture@" + address, HopFingerprints: []string{pin}, LastDirectory: root}}
	app.mu.Unlock()
	list, err := app.ChangeEndpoint(RightPane, "hash", "本机", 1)
	if err != nil {
		t.Fatal(err)
	}
	pane, err := app.pane(RightPane)
	if err != nil {
		t.Fatal(err)
	}
	browser := pane.endpoint.(*endpoint.Remote)
	if browser.SFTPError() != nil {
		t.Fatal(browser.SFTPError())
	}
	id, err := app.QueueHash(RightPane, target, list.ConnectionID)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-gate.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("SFTP hash read did not reach the payload gate")
	}
	next, err := app.QueueHash(RightPane, target, list.ConnectionID)
	if err != nil {
		t.Fatal(err)
	}
	awaitCommandEvent(t, events, next, func(j outputJobWire) bool { return j.State == "pending" })
	app.CancelJob(id)
	if job := awaitCommandEvent(t, events, id, fileJobDone); job.State != "cancelled" {
		t.Fatalf("unexpected cancellation result: %s", job.State)
	}
	gate.resume()
	if browser.IsClosed() {
		t.Fatal("HASH_CANCEL_CLOSED_BROWSER: cancelling an in-flight READ disconnected the browsing endpoint")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := browser.Stat(ctx, target); err != nil {
		t.Fatal("original SFTP session no longer usable: ", err)
	}
	if job := awaitCommandEvent(t, events, next, fileJobDone); job.State != "succeeded" || !strings.Contains(job.Message, fmt.Sprintf("%x", sha256.Sum256(data))) {
		t.Fatalf("pending hash did not finish with the expected digest: %s", job.Message)
	}
}
