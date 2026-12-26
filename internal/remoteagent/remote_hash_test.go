//go:build linux

package remoteagent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/lovitus/dragfm-gui/internal/endpoint"
)

type spyHashEndpoint struct {
	endpoint.Endpoint
	denyExec  bool
	openCount atomic.Int32
}

func (s *spyHashEndpoint) Exec(ctx context.Context, command string, options endpoint.ExecOptions) error {
	if s.denyExec {
		return errors.New("exec unavailable")
	}
	return s.Endpoint.Exec(ctx, command, options)
}

func (s *spyHashEndpoint) Open(ctx context.Context, path string) (io.ReadCloser, error) {
	s.openCount.Add(1)
	return s.Endpoint.Open(ctx, path)
}

func TestRemoteHashPrefersRemoteChecksumWithoutSFTPReadback(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "dragfm-agent")
	payload := bytes.Repeat([]byte("dragfm-remote-hash-0123456789\n"), 2048)
	if err := os.WriteFile(target, payload, 0700); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	expectedHash := hex.EncodeToString(sum[:])

	t.Run("uses-remote-sha256sum-without-open", func(t *testing.T) {
		ep := &spyHashEndpoint{Endpoint: endpoint.NewLocal()}
		got, err := remoteHash(context.Background(), ep, target)
		if err != nil {
			t.Fatalf("remoteHash failed: %v", err)
		}
		if got != expectedHash {
			t.Fatalf("remoteHash=%s, want %s", got, expectedHash)
		}
		if ep.openCount.Load() != 0 {
			t.Fatalf("REMOTE_HASH_READBACK: expected zero Open calls when remote sha256sum succeeds, got %d", ep.openCount.Load())
		}
	})

	t.Run("falls-back-to-open-when-exec-unavailable", func(t *testing.T) {
		ep := &spyHashEndpoint{Endpoint: endpoint.NewLocal(), denyExec: true}
		got, err := remoteHash(context.Background(), ep, target)
		if err != nil {
			t.Fatalf("remoteHash fallback failed: %v", err)
		}
		if got != expectedHash {
			t.Fatalf("remoteHash=%s, want %s", got, expectedHash)
		}
		if ep.openCount.Load() != 1 {
			t.Fatalf("expected 1 Open call on fallback, got %d", ep.openCount.Load())
		}
	})
}
