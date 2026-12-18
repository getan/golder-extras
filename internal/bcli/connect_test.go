package bcli

import (
	"strings"
	"testing"
)

// TestConnectStepsUseExtensionHome: with --state-dir the extension runs inside
// its own sandboxed HOME, so the user's state path must not be forwarded.
func TestConnectStepsUseExtensionHome(t *testing.T) {
	steps := connectSteps("/opt/bin/golder-bili", "/home/u/.local/state/golder-bilibili", true)
	if len(steps) != 4 {
		t.Fatalf("steps = %d, want remove/add/enable/connect", len(steps))
	}
	add := strings.Join(steps[1], " ")
	if !strings.Contains(add, "--state-dir") {
		t.Fatalf("add lost --state-dir: %s", add)
	}
	if strings.Contains(add, "--state ") {
		t.Fatalf("persistent registration forwarded the sandboxed path: %s", add)
	}
	if steps[1][2] != mcpID || steps[2][2] != mcpID || steps[3][2] != mcpID {
		t.Fatalf("registration does not name %s: %v", mcpID, steps)
	}
	if got := strings.Join(steps[3], " "); got != "mcp connect "+mcpID {
		t.Fatalf("catalog probe step = %q, want mcp connect %s", got, mcpID)
	}
}

func TestConnectStepsNonPersistent(t *testing.T) {
	add := strings.Join(connectSteps("/opt/bin/golder-bili", "/tmp/bili", false)[1], " ")
	if strings.Contains(add, "--state-dir") {
		t.Fatalf("older golder was given --state-dir: %s", add)
	}
	if !strings.Contains(add, "--state /tmp/bili") {
		t.Fatalf("explicit state dir was not forwarded: %s", add)
	}
}
