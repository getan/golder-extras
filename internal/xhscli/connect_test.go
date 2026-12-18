package xhscli

import (
	"strings"
	"testing"
)

func TestConnectStepsIncludeCatalogProbe(t *testing.T) {
	steps := connectSteps("/opt/bin/golder-xhs", "/home/u/.local/state/golder-xhs", true)
	if len(steps) != 4 {
		t.Fatalf("steps = %d, want remove/add/enable/connect", len(steps))
	}
	add := strings.Join(steps[1], " ")
	if !strings.Contains(add, "--state-dir") {
		t.Fatalf("add lost --state-dir: %s", add)
	}
	if got := strings.Join(steps[3], " "); got != "mcp connect xhs" {
		t.Fatalf("catalog probe step = %q, want mcp connect xhs", got)
	}
}
