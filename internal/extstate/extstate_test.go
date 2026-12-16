package extstate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSharedStateDirUsesExtensionHome(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GOLDER_HOME", root)
	home := filepath.Join(root, "extensions", "mcp-demo", "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	got, ok, err := SharedStateDir("demo", ".local/state/golder-demo")
	if err != nil || !ok {
		t.Fatalf("got %q ok=%v err=%v", got, ok, err)
	}
	if want := filepath.Join(home, ".local/state/golder-demo"); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
