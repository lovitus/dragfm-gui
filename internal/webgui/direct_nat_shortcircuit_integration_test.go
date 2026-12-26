//go:build integration && !windows

package webgui

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lovitus/dragfm-gui/internal/endpoint"
	"github.com/lovitus/dragfm-gui/internal/strategy"
	"github.com/lovitus/dragfm-gui/internal/transfer"
)

// TestHostedDirectUnreachableShortCircuitsBeforeNATTimeout simulates a real
// NAT blackhole (iptables DROP on peer TCP/22) and verifies direct source-push
// rsync+scp attempts short-circuit after one bounded TCP probe instead of
// repeatedly stalling on 15s agent + system SSH dial timeouts (~60s+).
func TestHostedDirectUnreachableShortCircuitsBeforeNATTimeout(t *testing.T) {
	if os.Getenv("DRAGFM_E2E_SOURCE_SSH") == "" {
		t.Skip("disposable SSH fixtures are not configured")
	}
	source, target, document := fixtureEndpoints(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	sourceRoot, targetRoot := remoteTempDir(t, ctx, source), remoteTempDir(t, ctx, target)
	defer source.Remove(context.Background(), sourceRoot, true)
	defer target.Remove(context.Background(), targetRoot, true)

	// Drop all TCP SYN packets from source to target's SSH port (real NAT blackhole).
	rule := "OUTPUT -d " + shellQuote(target.ConnectionHost()) + " -p tcp --dport 22 -j DROP"
	if err := source.Exec(ctx, "sudo -n iptables -I "+rule, endpoint.ExecOptions{}); err != nil {
		t.Fatalf("install blackhole iptables rule: %v", err)
	}
	defer source.Exec(context.Background(), "sudo -n iptables -D "+rule, endpoint.ExecOptions{})

	app := New(filepath.Join(t.TempDir(), "unused.vault"))
	defer app.Lock()
	app.document = document

	operation := transfer.Operation{
		Source:      source,
		Destination: target,
		SourcePath:  source.Join(sourceRoot, "nat-blackhole.bin"),
		TargetPath:  target.Join(targetRoot, "nat-blackhole.bin"),
	}
	writeRemoteFile(t, ctx, source, operation.SourcePath, "nat-blackhole-short-circuit-payload")
	preflight := mustPreflight(t, ctx, operation)
	allAttempts, _ := app.transferAttempts(operation, preflight)

	// Exercise the ordinary direct source-push rsync + scp attempts so the
	// test isolates the ordinary-user blackhole short-circuit without
	// suppressing approved elevated routes (which run under a separate UID).
	var pushNative []strategy.Attempt
	for _, attempt := range allAttempts {
		if attempt.Tier == strategy.Direct && attempt.Direction == strategy.SourcePush && !attempt.Elevated && (attempt.Method == strategy.Rsync || attempt.Method == strategy.SCP) {
			attempt.Risk = ""
			attempt.Risks = nil
			pushNative = append(pushNative, attempt)
		}
	}
	if len(pushNative) != 2 {
		t.Fatalf("expected 2 ordinary direct source-push native attempts (rsync+scp), got %d", len(pushNative))
	}

	started := time.Now()
	var failedCount int
	err := strategy.Execute(ctx, pushNative, func(context.Context, strategy.Risk, strategy.Attempt) error { return nil }, func(e strategy.Event) {
		if e.Stage == "failed" {
			failedCount++
		}
	})
	elapsed := time.Since(started)
	if err == nil {
		t.Fatal("expected source-push direct attempts to fail under NAT blackhole DROP")
	}
	if failedCount != len(pushNative) {
		t.Fatalf("expected %d failed attempt events, got %d", len(pushNative), failedCount)
	}
	t.Logf("direct source-push NAT blackhole (%d attempts) elapsed=%s", len(pushNative), elapsed)
	if elapsed >= 12*time.Second {
		t.Fatalf("DIRECT_NAT_BLACKHOLE_SLOW: %d direct source-push attempts took %s under NAT DROP (expected <12s via single 3s TCP pre-check short-circuit)", len(pushNative), elapsed)
	}
}
