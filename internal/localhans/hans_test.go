package localhans

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
