package feishucli

import (
	"context"
	"strings"
	"testing"
)

func TestTUIHeaderShowsVersion(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 20
	view := m.View()
	firstLine := strings.SplitN(view, "\n", 2)[0]
	if !strings.Contains(firstLine, "v"+Version) {
		t.Fatalf("Feishu TUI header missing version %q: %q", "v"+Version, firstLine)
	}
}
