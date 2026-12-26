//go:build !windows

package webgui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lovitus/dragfm-gui/internal/config"
)

// The gate delays real SSH bytes, not an Endpoint substitute. A response can
// be released after a different pane selection has finished deterministically.
type paneWirePause struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (p *paneWirePause) resume() { p.once.Do(func() { close(p.release) }) }

type paneWireWriter struct {
	io.Writer
	mu   *sync.Mutex
	next **paneWirePause
}

func (w paneWireWriter) Write(data []byte) (int, error) {
	w.mu.Lock()
	pause := *w.next
	*w.next = nil
	w.mu.Unlock()
	if pause != nil {
		close(pause.entered)
		<-pause.release
	}
	return w.Writer.Write(data)
}

func paneWireGate(t *testing.T, upstream string, lifetimes ...time.Duration) (string, func() *paneWirePause) {
	t.Helper()
	lifetime := 20 * time.Second
	if len(lifetimes) == 1 {
		lifetime = lifetimes[0]
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var next *paneWirePause
	var pauses []*paneWirePause
	var sockets []net.Conn
	var wg sync.WaitGroup
	stopping := false
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			if stopping {
				mu.Unlock()
				_ = client.Close()
				return
			}
			sockets = append(sockets, client)
			wg.Add(1)
			mu.Unlock()
			go func() {
				defer wg.Done()
				defer client.Close()
				server, err := net.DialTimeout("tcp", upstream, 5*time.Second)
				if err != nil {
					return
				}
				defer server.Close()
				mu.Lock()
				if stopping {
					mu.Unlock()
					return
				}
				sockets = append(sockets, server)
				mu.Unlock()
				_ = client.SetDeadline(time.Now().Add(lifetime))
				_ = server.SetDeadline(time.Now().Add(lifetime))
				done := make(chan struct{})
				go func() {
					_, _ = io.Copy(server, client)
					_ = server.Close()
					close(done)
				}()
				_, _ = io.Copy(paneWireWriter{Writer: client, mu: &mu, next: &next}, server)
				_ = client.Close()
				<-done
			}()
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		mu.Lock()
		stopping = true
		for _, pause := range pauses {
			pause.resume()
		}
		for _, socket := range sockets {
			_ = socket.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	return listener.Addr().String(), func() *paneWirePause {
		mu.Lock()
		defer mu.Unlock()
		if next != nil {
			t.Fatal("previous wire pause was not consumed")
		}
		pause := &paneWirePause{entered: make(chan struct{}), release: make(chan struct{})}
		pauses = append(pauses, pause)
		next = pause
		return pause
	}
}

func TestPaneNavigationRejectsLateConnectionAndList(t *testing.T) {
	for _, mode := range []string{"private-connect", "shared-list"} {
		t.Run(mode, func(t *testing.T) {
			address, pin := passwordRouteFixture(t, "pane-fixture-password", nil)
			gated, pauseNext := paneWireGate(t, address)
			app := unlockedTestApp(t)
			root := t.TempDir()
			app.mu.Lock()
			app.document.Hosts = []config.Host{
				{ID: "slow", Name: "slow", RouteSpec: fmt.Sprintf("tester:pane-fixture-password@%s", gated), HopFingerprints: []string{pin}, LastDirectory: root},
				{ID: "fast", Name: "fast", RouteSpec: fmt.Sprintf("tester:pane-fixture-password@%s", address), HopFingerprints: []string{pin}, LastDirectory: root},
			}
			app.mu.Unlock()
			var shared *paneState
			if mode == "shared-list" {
				if _, err := app.ChangeEndpoint(LeftPane, "slow", "本机", 1); err != nil {
					t.Fatal(err)
				}
				var err error
				shared, err = app.pane(LeftPane)
				if err != nil {
					t.Fatal(err)
				}
			}
			pause := pauseNext()
			defer pause.resume()
			older := make(chan error, 1)
			go func() {
				var err error
				if mode == "private-connect" {
					_, err = app.ChangeEndpoint(LeftPane, "slow", "本机", 2)
				} else {
					_, err = app.List(LeftPane, "slow", root, 2)
				}
				older <- err
			}()
			select {
			case <-pause.entered:
			case <-time.After(8 * time.Second):
				t.Fatal("older navigation never reached the real SSH wire gate")
			}
			name := "fast"
			if mode == "shared-list" {
				name = "本机"
			}
			latest, err := app.List(LeftPane, name, root, 3)
			if err != nil {
				t.Fatal(err)
			}
			pause.resume()
			select {
			case err := <-older:
				if err == nil {
					t.Fatal("late navigation returned a publishable listing after a newer selection")
				}
			case <-time.After(8 * time.Second):
				t.Fatal("superseded navigation did not finish after its network reply was released")
			}
			current, err := app.pane(LeftPane)
			if err != nil || current.name != latest.Endpoint || current.connection != latest.ConnectionID || current.path != latest.Path {
				t.Fatal("late connection/list replaced the endpoint or directory displayed by the newer request")
			}
			app.mu.RLock()
			savedName, savedPath := app.document.UI.LeftEndpoint, app.document.UI.LeftPath
			app.mu.RUnlock()
			if savedName != latest.Endpoint || savedPath != latest.Path {
				t.Fatal("late navigation persisted a path that the UI rejected")
			}
			if shared != nil {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if _, err := shared.endpoint.List(ctx, root); err != nil {
					t.Fatal("superseding a shared List closed the endpoint retained by admitted jobs: ", err)
				}
			}
		})
	}
}

func TestPaneNavigationFailurePreservesDisplayedBindingAndRevision(t *testing.T) {
	address, pin := passwordRouteFixture(t, "pane-fixture-password", nil)
	app := unlockedTestApp(t)
	root := t.TempDir()
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	initial := testPaneConnection(t, app, LeftPane)
	if initial == testPaneConnection(t, app, RightPane) {
		t.Fatal("initial local panes share a connection identity")
	}
	displayed, err := app.List(LeftPane, "本机", root, 10)
	if err != nil || displayed.ConnectionID != initial {
		t.Fatal("listing an existing local endpoint lost its nonzero identity")
	}
	app.mu.Lock()
	app.document.Hosts = []config.Host{{ID: "missing", Name: "missing-directory", RouteSpec: fmt.Sprintf("tester:pane-fixture-password@%s", address), HopFingerprints: []string{pin}, LastDirectory: filepath.Join(root, "does-not-exist")}}
	app.mu.Unlock()
	if _, err := app.ChangeEndpoint(LeftPane, "missing-directory", "本机", 11); err == nil {
		t.Fatal("missing saved directory unexpectedly opened")
	}
	current, err := app.pane(LeftPane)
	if err != nil || current.name != displayed.Endpoint || current.connection != displayed.ConnectionID || current.path != displayed.Path {
		t.Fatal("failed directory listing silently changed the backend action target")
	}
	app.mu.RLock()
	saved := app.document.UI.LeftPath
	app.mu.RUnlock()
	if saved != root {
		t.Fatal("failed candidate changed the persisted visible path")
	}
	// Zero is a server-ticket request for internal fixtures, not permission to
	// roll back the client's positive revision high-water mark.
	legacy, err := app.List(LeftPane, "本机", child, 0)
	if err != nil || legacy.ConnectionID != displayed.ConnectionID {
		t.Fatal("same-connection navigation replaced the established connection")
	}
	for _, revision := range []uint64{9, 10, 11} {
		if _, err := app.List(LeftPane, "本机", root, revision); err == nil {
			t.Fatalf("stale client revision %d was accepted after a legacy refresh", revision)
		}
	}
	current, err = app.pane(LeftPane)
	if err != nil || current.path != child {
		t.Fatal("rejected background refresh rolled the current directory back")
	}
	if err := app.Lock(); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Unlock("test master password"); err != nil {
		t.Fatal(err)
	}
	fresh, err := app.List(LeftPane, "本机", root, 1)
	if err != nil || fresh.ConnectionID == displayed.ConnectionID {
		t.Fatal("vault re-unlock did not reset navigation revisions and invalidate old identities")
	}
}

func TestPaneConnectionCancellationDismissesTOFU(t *testing.T) {
	address, _ := passwordRouteFixture(t, "pane-fixture-password", nil)
	app := unlockedTestApp(t)
	root := t.TempDir()
	challenges := make(chan ChallengeModel, 4)
	closed := make(chan string, 4)
	app.mu.Lock()
	app.document.Hosts = []config.Host{{ID: "unknown", Name: "unknown", RouteSpec: fmt.Sprintf("tester:pane-fixture-password@%s", address), LastDirectory: root}}
	app.eventSink = func(name string, value any) {
		switch name {
		case "challenge":
			challenges <- value.(ChallengeModel)
		case "challenge:closed":
			data, err := json.Marshal(value)
			var payload map[string]string
			if err != nil || json.Unmarshal(data, &payload) != nil || len(payload) != 1 || payload["id"] == "" {
				t.Error("challenge withdrawal did not contain only its opaque ID")
				return
			}
			closed <- payload["id"]
		}
	}
	app.mu.Unlock()
	done := make(chan error, 1)
	go func() {
		_, err := app.ChangeEndpoint(LeftPane, "unknown", "本机", 1)
		done <- err
	}()
	var challenge ChallengeModel
	select {
	case challenge = <-challenges:
		if challenge.Kind != "confirm-host-key" {
			t.Fatal("real SSH connection did not request first-use fingerprint confirmation")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("real SSH connection never reached TOFU")
	}
	defer app.ResolveChallenge(challenge.ID, false, "", false)
	if _, err := app.List(LeftPane, "本机", root, 2); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("superseded SSH confirmation lost its cancellation cause: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled-pane-TOFU-still-waiting: confirmation did not follow the actual connection context")
	}
	app.mu.RLock()
	remaining := len(app.challenges)
	app.mu.RUnlock()
	if remaining != 0 {
		t.Fatal("cancelled navigation retained an actionable fingerprint prompt")
	}
	select {
	case id := <-closed:
		if id != challenge.ID {
			t.Fatal("cancelled navigation withdrew a different confirmation")
		}
	default:
		t.Fatal("cancelled navigation did not withdraw its visible confirmation")
	}
	app.dropChallenge(challenge.ID)
	select {
	case <-closed:
		t.Fatal("the same confirmation was withdrawn more than once")
	default:
	}
}

// This table checks the actual confirmation policy and vault persistence.
// Endpoint-level tests separately exercise SSH's real rekey handshake.
func TestPaneRouteConfirmationPinsIdentityAfterDialContextEnds(t *testing.T) {
	address, pin := passwordRouteFixture(t, "pane-fixture-password", nil)
	hostname, portText, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"structured", "route-spec"} {
		t.Run(mode, func(t *testing.T) {
			app := unlockedTestApp(t)
			host := config.Host{ID: "identity", Name: "identity", Address: hostname, Port: port, User: "tester", Password: "pane-fixture-password"}
			if mode == "route-spec" {
				host.RouteSpec = fmt.Sprintf("tester:pane-fixture-password@%s", address)
			}
			var prompts atomic.Int32
			app.mu.Lock()
			app.document.Hosts = []config.Host{host}
			app.eventSink = func(name string, value any) {
				if name == "challenge" && prompts.Add(1) == 1 {
					challenge := value.(ChallengeModel)
					app.ResolveChallenge(challenge.ID, true, "", false)
				}
			}
			app.mu.Unlock()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			route, err := app.routeForHostContext(ctx, host)
			if err != nil {
				t.Fatal(err)
			}
			confirm := route.Hops[0].HostKey.ConfirmNew
			if confirm == nil || !confirm(address, pin) {
				t.Fatal("first real fixture fingerprint was not confirmed and stored")
			}
			cancel()
			if !confirm(address, pin) {
				t.Fatal("approved-session-key-forgotten: rekey depended on the finished dial context")
			}
			if confirm(address, "SHA256:different-fixture-key") || prompts.Load() != 1 {
				t.Fatal("session rekey accepted a changed identity or prompted again after initial approval")
			}
			app.mu.RLock()
			stored := *app.document.HostByID(host.ID)
			app.mu.RUnlock()
			if mode == "structured" && stored.HostFingerprint != pin || mode == "route-spec" && (len(stored.HopFingerprints) != 1 || stored.HopFingerprints[0] != pin) {
				t.Fatal("first approval was not persisted in its actual configuration slot")
			}
		})
	}
}

func TestPaneActionsRejectZeroAndSameNameReconnectedIdentity(t *testing.T) {
	address, pin := passwordRouteFixture(t, "pane-fixture-password", nil)
	app := unlockedTestApp(t)
	root := t.TempDir()
	destination := filepath.Join(root, "destination")
	if err := os.Mkdir(destination, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "keep.txt")
	if err := os.WriteFile(file, []byte("unchanged source"), 0600); err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	app.document.Hosts = []config.Host{{ID: "remote", Name: "remote", RouteSpec: fmt.Sprintf("tester:pane-fixture-password@%s", address), HopFingerprints: []string{pin}, LastDirectory: root}}
	app.mu.Unlock()
	left, err := app.List(LeftPane, "本机", root, 1)
	if err != nil {
		t.Fatal(err)
	}
	right, err := app.List(RightPane, "本机", destination, 1)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := app.PrepareDrop(LeftPane, file, RightPane, destination, left.ConnectionID, right.ConnectionID)
	if err != nil {
		t.Fatal(err)
	}
	if preview.SourceConnectionID != left.ConnectionID || preview.DestinationConnectionID != right.ConnectionID {
		t.Fatal("drop preview did not carry both displayed connection identities")
	}
	for _, pane := range []PaneID{LeftPane, RightPane} {
		if _, err := app.ChangeEndpoint(pane, "remote", "本机", 2); err != nil {
			t.Fatal(err)
		}
		if _, err := app.List(pane, "本机", root, 3); err != nil {
			t.Fatal(err)
		}
	}
	newLeft, newRight := testPaneConnection(t, app, LeftPane), testPaneConnection(t, app, RightPane)
	if newLeft == left.ConnectionID || newRight == right.ConnectionID {
		t.Fatal("returning to the same endpoint name reused an old connection identity")
	}
	for _, rejected := range []struct {
		name   string
		source uint64
		target uint64
	}{{"zero", 0, 0}, {"reconnected", left.ConnectionID, right.ConnectionID}} {
		t.Run(rejected.name, func(t *testing.T) {
			checks := []struct {
				name string
				run  func() error
			}{
				{"delete", func() error { _, err := app.QueueDelete(LeftPane, file, false, rejected.source, "stale"); return err }},
				{"hash", func() error { _, err := app.QueueHash(LeftPane, file, rejected.source); return err }},
				{"command", func() error {
					_, err := app.QueueCommand("左栏", "printf must-not-run", rejected.source, root)
					return err
				}},
				{"terminal", func() error {
					id, err := app.StartTerminal(LeftPane, root, 24, 80, rejected.source)
					if id != "" {
						app.CloseTerminal(id)
					}
					return err
				}},
				{"preview-source", func() error {
					_, err := app.PrepareDrop(LeftPane, file, RightPane, destination, rejected.source, newRight)
					return err
				}},
				{"preview-target", func() error {
					_, err := app.PrepareDrop(LeftPane, file, RightPane, destination, newLeft, rejected.target)
					return err
				}},
				{"transfer-source", func() error {
					request := TransferRequest{DropPreview: preview, Move: true}
					request.SourceConnectionID, request.DestinationConnectionID = rejected.source, newRight
					_, err := app.QueueTransfer(request)
					return err
				}},
				{"transfer-target", func() error {
					request := TransferRequest{DropPreview: preview, Move: true}
					request.SourceConnectionID, request.DestinationConnectionID = newLeft, rejected.target
					_, err := app.QueueTransfer(request)
					return err
				}},
			}
			for _, check := range checks {
				t.Run(check.name, func(t *testing.T) {
					if err := check.run(); !errors.Is(err, errStaleJobBinding) {
						t.Fatalf("displayed-connection mismatch was not rejected at admission: %v", err)
					}
				})
			}
		})
	}
	if snapshot, err := app.JobSnapshot(); err != nil || len(snapshot) != 0 {
		t.Fatal("a stale action entered the queue")
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "unchanged source" {
		t.Fatal("stale action modified the source")
	}
	if entries, err := os.ReadDir(destination); err != nil || len(entries) != 0 {
		t.Fatal("stale action wrote into the destination")
	}
}

func TestPaneCommandBindsDisplayedDirectoryAndSurvivesLaterNavigation(t *testing.T) {
	app := unlockedTestApp(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	late := filepath.Join(root, "late-prompt")
	if err := os.Mkdir(late, 0700); err != nil {
		t.Fatal(err)
	}
	displayed, err := app.List(LeftPane, "本机", root, 1)
	if err != nil {
		t.Fatal(err)
	}
	events := observeCommands(t, app)
	_, release := fixtureCommand(t, app)
	// A prompt marker can arrive before the frontend's CWD gate accepts it.
	// The public command must use its displayed directory, not this mutable path.
	app.mu.Lock()
	app.panes[LeftPane].path = late
	app.mu.Unlock()
	id, err := app.QueueCommand("左栏", "printf 'BOUND_DIRECTORY='; pwd -P", displayed.ConnectionID, displayed.Path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.List(LeftPane, "本机", late, 2); err != nil {
		t.Fatal(err)
	}
	exit := 0
	release(commandFixtureStep{Exit: &exit})
	result := awaitCommandEvent(t, events, id, func(job outputJobWire) bool { return job.State == "succeeded" || job.State == "failed" })
	if result.State != "succeeded" || !strings.Contains(result.Output, "BOUND_DIRECTORY="+root+"\n") || strings.Contains(result.Output, "BOUND_DIRECTORY="+late+"\n") {
		t.Fatal("queued command followed the late prompt or subsequent directory instead of the displayed absolute directory")
	}
	if _, err := app.QueueCommand("左栏", "pwd", displayed.ConnectionID, "relative"); err == nil {
		t.Fatal("pane command accepted a directory not bound to an absolute displayed path")
	}
}
