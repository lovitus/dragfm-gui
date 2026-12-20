package webgui

import (
	"context"
	"testing"

	"github.com/flyssh/flyssh/pkg/connector"
	"github.com/lovitus/dragfm-gui/internal/config"
)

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
