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
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/lovitus/dragfm-gui/internal/endpoint"
)

type spyInstallEndpoint struct {
	endpoint.Endpoint
	execErr       error
	onExec        func(ctx context.Context, command string, options endpoint.ExecOptions) error
	createAtomicF func(ctx context.Context, path string, mode os.FileMode) (endpoint.AtomicWriter, error)
	openCount     atomic.Int32
	createCount   atomic.Int32
}

func (s *spyInstallEndpoint) Exec(ctx context.Context, command string, options endpoint.ExecOptions) error {
	if s.onExec != nil {
		return s.onExec(ctx, command, options)
	}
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
	if s.createAtomicF != nil {
		return s.createAtomicF(ctx, path, mode)
	}
	return s.Endpoint.CreateAtomic(ctx, path, mode)
}

type failingAbortWriter struct {
	writeErr error
	abortErr error
}

var _ endpoint.AtomicWriter = (*failingAbortWriter)(nil)

func (w *failingAbortWriter) Write(p []byte) (int, error) { return 0, w.writeErr }
func (w *failingAbortWriter) Close() error                { return nil }
func (w *failingAbortWriter) Commit() error               { return nil }
func (w *failingAbortWriter) Abort() error                { return w.abortErr }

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

	t.Run("compressed-fast-path-with-workspace-lease-avoids-sftp", func(t *testing.T) {
		parent := t.TempDir()
		ep := &spyInstallEndpoint{Endpoint: endpoint.NewLocal()}
		work, err := createWorkspaceDirectory(context.Background(), ep, parent)
		if err != nil {
			t.Fatal(err)
		}
		defer work.remove(context.Background())
		ep.openCount.Store(0)
		ep.createCount.Store(0)

		target, err := installBinary(context.Background(), ep, work, work.Directory, "dragfm-agent", compressed, payload, expectedHash, "remote helper SHA-256 mismatch")
		if err != nil {
			t.Fatalf("fast path install failed: %v", err)
		}
		if ep.createCount.Load() != 0 || ep.openCount.Load() != 0 {
			t.Fatalf("FAST_PATH_USED_SFTP: expected zero CreateAtomic/Open calls, got create=%d open=%d", ep.createCount.Load(), ep.openCount.Load())
		}
		got, err := os.ReadFile(target)
		if err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("installed binary content mismatch: err=%v", err)
		}
		info, err := os.Stat(target)
		if err != nil || info.Mode().Perm() != 0700 {
			t.Fatalf("expected mode 0700, got info=%v err=%v", info, err)
		}
		entries, err := os.ReadDir(work.Directory)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".dragfm-bin-") {
				t.Fatalf("leftover temporary binary file: %s", entry.Name())
			}
		}
	})

	t.Run("workspace-exclusive-lock-contention-fails-closed-without-sftp-fallback", func(t *testing.T) {
		parent := t.TempDir()
		ep := &spyInstallEndpoint{Endpoint: endpoint.NewLocal()}
		work, err := createWorkspaceDirectory(context.Background(), ep, parent)
		if err != nil {
			t.Fatal(err)
		}
		defer work.remove(context.Background())
		ep.openCount.Store(0)
		ep.createCount.Store(0)

		lockDir, err := os.Open(work.Directory)
		if err != nil {
			t.Fatal(err)
		}
		defer lockDir.Close()
		if err := syscall.Flock(int(lockDir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatal(err)
		}
		defer syscall.Flock(int(lockDir.Fd()), syscall.LOCK_UN)

		if _, err := installBinary(context.Background(), ep, work, work.Directory, "dragfm-agent", compressed, payload, expectedHash, "remote helper SHA-256 mismatch"); err == nil {
			t.Fatal("expected installation to fail under exclusive workspace lock")
		}
		if ep.createCount.Load() != 0 {
			t.Fatalf("exclusive lock contention must not fall back to unlocked CreateAtomic, got %d", ep.createCount.Load())
		}
		if _, err := os.Stat(filepath.Join(work.Directory, "dragfm-agent")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("locked workspace must not publish binary: %v", err)
		}
	})

	t.Run("workspace-marker-mismatch-fails-closed-without-sftp-fallback", func(t *testing.T) {
		parent := t.TempDir()
		ep := &spyInstallEndpoint{Endpoint: endpoint.NewLocal()}
		work, err := createWorkspaceDirectory(context.Background(), ep, parent)
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(work.Directory)
		ep.openCount.Store(0)
		ep.createCount.Store(0)

		markerPath := filepath.Join(work.Directory, markerName)
		if err := os.WriteFile(markerPath, []byte(`{"version":2,"nonce":"tampered"}`), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := installBinary(context.Background(), ep, work, work.Directory, "dragfm-agent", compressed, payload, expectedHash, "remote helper SHA-256 mismatch"); err == nil {
			t.Fatal("expected installation to fail when workspace marker digest mismatches")
		}
		if ep.createCount.Load() != 0 {
			t.Fatalf("tampered workspace marker must not fall back to unlocked CreateAtomic, got %d", ep.createCount.Load())
		}
		if _, err := os.Stat(filepath.Join(work.Directory, "dragfm-agent")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("tampered workspace must not publish binary: %v", err)
		}
	})

	t.Run("workspace-exec-unavailable-fails-closed-without-unverified-sftp-fallback", func(t *testing.T) {
		parent := t.TempDir()
		baseEp := endpoint.NewLocal()
		work, err := createWorkspaceDirectory(context.Background(), baseEp, parent)
		if err != nil {
			t.Fatal(err)
		}
		defer work.remove(context.Background())

		ep := &spyInstallEndpoint{Endpoint: baseEp, execErr: errors.New("exec unavailable")}
		if _, err := installBinary(context.Background(), ep, work, work.Directory, "dragfm-agent", compressed, payload, expectedHash, "remote helper SHA-256 mismatch"); err == nil {
			t.Fatal("expected workspace installation to fail closed when lease script cannot execute")
		}
		if ep.createCount.Load() != 0 {
			t.Fatalf("unverified workspace exec failure must not fall back to unlocked CreateAtomic, got %d", ep.createCount.Load())
		}
	})

	t.Run("workspace-exit-76-missing-gzip-keeps-shared-flock-during-uncompressed-write", func(t *testing.T) {
		parent := t.TempDir()
		baseEp := endpoint.NewLocal()
		work, err := createWorkspaceDirectory(context.Background(), baseEp, parent)
		if err != nil {
			t.Fatal(err)
		}
		defer work.remove(context.Background())

		var execCalls atomic.Int32
		writerActive := make(chan struct{})
		releaseWriter := make(chan struct{})
		var releaseOnce sync.Once
		release := func() { releaseOnce.Do(func() { close(releaseWriter) }) }
		defer release()
		ep := &spyInstallEndpoint{
			Endpoint: baseEp,
			onExec: func(ctx context.Context, command string, options endpoint.ExecOptions) error {
				call := execCalls.Add(1)
				if call == 1 {
					// Simulate missing gzip after workspace lock validation (exit 76).
					return baseEp.Exec(ctx, "exit 76", endpoint.ExecOptions{})
				}
				// Capture original stdin BEFORE overwriting options.Stdin to avoid data race / deadlock.
				src := options.Stdin
				pr, pw := io.Pipe()
				options.Stdin = pr
				go func() {
					defer pw.Close()
					data, _ := io.ReadAll(src)
					half := len(data) / 2
					_, _ = pw.Write(data[:half])
					close(writerActive)
					select {
					case <-releaseWriter:
					case <-ctx.Done():
						return
					}
					_, _ = pw.Write(data[half:])
				}()
				return baseEp.Exec(ctx, command, options)
			},
		}

		done := make(chan error, 1)
		var installedPath string
		go func() {
			var installErr error
			installedPath, installErr = installBinary(context.Background(), ep, work, work.Directory, "dragfm-agent", compressed, payload, expectedHash, "remote helper SHA-256 mismatch")
			done <- installErr
		}()

		select {
		case <-writerActive:
		case err := <-done:
			t.Fatalf("install finished before uncompressed leased writer became active (err=%v, createCount=%d)", err, ep.createCount.Load())
		case <-time.After(5 * time.Second):
			release()
			t.Fatal("timed out waiting for uncompressed leased writer to start")
		}
		// While the uncompressed fallback writer is actively streaming, an
		// independent exclusive flock on the workspace MUST fail with EWOULDBLOCK.
		lockDir, err := os.Open(work.Directory)
		if err != nil {
			release()
			t.Fatal(err)
		}
		defer lockDir.Close()
		var lockedOut bool
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			err := syscall.Flock(int(lockDir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
			if errors.Is(err, syscall.EWOULDBLOCK) {
				lockedOut = true
				break
			}
			if err == nil {
				_ = syscall.Flock(int(lockDir.Fd()), syscall.LOCK_UN)
			}
			time.Sleep(15 * time.Millisecond)
		}
		release()
		if err := <-done; err != nil {
			t.Fatalf("leased uncompressed fallback failed: %v", err)
		}
		if !lockedOut {
			t.Fatal("exclusive flock succeeded while uncompressed workspace fallback writer was active")
		}
		if ep.createCount.Load() != 0 {
			t.Fatalf("version-2 workspace missing-gzip fallback must not call unlocked CreateAtomic, got %d", ep.createCount.Load())
		}
		got, err := os.ReadFile(installedPath)
		if err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("uncompressed leased fallback payload mismatch: err=%v", err)
		}
		// After completion, exclusive flock must succeed again.
		if err := syscall.Flock(int(lockDir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatalf("expected exclusive flock available after writer finished, got %v", err)
		}
		_ = syscall.Flock(int(lockDir.Fd()), syscall.LOCK_UN)
	})

	t.Run("hash-mismatch-fails-closed-and-cleans-temp", func(t *testing.T) {
		dir := t.TempDir()
		ep := &spyInstallEndpoint{Endpoint: endpoint.NewLocal()}
		wrongHash := strings.Repeat("0", 64)
		_, err := installBinary(context.Background(), ep, nil, dir, "dragfm-agent", compressed, payload, wrongHash, "remote helper SHA-256 mismatch")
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
		if err != nil || len(entries) != 0 {
			t.Fatalf("expected empty workspace after failed fast-path hash check, found %d entries (err=%v)", len(entries), err)
		}
	})

	t.Run("exec-unavailable-falls-back-to-sftp-write-and-readback", func(t *testing.T) {
		dir := t.TempDir()
		ep := &spyInstallEndpoint{Endpoint: endpoint.NewLocal(), execErr: errors.New("exec unavailable")}
		target, err := installBinary(context.Background(), ep, nil, dir, "hans", compressed, payload, expectedHash, "remote Hans SHA-256 mismatch")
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

	t.Run("fallback-write-abort-unconfirmed-preserves-uncertainty", func(t *testing.T) {
		dir := t.TempDir()
		ep := &spyInstallEndpoint{
			Endpoint: endpoint.NewLocal(),
			execErr:  errors.New("exec unavailable"),
			createAtomicF: func(ctx context.Context, path string, mode os.FileMode) (endpoint.AtomicWriter, error) {
				return &failingAbortWriter{
					writeErr: errors.New("sftp write broken"),
					abortErr: endpoint.ErrCommandExitUnconfirmed,
				}, nil
			},
		}
		_, err := installBinary(context.Background(), ep, nil, dir, "dragfm-agent", compressed, payload, expectedHash, "remote helper SHA-256 mismatch")
		if !errors.Is(err, endpoint.ErrCommandExitUnconfirmed) {
			t.Fatalf("expected fallback Abort ErrCommandExitUnconfirmed preserved, got %v", err)
		}
	})

	t.Run("joined-cancellation-and-unconfirmed-exit-preserves-both-causes", func(t *testing.T) {
		dir := t.TempDir()
		ctx, cancel := context.WithCancel(context.Background())
		ep := &spyInstallEndpoint{
			Endpoint: endpoint.NewLocal(),
			onExec: func(ctx context.Context, command string, options endpoint.ExecOptions) error {
				cancel()
				return errors.Join(context.Canceled, endpoint.ErrCommandExitUnconfirmed)
			},
		}
		_, err := installBinary(ctx, ep, nil, dir, "dragfm-agent", compressed, payload, expectedHash, "remote helper SHA-256 mismatch")
		if !errors.Is(err, context.Canceled) || !errors.Is(err, endpoint.ErrCommandExitUnconfirmed) {
			t.Fatalf("expected both context.Canceled and ErrCommandExitUnconfirmed preserved, got %v", err)
		}
		if ep.createCount.Load() != 0 || ep.openCount.Load() != 0 {
			t.Fatalf("cancelled unconfirmed install must not fall back to SFTP, got create=%d open=%d", ep.createCount.Load(), ep.openCount.Load())
		}
	})

	t.Run("cancelled-context-does-not-fallback", func(t *testing.T) {
		dir := t.TempDir()
		ep := &spyInstallEndpoint{Endpoint: endpoint.NewLocal()}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := installBinary(ctx, ep, nil, dir, "dragfm-agent", compressed, payload, expectedHash, "remote helper SHA-256 mismatch")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if ep.createCount.Load() != 0 {
			t.Fatalf("cancelled context must not fall back to SFTP, got create=%d", ep.createCount.Load())
		}
	})
}
