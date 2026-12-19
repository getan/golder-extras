package xhscli

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestTUIEnterOpensDetailAndEscReturns(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 80, 20
	m.notes = []Note{{
		Author: "某作者",
		Title:  "这是一条笔记标题",
		URL:    "https://www.xiaohongshu.com/explore/note1",
	}}
	m.cursor = 0
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || !m.detail || !m.detailLoading {
		t.Fatalf("enter: cmd=%v detail=%v loading=%v", cmd != nil, m.detail, m.detailLoading)
	}
	if view := m.View(); !strings.Contains(view, "正文加载中…") {
		t.Fatalf("detail loading state missing:\n%s", view)
	}
	full := Note{
		ID:     "note1",
		Author: "某作者",
		Title:  "这是一条笔记标题",
		Desc:   "完整正文第一段\n完整正文第二段",
		URL:    "https://www.xiaohongshu.com/explore/note1",
		Likes:  3, Collects: 2, Comments: 1,
	}
	_, _ = m.Update(tuiDetailMsg{note: full, url: m.detailURL})
	view := m.View()
	for _, want := range []string{"笔记详情", "某作者", "这是一条笔记标题", "完整正文第一段", "完整正文第二段", "♥ 3", "链接:", "https://www.xiaohongshu.com/explore/note1"} {
		if !strings.Contains(view, want) {
			t.Fatalf("detail view missing %q:\n%s", want, view)
		}
	}
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd != nil || m.detail {
		t.Fatalf("esc: cmd=%v detail=%v", cmd != nil, m.detail)
	}
	if view := m.View(); !strings.Contains(view, "某作者") || strings.Contains(view, "笔记详情") {
		t.Fatalf("esc did not return to list:\n%s", view)
	}
}

func TestTUIDetailScrollsLongNote(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 40, 10
	m.notes = []Note{{Author: "某作者", Desc: strings.Repeat("很长很长的正文内容\n", 30)}}
	m.cursor = 0
	m.detail = true
	maxScroll := m.detailMaxScroll()
	if maxScroll == 0 {
		t.Fatal("long note must overflow detail viewport")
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
