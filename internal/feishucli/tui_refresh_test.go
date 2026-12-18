package feishucli

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestTUIKeyUpLoadsOlderAndRevealsPage(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 12
	chat := Chat{Index: 0, ID: "c1", Name: "产品群"}
	m.chats = []Chat{chat}
	m.cursor, m.active = 0, 0
	m.activeID, m.activeName = "c1", "产品群"
	m.messages = []Message{
		{Sender: "s", Text: "line-0"},
		{Sender: "s", Text: "line-1"},
		{Sender: "s", Text: "line-2"},
		{Sender: "s", Text: "line-3"},
	}
	m.hasOlder = true

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	if cmd == nil || !m.olderLoading {
		t.Fatalf("u key: cmd=%v olderLoading=%v, want both true", cmd != nil, m.olderLoading)
	}
	if !strings.Contains(m.msg, "更早") {
		t.Fatalf("u key status = %q, want loading older notice", m.msg)
	}
	_, cmd = m.Update(tuiMessagesMsg{
		res: MessagesResult{
			Chat:      "产品群",
			ChatID:    "c1",
			ChatIndex: 0,
			Messages:  []Message{{Sender: "old", Text: "older-0"}, {Sender: "old", Text: "older-1"}},
			HasOlder:  true,
		},
		older:       true,
		revealOlder: true,
		requestChat: &chat,
	})
	if cmd != nil {
		t.Fatal("manual older result should not chain another page")
	}
	if m.olderLoading {
		t.Fatal("olderLoading was not cleared after manual older result")
	}
	if len(m.messages) != 6 || m.messages[0].Text != "older-0" || m.messages[5].Text != "line-3" {
		t.Fatalf("messages after manual older load = %+v", m.messages)
	}
	if m.msgScroll == 0 {
		t.Fatal("u key should reveal newly loaded older page")
	}
	if !strings.Contains(m.View(), "older-0") {
		t.Fatal("view after u key should show newly loaded older message")
	}
}

func TestTUIKeyDownRefreshesLatestAndResetsScroll(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 12
	chat := Chat{Index: 0, ID: "c1", Name: "产品群"}
	m.chats = []Chat{chat}
	m.cursor, m.active = 0, 0
	m.activeID, m.activeName = "c1", "产品群"
	m.messages = []Message{{Sender: "s", Text: "old"}}
	m.hasOlder = true
	m.olderLoading = true
	m.msgScroll = 5

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	if cmd == nil || !m.loading || m.hasOlder || m.olderLoading || m.msgScroll != 0 {
		t.Fatalf("d key state: cmd=%v loading=%v hasOlder=%v olderLoading=%v msgScroll=%d",
			cmd != nil, m.loading, m.hasOlder, m.olderLoading, m.msgScroll)
	}
	if !strings.Contains(m.msg, "向下") {
		t.Fatalf("d key status = %q, want downward refresh notice", m.msg)
	}

	// r stays available as a downward alias.
	m.loading = false
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	if cmd == nil || !m.loading {
		t.Fatalf("r alias: cmd=%v loading=%v, want downward refresh command", cmd != nil, m.loading)
	}
}

func TestTUIKeyUpWithoutOlderScrollsLoadedHistory(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 12
	chat := Chat{Index: 0, ID: "c1", Name: "产品群"}
	m.chats = []Chat{chat}
	m.cursor, m.active = 0, 0
	m.activeID, m.activeName = "c1", "产品群"
	for i := 0; i < 6; i++ {
		m.messages = append(m.messages, Message{Sender: "s", Text: "line"})
	}
	m.hasOlder = false

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	if cmd != nil {
		t.Fatal("u without hasOlder must not load from daemon")
	}
	if m.msgScroll == 0 {
		t.Fatal("u without hasOlder should scroll up through loaded history")
	}
	for i := 0; i < 20; i++ {
		_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	}
	if m.msg != "已到最早消息" {
		t.Fatalf("status at top = %q, want earliest message notice", m.msg)
	}
}

func TestMessageLinesCacheInvalidatesOnMessageChanges(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 12
	m.messages = []Message{{Sender: "A", Text: "first"}}
	_, _, _, _, rightW := m.layoutMetrics()
	width := m.messageContentWidth(rightW)
	if !strings.Contains(strings.Join(m.messageLines(width), "\n"), "first") {
		t.Fatal("initial message lines missing first text")
	}
	m.messages[0].Text = "second"
	if strings.Contains(strings.Join(m.messageLines(width), "\n"), "first") ||
		!strings.Contains(strings.Join(m.messageLines(width), "\n"), "second") {
		t.Fatal("message lines cache did not invalidate after message edit")
	}
	m.messages = append(m.messages, Message{Sender: "B", Text: "third"})
	if !strings.Contains(strings.Join(m.messageLines(width), "\n"), "third") {
		t.Fatal("message lines cache did not invalidate after appending a message")
	}
}

func TestTUIHeaderMentionsDirectionalRefreshKeys(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 140, 10
	if view := m.View(); !strings.Contains(view, "u↑刷新 d↓刷新") {
		t.Fatalf("header missing directional refresh hint:\n%s", view)
	}
}
