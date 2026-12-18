package xcli

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestTUIListStylesAuthorAndContentSeparately(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 80, 20
	m.posts = []Post{
		{Author: "Alice", Handle: "alice", Text: "posted content", Likes: 3, Reposts: 1, Replies: 2},
		{Author: "Bob", Handle: "bob", Text: "second content"},
	}
	m.cursor = 1
	view := m.View()
	if !strings.Contains(view, styleAuthor.Render("Alice")) {
		t.Fatalf("view missing styled author:\n%q", view)
	}
	if !strings.Contains(view, styleContent.Render("posted content")) {
		t.Fatalf("view missing styled content:\n%q", view)
	}
	if !strings.Contains(view, "│") {
		t.Fatal("content line marker missing")
	}
	if !strings.Contains(view, "enter 详情") {
		t.Fatalf("header missing detail hint:\n%q", view)
	}
}

func TestTUIEnterOpensDetailAndEscReturns(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 80, 20
	m.posts = []Post{{
		Author: "Alice", Handle: "alice", Text: "full detail content",
		URL:   "https://x.com/alice/status/1",
		Likes: 3, Reposts: 2, Replies: 1, Quotes: 4, Views: 100,
	}}
	m.cursor = 0

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil || !m.detail {
		t.Fatalf("enter: cmd=%v detail=%v", cmd != nil, m.detail)
	}
	view := m.View()
	for _, want := range []string{"X 帖子详情", "Alice", "@alice", "full detail content", "♥ 3", "👁 100", "https://x.com/alice/status/1"} {
		if !strings.Contains(view, want) {
			t.Fatalf("detail view missing %q:\n%s", want, view)
		}
	}

	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd != nil || m.detail {
		t.Fatalf("esc: cmd=%v detail=%v", cmd != nil, m.detail)
	}
	if view := m.View(); !strings.Contains(view, "Alice") || strings.Contains(view, "X 帖子详情") {
		t.Fatalf("esc did not return to list:\n%s", view)
	}
}

func TestTUIDetailScrollsLongPost(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 40, 10
	m.posts = []Post{{Author: "Alice", Handle: "alice", Text: strings.Repeat("long line\n", 40)}}
	m.cursor = 0
	m.detail = true
	maxScroll := m.detailMaxScroll()
	if maxScroll == 0 {
		t.Fatal("long post must overflow detail viewport")
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if m.detailScroll != 1 {
		t.Fatalf("detailScroll after j = %d, want 1", m.detailScroll)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
	if m.detailScroll != maxScroll {
		t.Fatalf("detailScroll after G = %d, want %d", m.detailScroll, maxScroll)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	if m.detailScroll != maxScroll-1 {
		t.Fatalf("detailScroll after k = %d, want %d", m.detailScroll, maxScroll-1)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})
	if m.detailScroll != 0 {
		t.Fatalf("detailScroll after g = %d, want 0", m.detailScroll)
	}
}

func TestTUIKeyCStartsReplyForSelectedPost(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 80, 20
	m.posts = []Post{{
		Author: "Alice", Handle: "alice", Text: "hello",
		URL: "https://x.com/alice/status/1",
	}}
	m.cursor = 0
	m.detail = true

	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	if !m.posting || m.replyURL != "https://x.com/alice/status/1" {
		t.Fatalf("reply mode not started: posting=%v replyURL=%q", m.posting, m.replyURL)
	}
	if !strings.Contains(m.postInput.Placeholder, "@alice") {
		t.Fatalf("reply placeholder = %q", m.postInput.Placeholder)
	}
	if view := m.View(); !strings.Contains(view, "Enter 评论") {
		t.Fatalf("reply prompt missing:\n%s", view)
	}

	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.posting || m.replyURL != "" {
		t.Fatalf("esc did not cancel reply: posting=%v replyURL=%q", m.posting, m.replyURL)
	}
}
