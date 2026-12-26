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
	"github.com/lovitus/dragfm-gui/internal/transfer"
)

type spyProbeEndpoint struct {
	endpoint.Endpoint
	execErr   error
	execCount atomic.Int32
}

func (s *spyProbeEndpoint) Exec(ctx context.Context, command string, options endpoint.ExecOptions) error {
	s.execCount.Add(1)
	if s.execErr != nil {
		return s.execErr
	}
	return s.Endpoint.Exec(ctx, command, options)
}

func TestProbeDirectTCPAndDirectionGuard(t *testing.T) {
	t.Run("reachable-listener-returns-nil", func(t *testing.T) {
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
		if err := probeDirectTCP(context.Background(), ep, "127.0.0.1", port); err != nil {
			t.Fatalf("expected reachable listener to succeed, got %v", err)
		}
		if ep.execCount.Load() != 1 {
			t.Fatalf("expected 1 probe exec, got %d", ep.execCount.Load())
		}
	})

	t.Run("closed-port-reports-unreachable-and-short-circuits", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		ep := &spyProbeEndpoint{Endpoint: endpoint.NewLocal()}
		err = probeDirectTCP(context.Background(), ep, "127.0.0.1", port)
		if err == nil || !strings.Contains(err.Error(), "直连 TCP 预检不可达") {
			t.Fatalf("expected unreachable error, got %v", err)
		}

		// Verify direction guard memoizes unreachable result per direction without repeating probe.
		var calls atomic.Int32
		guard := &directDirectionGuard{
			checked: make(map[strategy.Direction]error),
			probe: func(ctx context.Context, initiator endpoint.Endpoint, host string, p int) error {
				calls.Add(1)
				return probeDirectTCP(ctx, initiator, host, p)
			},
		}
		// Simulate memoization directly on the direction map via probe helper.
		firstErr := guard.probe(context.Background(), ep, "127.0.0.1", port)
		guard.checked[strategy.SourcePush] = firstErr
		if secondErr := guard.check(context.Background(), nil, transfer.Operation{}, strategy.SourcePush); secondErr == nil || !strings.Contains(secondErr.Error(), "直连 TCP 预检不可达") {
			t.Fatalf("expected cached unreachable error, got %v", secondErr)
		}
		if calls.Load() != 1 {
			t.Fatalf("expected short-circuited direction to probe once, got %d", calls.Load())
		}
	})

	t.Run("exec-unavailable-fails-open", func(t *testing.T) {
		ep := &spyProbeEndpoint{Endpoint: endpoint.NewLocal(), execErr: errors.New("probe shell unavailable")}
		if err := probeDirectTCP(context.Background(), ep, "127.0.0.1", 1); err != nil {
			t.Fatalf("missing probe runtime must fail open, got %v", err)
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
