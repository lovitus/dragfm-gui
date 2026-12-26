//go:build linux || darwin

package webgui

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lovitus/dragfm-gui/internal/endpoint"
	"github.com/lovitus/dragfm-gui/internal/strategy"
)

type spyProbeEndpoint struct {
	endpoint.Endpoint
	execErr   error
	onExec    func(ctx context.Context, command string, options endpoint.ExecOptions) error
	execCount atomic.Int32
}

func (s *spyProbeEndpoint) Exec(ctx context.Context, command string, options endpoint.ExecOptions) error {
	s.execCount.Add(1)
	if s.onExec != nil {
		return s.onExec(ctx, command, options)
	}
	if s.execErr != nil {
		return s.execErr
	}
	return s.Endpoint.Exec(ctx, command, options)
}

func TestProbeDirectTCPAndDirectionGuard(t *testing.T) {
	t.Run("reachable-listener-returns-nil-and-caches-per-direction", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		go func() {
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				_ = conn.Close()
			}
		}()
		port := ln.Addr().(*net.TCPAddr).Port
		ep := &spyProbeEndpoint{Endpoint: endpoint.NewLocal()}
		guard := newDirectDirectionGuard()
		open := func(context.Context) (endpoint.Endpoint, func(), error) { return ep, nil, nil }
		if err := guard.checkTarget(context.Background(), strategy.SourcePush, false, open, "127.0.0.1", port); err != nil {
			t.Fatalf("expected reachable listener to succeed, got %v", err)
		}
		if err := guard.checkTarget(context.Background(), strategy.SourcePush, false, open, "127.0.0.1", port); err != nil {
			t.Fatalf("expected cached reachable result, got %v", err)
		}
		if ep.execCount.Load() != 1 {
			t.Fatalf("expected 1 probe exec across repeated same-direction calls, got %d", ep.execCount.Load())
		}
	})

	t.Run("closed-port-caches-ordinary-unreachable-and-bypasses-explicit-or-preflight-elevation", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		ep := &spyProbeEndpoint{Endpoint: endpoint.NewLocal()}
		var cleanupCount atomic.Int32
		open := func(context.Context) (endpoint.Endpoint, func(), error) {
			return ep, func() { cleanupCount.Add(1) }, nil
		}

		guard := newDirectDirectionGuard()
		firstErr := guard.checkTarget(context.Background(), strategy.SourcePush, false, open, "127.0.0.1", port)
		if firstErr == nil || !strings.Contains(firstErr.Error(), "直连 TCP 预检不可达") {
			t.Fatalf("expected unreachable error, got %v", firstErr)
		}
		secondErr := guard.checkTarget(context.Background(), strategy.SourcePush, false, open, "127.0.0.1", port)
		if secondErr == nil || !strings.Contains(secondErr.Error(), "直连 TCP 预检不可达") {
			t.Fatalf("expected cached unreachable error, got %v", secondErr)
		}
		if ep.execCount.Load() != 1 || cleanupCount.Load() != 1 {
			t.Fatalf("expected exactly 1 probe exec and 1 isolated cleanup for repeated source-push, got exec=%d cleanup=%d", ep.execCount.Load(), cleanupCount.Load())
		}

		// Explicit elevated attempt bypasses ordinary negative cache via needsElevation.
		if elevErr := guard.checkTarget(context.Background(), strategy.SourcePush, true, open, "127.0.0.1", port); elevErr != nil {
			t.Fatalf("explicit elevated attempt must not be suppressed by ordinary-user negative cache, got %v", elevErr)
		}
		// Preflight-elevated direction (access.files[SourcePush] populated with elevated=false) also bypasses via needsElevation.
		preflightElevatedCtx := context.WithValue(context.Background(), transferAccessKey{}, &transferAccess{
			files: map[strategy.Direction]endpoint.Endpoint{strategy.SourcePush: ep},
		})
		if preErr := guard.checkTarget(preflightElevatedCtx, strategy.SourcePush, false, open, "127.0.0.1", port); preErr != nil {
			t.Fatalf("preflight-elevated attempt must not be suppressed by ordinary-user negative cache, got %v", preErr)
		}
		if ep.execCount.Load() != 1 {
			t.Fatalf("elevated bypasses should not re-run ordinary probe, got exec=%d", ep.execCount.Load())
		}

		// Opposite direction probes independently.
		pullErr := guard.checkTarget(context.Background(), strategy.TargetPull, false, open, "127.0.0.1", port)
		if pullErr == nil || !strings.Contains(pullErr.Error(), "直连 TCP 预检不可达") {
			t.Fatalf("expected target-pull unreachable error, got %v", pullErr)
		}
		if ep.execCount.Load() != 2 {
			t.Fatalf("expected independent target-pull probe (total 2), got %d", ep.execCount.Load())
		}

		// Fresh transfer guard does not inherit previous transfer's cache.
		freshGuard := newDirectDirectionGuard()
		if err := freshGuard.checkTarget(context.Background(), strategy.SourcePush, false, open, "127.0.0.1", port); err == nil {
			t.Fatal("expected fresh guard to probe closed port")
		}
		if ep.execCount.Load() != 3 {
			t.Fatalf("expected fresh guard to probe independently (total 3), got %d", ep.execCount.Load())
		}
	})

	t.Run("probe-local-deadline-fails-open-and-is-not-cached", func(t *testing.T) {
		var calls atomic.Int32
		ep := &spyProbeEndpoint{Endpoint: endpoint.NewLocal()}
		open := func(context.Context) (endpoint.Endpoint, func(), error) { return ep, nil, nil }
		guard := &directDirectionGuard{
			checked: make(map[strategy.Direction]error),
			probe: func(probeCtx context.Context, initiator endpoint.Endpoint, host string, port int) error {
				calls.Add(1)
				return context.DeadlineExceeded
			},
		}
		if err := guard.checkTarget(context.Background(), strategy.SourcePush, false, open, "127.0.0.1", 22); err != nil {
			t.Fatalf("probe-local DeadlineExceeded while parent live must fail open, got %v", err)
		}
		if err := guard.checkTarget(context.Background(), strategy.SourcePush, false, open, "127.0.0.1", 22); err != nil {
			t.Fatalf("second call after probe-local deadline must also fail open, got %v", err)
		}
		if calls.Load() != 2 {
			t.Fatalf("probe-local DeadlineExceeded must not be cached as negative outcome, expected 2 probe calls, got %d", calls.Load())
		}
	})

	t.Run("dns-gaierror-and-inconclusive-errors-fail-open", func(t *testing.T) {
		ep := &spyProbeEndpoint{Endpoint: endpoint.NewLocal()}
		// RFC 6761 .invalid domain triggers socket.gaierror -> exit 43 -> fail open.
		if err := probeDirectTCP(context.Background(), ep, "nonexistent.dragfm-probe.invalid", 22); err != nil {
			t.Fatalf("resolver gaierror must fail open, got %v", err)
		}
		epDenied := &spyProbeEndpoint{Endpoint: endpoint.NewLocal(), execErr: errors.New("probe shell unavailable")}
		if err := probeDirectTCP(context.Background(), epDenied, "127.0.0.1", 1); err != nil {
			t.Fatalf("missing probe runtime must fail open, got %v", err)
		}
		guard := newDirectDirectionGuard()
		failOpen := func(context.Context) (endpoint.Endpoint, func(), error) {
			return nil, nil, errors.New("fork busy")
		}
		if err := guard.checkTarget(context.Background(), strategy.SourcePush, false, failOpen, "127.0.0.1", 1); err != nil {
			t.Fatalf("fork failure must fail open, got %v", err)
		}
	})

	t.Run("cancelled-context-returns-canceled", func(t *testing.T) {
		ep := &spyProbeEndpoint{Endpoint: endpoint.NewLocal()}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := probeDirectTCP(ctx, ep, "127.0.0.1", 1)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	})
}
