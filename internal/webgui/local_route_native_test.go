package webgui

import (
	"context"
	"testing"

	"github.com/lovitus/dragfm-gui/internal/endpoint"
	"github.com/lovitus/dragfm-gui/internal/strategy"
	"github.com/lovitus/dragfm-gui/internal/transfer"
)

func TestLocalRoutedOperationUsesRootRemoteWithoutReplacingApprovedLocalView(t *testing.T) {
	app := New(t.TempDir() + "/unused.vault")
	defer app.Lock()

	local := endpoint.NewLocal()
	approvedLocal := endpoint.NewSudoLocal("")
	ordinary := &endpoint.Remote{}
	root := &endpoint.Remote{}
	operation := transfer.Operation{Source: local, Destination: ordinary, SourcePath: "/source", TargetPath: "/target", Move: true}
	_, access := newTransferAccess(context.Background(), app, operation)
	access.files[strategy.TargetPull] = ordinary
	access.files[strategy.SourcePush] = approvedLocal
	access.baseline = &transfer.Manifest{}

	got := localRoutedOperationWithRemote(access, operation, root, strategy.SourcePush)
	if got.Source != approvedLocal || got.Destination != root {
		t.Fatalf("root native push replaced endpoint views: source=%T destination=%T", got.Source, got.Destination)
	}
	if got.Baseline != access.baseline || !got.PreserveOwner {
		t.Fatalf("root native push lost task metadata: baseline=%p preserve-owner=%t", got.Baseline, got.PreserveOwner)
	}

	pullOperation := transfer.Operation{Source: ordinary, Destination: local, SourcePath: "/source", TargetPath: "/target"}
	_, pullAccess := newTransferAccess(context.Background(), app, pullOperation)
	pullAccess.files[strategy.SourcePush] = ordinary
	pullAccess.files[strategy.TargetPull] = approvedLocal
	gotPull := localRoutedOperationWithRemote(pullAccess, pullOperation, root, strategy.TargetPull)
	if gotPull.Source != root || gotPull.Destination != approvedLocal {
		t.Fatalf("root native pull replaced endpoint views: source=%T destination=%T", gotPull.Source, gotPull.Destination)
	}
}

func TestNativeRemoteMarkerPreservesExplicitRootSession(t *testing.T) {
	app := New(t.TempDir() + "/unused.vault")
	defer app.Lock()

	ordinary, root := &endpoint.Remote{}, &endpoint.Remote{}
	operation := transfer.Operation{Source: endpoint.NewLocal(), Destination: root, SourcePath: "/source", TargetPath: "/target"}
	ctx, access := newTransferAccess(context.Background(), app, operation)
	access.files[strategy.TargetPull] = ordinary
	marked := context.WithValue(ctx, preserveNativeRemoteKey{}, true)
	got := fileOperationKeepingRemote(marked, operation, root)
	if got.Destination != root {
		t.Fatalf("explicit root session was replaced by ordinary view: got=%T", got.Destination)
	}
}
