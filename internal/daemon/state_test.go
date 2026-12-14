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

// TestSymlinkedAncestorIsNotBlamed: macOS /var is a symlink to /private/var.
// Resolving ancestors with Lstat made the error blame /var ("exists and is not
// a directory") instead of the file that actually blocked creation, so the
// message pointed at the operating system.
func TestSymlinkedAncestorIsNotBlamed(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	if err := os.MkdirAll(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	blocker := filepath.Join(link, "state")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Open(filepath.Join(blocker, "golder-bilibili"), Options{})
	if err == nil {
		t.Fatal("expected an error for a blocked parent")
	}
	// Parse the accused component out of "…: <path> exists and is not a
	// directory". A substring test on the whole message passed even when the
	// wrong component was blamed, because the accused path is always a prefix
	// of the requested one.
	const marker = " exists and is not a directory"
	idx := strings.Index(err.Error(), marker)
	if idx < 0 {
		t.Fatalf("message does not explain the problem: %v", err)
	}
	head := err.Error()[:idx]
	sep := strings.LastIndex(head, ": ")
	if sep < 0 {
		t.Fatalf("cannot parse the accused path from %q", err.Error())
	}
	accused := strings.TrimSpace(head[sep+2:])
	if accused != blocker {
		t.Fatalf("accused %q, want the blocking file %q (symlinked ancestors are fine)", accused, blocker)
	}
}
