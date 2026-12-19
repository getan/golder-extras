package wbcli

import (
	"strings"
	"testing"
)

func TestTUIHeaderShowsVersion(t *testing.T) {
	m := &TUI{width: 100, height: 20, seen: map[int64]bool{}}
	view := m.View()
	firstLine := strings.SplitN(view, "\n", 2)[0]
	if !strings.Contains(firstLine, "v"+Version) {
		t.Fatalf("Weibo TUI header missing version %q: %q", "v"+Version, firstLine)
	}
}
