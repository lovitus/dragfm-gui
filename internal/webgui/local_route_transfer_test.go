package webgui

import (
	"context"
	"errors"
	"testing"

	"github.com/flyssh/flyssh/pkg/connector"
	"github.com/lovitus/dragfm-gui/internal/config"
	"github.com/lovitus/dragfm-gui/internal/endpoint"
	"github.com/lovitus/dragfm-gui/internal/strategy"
	"github.com/lovitus/dragfm-gui/internal/transfer"
)

func TestControllerTransferRoutePlacesRelayBeforeTargetAndReplacesTargetProxy(t *testing.T) {
	app := New(t.TempDir() + "/unused.vault")
	defer app.Lock()
	app.document = config.Document{
		Version: 2,
		Hosts: []config.Host{{
			ID:              "target",
			Name:            "target",
			RouteSpec:       `target@192.0.2.20:2222 target-hop@192.0.2.21:22`,
			HopFingerprints: []string{"SHA256:target-first", "SHA256:target-final"},
		}},
	}
	proxy := &connector.SOCKS5{Address: "192.0.2.60:1080", Username: "proxy-user", Password: "proxy-pass"}
	prefix := []connector.Hop{{Host: "198.51.100.10", Port: 41122, User: "relay", Credentials: connector.Credentials{Password: "relay-pass"}}}
	route, err := app.controllerTransferRoute(context.Background(), app.document.Hosts[0], proxy, prefix)
	if err != nil {
		t.Fatal(err)
	}
	if len(route.Hops) != 3 || route.Hops[0].Host != "198.51.100.10" || route.Hops[1].Host != "192.0.2.20" || route.Hops[2].Host != "192.0.2.21" {
		t.Fatalf("unexpected composed route: %#v", route.Hops)
	}
	if route.SOCKS != proxy || route.SOCKS.Address != proxy.Address || route.SOCKS.Password != proxy.Password {
		t.Fatalf("selected proxy was not retained: %#v", route.SOCKS)
	}
}

func TestControllerTransferRouteClearsTargetProxyWhenUsingDirectRelay(t *testing.T) {
	app := New(t.TempDir() + "/unused.vault")
	defer app.Lock()
	app.document = config.Document{
		Version: 2,
		Hosts: []config.Host{{
			ID:              "target",
			Name:            "target",
			RouteSpec:       `target@192.0.2.20:22`,
			HopFingerprints: []string{"SHA256:target-pin"},
			DefaultSOCKSID:  "target-proxy",
		}},
		SOCKS: []config.SOCKSProxy{{ID: "target-proxy", Name: "target-proxy", Spec: "not-a-socks-route", Disabled: true}},
	}
	prefix := []connector.Hop{{Host: "198.51.100.10", Port: 41122, User: "relay"}}
	route, err := app.controllerTransferRoute(context.Background(), app.document.Hosts[0], nil, prefix)
	if err != nil {
		t.Fatal(err)
	}
	if route.SOCKS != nil {
		t.Fatalf("target SOCKS leaked into direct relay route: %#v", route.SOCKS)
	}
}

func TestLocalHansFinalHopUsesTunnelAddress(t *testing.T) {
	app := New(t.TempDir() + "/unused.vault")
	defer app.Lock()
	app.document = config.Document{Version: 2, Hosts: []config.Host{{
		ID: "target", Name: "target", RouteSpec: `target@192.0.2.20:2222 relay@192.0.2.21:22`,
		HopFingerprints: []string{"SHA256:first", "SHA256:final"},
	}}}
	route, err := app.controllerTransferRoute(context.Background(), app.document.Hosts[0], &connector.SOCKS5{Address: "127.0.0.1:1080"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := overrideFinalHopHost(&route, "10.253.78.1"); err != nil {
		t.Fatal(err)
	}
	if got := route.Hops[len(route.Hops)-1].Host; got != "10.253.78.1" {
		t.Fatalf("Hans final hop=%q", got)
	}
	if len(route.Hops) != 1 || route.Hops[0].User != "relay" || route.Hops[0].Port != 22 {
		t.Fatalf("Hans override did not retain only final hop: %#v", route.Hops)
	}
}

func TestLocalHansFinalHopRejectsNonIP(t *testing.T) {
	route := connector.Route{Hops: []connector.Hop{{Host: "192.0.2.20", Port: 22}}}
	if err := overrideFinalHopHost(&route, "remote.example"); err == nil {
		t.Fatal("expected non-IP Hans address to be rejected")
	}
}

func TestRoutedLocalOperationKeepsFallbackRemoteAndApprovedLocalView(t *testing.T) {
	app := New(t.TempDir() + "/unused.vault")
	defer app.Lock()

	localSource, localTarget := endpoint.NewLocal(), endpoint.NewLocal()
	approvedSource, approvedTarget := endpoint.NewLocal(), endpoint.NewLocal()
	remote := &endpoint.Remote{}

	push := transfer.Operation{Source: localSource, Destination: remote, SourcePath: "/source", TargetPath: "/target"}
	pushCtx, pushAccess := newTransferAccess(context.Background(), app, push)
	pushAccess.files[strategy.SourcePush] = approvedSource
	gotPush := fileOperationKeepingRemote(pushCtx, transfer.Operation{
		Source: localSource, Destination: remote,
		SourcePath: push.SourcePath, TargetPath: push.TargetPath,
	}, remote)
	if gotPush.Source != approvedSource || gotPush.Destination != remote {
		t.Fatalf("source-push route replaced the fallback remote or local approved view: source=%T destination=%T", gotPush.Source, gotPush.Destination)
	}

	pull := transfer.Operation{Source: remote, Destination: localTarget, SourcePath: "/source", TargetPath: "/target"}
	pullCtx, pullAccess := newTransferAccess(context.Background(), app, pull)
	pullAccess.files[strategy.TargetPull] = approvedTarget
	gotPull := fileOperationKeepingRemote(pullCtx, transfer.Operation{
		Source: remote, Destination: localTarget,
		SourcePath: pull.SourcePath, TargetPath: pull.TargetPath,
	}, remote)
	if gotPull.Source != remote || gotPull.Destination != approvedTarget {
		t.Fatalf("target-pull route replaced the fallback remote or local approved view: source=%T destination=%T", gotPull.Source, gotPull.Destination)
	}
}

func TestRoutedLocalOperationKeepsApprovedRemotePrivilegedView(t *testing.T) {
	app := New(t.TempDir() + "/unused.vault")
	defer app.Lock()

	ordinary := &endpoint.Remote{}
	privileged := &endpoint.Remote{}
	operation := transfer.Operation{Source: privileged, Destination: endpoint.NewLocal(), SourcePath: "/protected/source", TargetPath: "/tmp/source"}
	ctx, access := newTransferAccess(context.Background(), app, operation)
	access.files[strategy.SourcePush] = privileged
	access.approved[strategy.SourcePush] = true

	got := fileOperationKeepingRemote(ctx, transfer.Operation{
		Source: privileged, Destination: endpoint.NewLocal(), SourcePath: operation.SourcePath, TargetPath: operation.TargetPath,
	}, ordinary)
	if got.Source != privileged {
		t.Fatalf("routed transfer replaced approved remote privileged view: got=%T want=%T", got.Source, privileged)
	}
}

func TestLocalRouteTimeoutRemainsRetryableWhileTaskCancellationDoesNot(t *testing.T) {
	routeFailure := retryableLocalRouteFailure(context.Background(), context.DeadlineExceeded)
	if !transfer.Retryable(routeFailure) || errors.Is(routeFailure, context.DeadlineExceeded) {
		t.Fatalf("candidate timeout became a terminal task deadline: %v", routeFailure)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelled := retryableLocalRouteFailure(ctx, context.DeadlineExceeded)
	if transfer.Retryable(cancelled) || !errors.Is(cancelled, context.DeadlineExceeded) {
		t.Fatalf("task cancellation was converted to a retryable route failure: %v", cancelled)
	}
}

func TestLocalRemotePlanPlacesPoolsBeforeControllerRelay(t *testing.T) {
	app := New(t.TempDir() + "/unused.vault")
	defer app.Lock()
	local := endpoint.NewLocal()
	remote := &endpoint.Remote{}
	operation := transfer.Operation{
		Source: local, Destination: remote,
		SourcePath: "/source", TargetPath: "/target",
	}
	preflight := transfer.PreflightReport{
		SourceCapabilities: transfer.EndpointCapabilities{Tools: map[string]bool{"ncat": true}},
		TargetCapabilities: transfer.EndpointCapabilities{Tools: map[string]bool{"ncat": true}},
	}
	attempts, _ := app.transferAttemptsWithSudoProbe(operation, preflight, func(string) error { return nil })
	if len(attempts) != 8 {
		t.Fatalf("local↔SSH plan length=%d want=8: %#v", len(attempts), attempts)
	}
	want := []struct {
		tier   strategy.Tier
		method strategy.Method
		group  bool
	}{
		{strategy.Direct, strategy.Rsync, false},
		{strategy.Direct, strategy.SCP, false},
		{strategy.Direct, strategy.EncryptedStream, false},
		{strategy.Direct, strategy.NcatTar, false},
		{strategy.SOCKSPool, "", true},
		{strategy.JumpPool, "", true},
		{strategy.Hans, "", true},
		{strategy.ControllerRelay, strategy.MemoryStream, false},
	}
	for index, expected := range want {
		got := attempts[index]
		if got.Tier != expected.tier || got.Method != expected.method || got.Group != expected.group || got.Run == nil {
			t.Fatalf("attempt[%d]=%#v want tier=%s method=%s group=%t", index, got, expected.tier, expected.method, expected.group)
		}
	}
}
