package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBlockedParentIsNamed: when a path component is a regular file,
// MkdirAll says "mkdir <leaf>: file exists", which reads as a contradiction.
// The message must name the component that actually blocks creation.
func TestBlockedParentIsNamed(t *testing.T) {
	root := t.TempDir()
	blocker := filepath.Join(root, ".local", "state")
	if err := os.MkdirAll(filepath.Dir(blocker), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Open(filepath.Join(blocker, "golder-bilibili"), Options{})
	if err == nil {
		t.Fatal("expected an error for a blocked parent")
	}
	if !strings.Contains(err.Error(), blocker) {
		t.Fatalf("message does not name the blocker %q: %v", blocker, err)
	}
	if !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("message does not explain the problem: %v", err)
	}
}

// TestOpenCreatesPrivateDir is the happy path: Open makes the directory
// owner-only and fills every path inside it.
func TestOpenCreatesPrivateDir(t *testing.T) {
	root := t.TempDir()
	s, err := Open(filepath.Join(root, "state"), Options{SessionFile: "cookies.json"})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("mode = %o, want 700", info.Mode().Perm())
	}
	if s.Session != filepath.Join(s.Dir, "cookies.json") {
		t.Fatalf("session path = %q", s.Session)
	}
}

// TestSymlinkStateDirIsRefused: credentials must not live behind a symlink.
func TestSymlinkStateDirIsRefused(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "real")
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := Open(link, Options{}); err == nil {
		t.Fatal("a symlinked state dir must be refused")
	}
}
