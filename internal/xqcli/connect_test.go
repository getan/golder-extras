package xqcli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestConnectStepsRequestsPersistentHome covers the registration that keeps a
// login and a socket across sessions. The extension must use its own private
// HOME: forwarding the user's directory is denied by Golder's sandbox and the
// handshake fails before any tool is listed.
func TestConnectStepsRequestsPersistentHome(t *testing.T) {
	dir := "/home/u/.local/state/golder-xueqiu"
	steps := connectSteps("/opt/bin/golder-xueqiu", dir, true)
	if len(steps) != 4 {
		t.Fatalf("steps = %d, want remove/add/enable/connect", len(steps))
	}
	add := strings.Join(steps[1], " ")
	if !strings.Contains(add, "--state-dir") {
		t.Fatalf("add step lost --state-dir: %s", add)
	}
	// The flag is a Golder option and must come before the "--" terminator.
	if strings.Index(add, "--state-dir") > strings.Index(add, "-- /opt/bin/golder-xueqiu") {
		t.Fatalf("--state-dir landed after the terminator: %s", add)
	}
	if strings.Contains(add, "--state ") {
		t.Fatalf("persistent registration forwarded the user's state into the sandbox: %s", add)
	}
	if steps[1][2] != "xueqiu" || steps[2][2] != "xueqiu" || steps[3][2] != "xueqiu" {
		t.Fatalf("registration does not name xueqiu: %v", steps)
	}
	if got := strings.Join(steps[3], " "); got != "mcp connect xueqiu" {
		t.Fatalf("catalog probe step = %q, want mcp connect xueqiu", got)
	}
}

// TestConnectStepsKeepsOlderGoldersWorking: a Golder without the flag must not
// receive it, or every registration on that version would fail.
func TestConnectStepsKeepsOlderGoldersWorking(t *testing.T) {
	add := strings.Join(connectSteps("/opt/bin/golder-xueqiu", "", false)[1], " ")
	if strings.Contains(add, "--state-dir") {
		t.Fatalf("add step used a flag golder does not know: %s", add)
	}
}

// TestConnectStepsForwardsStateWhenNeeded: without --state-dir the extension
// inherits the user's HOME, so a default directory resolves correctly and is
// not repeated, while an explicit non-default one is forwarded.
func TestConnectStepsForwardsStateWhenNeeded(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("no home directory: %v", err)
	}
	def := filepath.Join(home, ".local", "state", "golder-xueqiu")
	if strings.Contains(strings.Join(connectSteps("/opt/bin/golder-xueqiu", def, false)[1], " "), "--state ") {
		t.Fatalf("non-persistent registration repeated the default directory: %s", def)
	}
	add := strings.Join(connectSteps("/opt/bin/golder-xueqiu", "/tmp/xq-state", false)[1], " ")
	if !strings.Contains(add, "--state /tmp/xq-state") {
		t.Fatalf("adapter lost its explicit state directory: %s", add)
	}
}

func TestExtensionHomeHonorsGolderHome(t *testing.T) {
	t.Setenv("GOLDER_HOME", "/tmp/gh")
	home, err := extensionHome()
	if err != nil {
		t.Fatal(err)
	}
	want := "/tmp/gh/extensions/mcp-xueqiu/home"
	if home != want {
		t.Fatalf("extensionHome = %q, want %q", home, want)
	}
}

// TestSeedExtensionCookie copies the session and keeps it owner-only; the
// extension's sandbox can read this copy even though it cannot read the
// user's state directory.
func TestSeedExtensionCookie(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GOLDER_HOME", filepath.Join(root, ".golder"))
	src := filepath.Join(root, "cookies.json")
	if err := os.WriteFile(src, []byte(`{"cookie":"xq_a_token=abc; u=1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := seedExtensionCookie(State{Session: src}, io.Discard); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(root, ".golder", "extensions", "mcp-xueqiu", "home",
		".local", "state", "golder-xueqiu", "cookies.json")
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("seeded cookie missing: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("seeded cookie mode = %o, want 600", perm)
	}
	b, _ := os.ReadFile(dst)
	if !strings.Contains(string(b), "xq_a_token=abc") {
		t.Fatalf("seeded cookie content = %q", b)
	}
}
