package xhscli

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
		t.Fatalf("XHS TUI header missing version %q: %q", "v"+Version, firstLine)
	}
}

func TestTUIListShowsNoteTextWhenDescEmpty(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 20
	m.notes = []Note{{
		Author: "某作者",
		Title:  "这是一条笔记标题",
		Desc:   "",
	}}
	view := m.View()
	if !strings.Contains(view, "这是一条笔记标题") {
		t.Fatalf("TUI list did not show note title:\n%s", view)
	}
	if !strings.Contains(view, "某作者") {
		t.Fatalf("TUI list did not show author:\n%s", view)
	}
}
