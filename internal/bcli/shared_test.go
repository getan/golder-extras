package bcli

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestSharedStateDirUsesExtensionHome(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GOLDER_HOME", root)
	home := filepath.Join(root, "extensions", "mcp-bilibili", "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	got, ok, err := SharedStateDir()
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("extension HOME was not detected")
	}
	want := filepath.Join(home, ".local", "state", "golder-bilibili")
	if got != want {
		t.Fatalf("shared state = %q, want %q", got, want)
	}
}

func TestSharedStateDirAbsent(t *testing.T) {
	t.Setenv("GOLDER_HOME", t.TempDir())
	if got, ok, err := SharedStateDir(); err != nil || ok || got != "" {
		t.Fatalf("before connect: got %q, ok=%v, err=%v", got, ok, err)
	}
}

func TestSeedExtensionCreatesSharedHomeWithoutSession(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GOLDER_HOME", root)
	state := State{Dir: t.TempDir(), Session: filepath.Join(t.TempDir(), "cookies.json")}
	if err := seedExtension(state, io.Discard); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "extensions", "mcp-bilibili", "home")
	if info, err := os.Stat(home); err != nil || !info.IsDir() {
		t.Fatalf("extension HOME was not created: %v", err)
	}
}
