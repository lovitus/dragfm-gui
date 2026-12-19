package webgui

import (
	"context"
	"testing"

	"github.com/flyssh/flyssh/pkg/connector"
	"github.com/lovitus/dragfm-gui/internal/config"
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
		SOCKS: []config.SOCKSProxy{{ID: "target-proxy", Name: "target-proxy", Spec: "user:pass@192.0.2.60:1080"}},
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
