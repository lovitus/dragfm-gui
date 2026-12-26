//go:build linux

package remoteagent

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lovitus/dragfm-gui/internal/endpoint"
)

type spyInstallEndpoint struct {
	endpoint.Endpoint
	execErr     error
	openCount   atomic.Int32
	createCount atomic.Int32
}

func (s *spyInstallEndpoint) Exec(ctx context.Context, command string, options endpoint.ExecOptions) error {
	if s.execErr != nil {
		return s.execErr
	}
	return s.Endpoint.Exec(ctx, command, options)
}

func (s *spyInstallEndpoint) Open(ctx context.Context, path string) (io.ReadCloser, error) {
	s.openCount.Add(1)
	return s.Endpoint.Open(ctx, path)
}

func (s *spyInstallEndpoint) CreateAtomic(ctx context.Context, path string, mode os.FileMode) (endpoint.AtomicWriter, error) {
	s.createCount.Add(1)
	return s.Endpoint.CreateAtomic(ctx, path, mode)
}

func gzipBytes(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInstallBinaryCompressedFastPathAndFallbacks(t *testing.T) {
	payload := bytes.Repeat([]byte("dragfm-helper-payload-0123456789\n"), 4096)
	compressed := gzipBytes(t, payload)
	sum := sha256.Sum256(payload)
	expectedHash := hex.EncodeToString(sum[:])

	t.Run("compressed-fast-path-avoids-sftp-upload-and-readback", func(t *testing.T) {
		dir := t.TempDir()
		ep := &spyInstallEndpoint{Endpoint: endpoint.NewLocal()}
		target, err := installBinary(context.Background(), ep, dir, "dragfm-agent", compressed, payload, expectedHash, "remote helper SHA-256 mismatch")
		if err != nil {
			t.Fatalf("fast path install failed: %v", err)
		}
		if ep.createCount.Load() != 0 || ep.openCount.Load() != 0 {
			t.Fatalf("FAST_PATH_USED_SFTP: expected zero CreateAtomic/Open calls, got create=%d open=%d", ep.createCount.Load(), ep.openCount.Load())
		}
		got, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, payload) {
			t.Fatal("installed binary content mismatch")
		}
		info, err := os.Stat(target)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0700 {
			t.Fatalf("expected mode 0700, got %o", info.Mode().Perm())
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".dragfm-bin-") {
				t.Fatalf("leftover temporary binary file: %s", entry.Name())
			}
		}
		digest, err := remoteHash(context.Background(), ep, target)
		if err != nil {
			t.Fatal(err)
		}
		if digest != expectedHash {
			t.Fatalf("remoteHash=%s, want %s", digest, expectedHash)
		}
		if ep.openCount.Load() != 0 {
			t.Fatalf("REMOTE_HASH_READBACK: expected remoteHash to use remote sha256sum without Open, got open=%d", ep.openCount.Load())
		}
	})

	t.Run("hash-mismatch-fails-closed-and-cleans-temp", func(t *testing.T) {
		dir := t.TempDir()
		ep := &spyInstallEndpoint{Endpoint: endpoint.NewLocal()}
		wrongHash := strings.Repeat("0", 64)
		_, err := installBinary(context.Background(), ep, dir, "dragfm-agent", compressed, payload, wrongHash, "remote helper SHA-256 mismatch")
		if err == nil || !strings.Contains(err.Error(), "remote helper SHA-256 mismatch") {
			t.Fatalf("expected SHA-256 mismatch error, got %v", err)
		}
		if ep.createCount.Load() != 0 {
			t.Fatalf("hash mismatch must fail closed without falling back to SFTP writeAtomic, got create=%d", ep.createCount.Load())
		}
		if _, err := os.Stat(filepath.Join(dir, "dragfm-agent")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("mismatched binary must not be published: %v", err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatalf("expected empty workspace after failed fast-path hash check, found %d entries", len(entries))
		}
	})

	t.Run("exec-unavailable-falls-back-to-sftp-write-and-readback", func(t *testing.T) {
		dir := t.TempDir()
		ep := &spyInstallEndpoint{Endpoint: endpoint.NewLocal(), execErr: errors.New("exec unavailable")}
		target, err := installBinary(context.Background(), ep, dir, "hans", compressed, payload, expectedHash, "remote Hans SHA-256 mismatch")
		if err != nil {
			t.Fatalf("fallback install failed: %v", err)
		}
		if ep.createCount.Load() != 1 || ep.openCount.Load() != 1 {
			t.Fatalf("expected fallback CreateAtomic=1 and Open=1, got create=%d open=%d", ep.createCount.Load(), ep.openCount.Load())
		}
		got, err := os.ReadFile(target)
		if err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("fallback payload mismatch: err=%v", err)
		}
	})

	t.Run("unconfirmed-exec-exit-does-not-fallback", func(t *testing.T) {
		dir := t.TempDir()
		ep := &spyInstallEndpoint{Endpoint: endpoint.NewLocal(), execErr: endpoint.ErrCommandExitUnconfirmed}
		_, err := installBinary(context.Background(), ep, dir, "dragfm-agent", compressed, payload, expectedHash, "remote helper SHA-256 mismatch")
		if !errors.Is(err, endpoint.ErrCommandExitUnconfirmed) {
			t.Fatalf("expected ErrCommandExitUnconfirmed, got %v", err)
		}
		if ep.createCount.Load() != 0 || ep.openCount.Load() != 0 {
			t.Fatalf("unconfirmed exec exit must not fall back to SFTP, got create=%d open=%d", ep.createCount.Load(), ep.openCount.Load())
		}
	})

	t.Run("cancelled-context-does-not-fallback", func(t *testing.T) {
		dir := t.TempDir()
		ep := &spyInstallEndpoint{Endpoint: endpoint.NewLocal()}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := installBinary(ctx, ep, dir, "dragfm-agent", compressed, payload, expectedHash, "remote helper SHA-256 mismatch")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if ep.createCount.Load() != 0 {
			t.Fatalf("cancelled context must not fall back to SFTP, got create=%d", ep.createCount.Load())
		}
	})
}
