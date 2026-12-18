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
	if view := m.View(); !strings.Contains(view, "u↑ d↓ End最新") {
		t.Fatalf("header missing directional refresh hint:\n%s", view)
	}
}

func TestTUIEndKeyJumpsToLatestPage(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 12
	m.messages = []Message{{Sender: "s", Text: "one"}, {Sender: "s", Text: "two"}}
	m.msgScroll = 5

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	if cmd != nil || m.msgScroll != 0 {
		t.Fatalf("End key: cmd=%v msgScroll=%d, want nil and 0", cmd != nil, m.msgScroll)
	}

	m.msgScroll = 3
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	if cmd != nil || m.msgScroll != 0 {
		t.Fatalf("e key: cmd=%v msgScroll=%d, want nil and 0", cmd != nil, m.msgScroll)
	}
}

func TestTUIChatsRefreshAutoLoadsNewMessagesAtBottom(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 14
	oldChat := Chat{Index: 0, ID: "c1", Name: "产品群", Preview: "旧消息", Time: "10:00"}
	m.chats = []Chat{oldChat}
	m.active = 0
	m.activeID, m.activeName = "c1", "产品群"
	m.messages = []Message{
		{Sender: "s", Text: "line-0"},
		{Sender: "s", Text: "line-1"},
		{Sender: "s", Text: "line-2"},
		{Sender: "s", Text: "line-3"},
	}
	m.hasOlder = true
	m.msgScroll = 5

	updatedChat := Chat{Index: 0, ID: "c1", Name: "产品群", Preview: "新消息", Time: "10:01", Unread: 1}
	_, cmd := m.Update(tuiChatsRefreshMsg{res: ChatListResult{Chats: []Chat{updatedChat}}})
	if cmd == nil || !m.autoRefreshing {
		t.Fatalf("chat refresh change: cmd=%v autoRefreshing=%v, want quiet latest request", cmd != nil, m.autoRefreshing)
	}

	fresh := append([]Message(nil), m.messages...)
	fresh = append(fresh, Message{Sender: "s", Text: "newest"})
	_, cmd = m.Update(tuiMessagesAutoMsg{
		res: MessagesResult{
			Chat:      "产品群",
			ChatID:    "c1",
			ChatIndex: 0,
			Messages:  fresh,
			HasOlder:  true,
		},
		requestChat: &updatedChat,
	})
	if cmd != nil {
		t.Fatal("quiet auto result should not chain commands")
	}
	if m.autoRefreshing {
		t.Fatal("autoRefreshing was not cleared")
	}
	if len(m.messages) != len(fresh) || m.messages[len(m.messages)-1].Text != "newest" {
		t.Fatalf("messages after auto refresh = %+v", m.messages)
	}
	if m.msgScroll != 0 {
		t.Fatalf("new messages should auto scroll to bottom, msgScroll=%d", m.msgScroll)
	}
	if !strings.Contains(m.View(), "newest") {
		t.Fatal("view should show the new message at the bottom")
	}
}

func TestTUIQuietMessageRefreshIgnoresUnchangedMessages(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 14
	chat := Chat{Index: 0, ID: "c1", Name: "产品群"}
	m.chats = []Chat{chat}
	m.active = 0
	m.activeID, m.activeName = "c1", "产品群"
	m.messages = []Message{{Sender: "s", Text: "line-0"}, {Sender: "s", Text: "line-1"}}
	m.msgScroll = 4
	m.autoRefreshing = true

	fresh := append([]Message(nil), m.messages...)
	_, cmd := m.Update(tuiMessagesAutoMsg{
		res:         MessagesResult{Chat: "产品群", ChatID: "c1", ChatIndex: 0, Messages: fresh},
		requestChat: &chat,
	})
	if cmd != nil || m.autoRefreshing {
		t.Fatalf("unchanged quiet result: cmd=%v autoRefreshing=%v", cmd != nil, m.autoRefreshing)
	}
	if m.msgScroll != 4 {
		t.Fatalf("unchanged quiet result changed scroll to %d", m.msgScroll)
	}
}

func TestTUIChatsRefreshUnchangedDoesNotAutoFetch(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 12
	chat := Chat{Index: 0, ID: "c1", Name: "产品群", Preview: "same", Time: "10:00"}
	m.chats = []Chat{chat}
	m.active = 0
	m.activeID, m.activeName = "c1", "产品群"

	_, cmd := m.Update(tuiChatsRefreshMsg{res: ChatListResult{Chats: []Chat{chat}}})
	if cmd != nil || m.autoRefreshing {
		t.Fatalf("unchanged chat refresh: cmd=%v autoRefreshing=%v, want no auto fetch", cmd != nil, m.autoRefreshing)
	}
}
