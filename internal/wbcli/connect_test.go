package wbcli

import (
	"strings"
	"testing"
)

// TestConnectStepsUseExtensionHome: with --state-dir the extension runs inside
// its own sandboxed HOME, so the user's state path must not be forwarded.
func TestConnectStepsUseExtensionHome(t *testing.T) {
	steps := connectSteps("/opt/bin/golder-weibo", "/home/u/.local/state/golder-weibo", true)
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
	if steps[1][2] != "weibo" || steps[2][2] != "weibo" || steps[3][2] != "weibo" {
		t.Fatalf("registration does not name weibo: %v", steps)
	}
	if got := strings.Join(steps[3], " "); got != "mcp connect weibo" {
		t.Fatalf("catalog probe step = %q, want mcp connect weibo", got)
	}
}

func TestConnectStepsNonPersistent(t *testing.T) {
	add := strings.Join(connectSteps("/opt/bin/golder-weibo", "/tmp/wb", false)[1], " ")
	if strings.Contains(add, "--state-dir") {
		t.Fatalf("older golder was given --state-dir: %s", add)
	}
	if !strings.Contains(add, "--state /tmp/wb") {
		t.Fatalf("explicit state dir was not forwarded: %s", add)
	}
}
