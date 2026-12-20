package localhans

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPrepareUsesPrivateApplicationCache(t *testing.T) {
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	directory, binaryPath, identity, err := prepare([]byte("official-hans-payload"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(directory) })
	if !strings.HasPrefix(directory, filepath.Join(cache, "dragfm-gui", "hans")+string(filepath.Separator)) {
		t.Fatalf("Hans directory escaped application cache: %q", directory)
	}
	info, err := os.Stat(directory)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0700 {
		t.Fatalf("Hans directory mode=%o want 700", info.Mode().Perm())
	}
	if _, err := os.Stat(binaryPath); err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(identity) != directory {
		t.Fatalf("identity escaped task directory: %q", identity)
	}
}

func TestCleanupStaleOnlyRemovesMarkedHansDirectories(t *testing.T) {
	root := t.TempDir()
	stale := filepath.Join(root, ".dragfm-hans-stale")
	if err := os.Mkdir(stale, 0700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(ownershipMarker{Version: markerVersion, Created: time.Now().Add(-48 * time.Hour), Nonce: "owned"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stale, markerName), data, 0600); err != nil {
		t.Fatal(err)
	}
	unmarked := filepath.Join(root, ".dragfm-hans-unmarked")
	if err := os.Mkdir(unmarked, 0700); err != nil {
		t.Fatal(err)
	}
	cleanupStale(root, time.Now())
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale marked directory was not removed: %v", err)
	}
	if _, err := os.Stat(unmarked); err != nil {
		t.Fatalf("unmarked directory was removed or inaccessible: %v", err)
	}
}
