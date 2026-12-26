package webgui

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lovitus/dragfm-gui/internal/endpoint"
)

func TestMain(m *testing.M) {
	args := os.Args[1:]
	if len(args) == 4 && args[0] == endpoint.FilesystemChildFlag && args[1] == "list" {
		if gate := os.Getenv("DRAGFM_TEST_LIST_GATE"); gate != "" && args[3] == os.Getenv("DRAGFM_TEST_LIST_PATH") {
			connection, err := net.DialTimeout("tcp4", gate, time.Second)
			if err != nil {
				os.Exit(1)
			}
			// The fixture owns this real child. Park before volume I/O until
			// the test releases it or production cancels and reaps it.
			var release [1]byte
			_, _ = connection.Read(release[:])
			_ = connection.Close()
		}
	}
	if handled, code := endpoint.FilesystemChildMain(args, os.Stdin, os.Stdout, os.Stderr); handled {
		os.Exit(code)
	}
	os.Exit(m.Run())
}

func TestLocalPaneNavigationReapsSupersededListing(t *testing.T) {
	app := unlockedTestApp(t)
	blocked, healthy := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(healthy, ".actual-hidden-file"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	t.Setenv("DRAGFM_TEST_LIST_GATE", listener.Addr().String())
	t.Setenv("DRAGFM_TEST_LIST_PATH", blocked)
	if err := listener.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	older := make(chan error, 1)
	go func() {
		_, err := app.List(LeftPane, "本机", blocked, 1)
		older <- err
	}()
	child, err := listener.AcceptTCP()
	if err != nil {
		t.Fatalf("real listing process did not reach its gate: %v", err)
	}
	defer child.Close()
	listing, err := app.List(LeftPane, "本机", healthy, 2)
	if err != nil || listing.Path != healthy || len(listing.Entries) != 1 || listing.Entries[0].Name != ".actual-hidden-file" || listing.Entries[0].Size != 4 {
		t.Fatalf("second navigation did not return actual directory metadata: %v", err)
	}
	select {
	case err := <-older:
		if err == nil {
			t.Fatal("superseded listing unexpectedly returned success")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("LOCAL_LIST_SUPERSEDED_STILL_RUNNING: latest directory published but old request did not cancel")
	}
	if err := child.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var probe [1]byte
	if _, err := child.Read(probe[:]); !errors.Is(err, io.EOF) {
		t.Fatalf("old listing subprocess did not close its owned connection: %v", err)
	}
}
