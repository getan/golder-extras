package necli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestConnectStepsRequestsPersistentHome covers the registration that keeps a
// login and a socket across sessions: without --state-dir Golder gives the
// extension a throwaway HOME, so every session would have to sign in again.
func TestConnectStepsRequestsPersistentHome(t *testing.T) {
	steps := connectSteps("/opt/bin/golder-netease", "", true)
	if len(steps) != 4 {
		t.Fatalf("steps = %d, want remove/add/enable/connect", len(steps))
	}
	add := strings.Join(steps[1], " ")
	if !strings.Contains(add, "--state-dir") {
		t.Fatalf("add step lost --state-dir: %s", add)
	}
	// The flag must come before the "--" terminator: everything after it is the
	// extension's own argv, not a Golder option.
	if strings.Index(add, "--state-dir") > strings.Index(add, "-- /opt/bin/golder-netease") {
		t.Fatalf("--state-dir landed after the terminator: %s", add)
	}
	if !slices.Contains(steps[1], "mcp") || !slices.Contains(steps[2], "enable") ||
		!slices.Contains(steps[3], "connect") || !slices.Contains(steps[3], "netease") {
		t.Fatalf("unexpected steps: %v", steps)
	}
}

// TestConnectStepsKeepsOlderGoldersWorking: a Golder without the flag must not
// receive it, or every registration on that version would fail.
func TestConnectStepsKeepsOlderGoldersWorking(t *testing.T) {
	add := strings.Join(connectSteps("/opt/bin/golder-netease", "", false)[1], " ")
	if strings.Contains(add, "--state-dir") {
		t.Fatalf("add step used a flag golder does not know: %s", add)
	}
}

// TestConnectStepsKeepsPersistentAdapterInsideExtensionHome: with --state-dir
// the adapter must use its private HOME; forwarding the user's custom state
// path would be denied by the extension sandbox. The cookie is seeded instead.
func TestConnectStepsKeepsPersistentAdapterInsideExtensionHome(t *testing.T) {
	add := strings.Join(connectSteps("/opt/bin/golder-netease", "/tmp/player-state", true)[1], " ")
	if strings.Contains(add, "--state /tmp/player-state") {
		t.Fatalf("persistent adapter was pointed at the user state: %s", add)
	}
	// Without a persistent HOME there is no sandbox path to protect, so an
	// explicit non-default directory still reaches the adapter.
	add = strings.Join(connectSteps("/opt/bin/golder-netease", "/tmp/player-state", false)[1], " ")
	if !strings.Contains(add, "--state /tmp/player-state") {
		t.Fatalf("non-persistent adapter lost its state directory: %s", add)
	}
	// A default state directory is implied by HOME and must not be repeated.
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("no home directory: %v", err)
	}
	def := filepath.Join(home, ".local", "state", "golder-netease")
	if strings.Contains(strings.Join(connectSteps("/opt/bin/golder-netease", def, true)[1], " "), "--state ") {
		t.Fatalf("default state directory was forwarded: %s", def)
	}
}
