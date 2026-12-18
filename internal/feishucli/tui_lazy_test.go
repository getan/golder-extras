package feishucli

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestTUIInitialMessagesPrefetchOnePageForActiveChat(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 16
	chat := Chat{Index: 0, ID: "c1", Name: "产品群"}
	m.chats = []Chat{chat}
	m.cursor, m.active = 0, 0
	_, cmd := m.Update(tuiMessagesMsg{
		res: MessagesResult{
			Chat:      "产品群",
			ChatID:    "c1",
			ChatIndex: 0,
			Messages:  []Message{{Sender: "A", Text: "latest"}},
			HasOlder:  true,
		},
		requestChat: &chat,
	})
	if cmd == nil {
		t.Fatal("initial messages with HasOlder should prefetch one page")
	}
	if !m.olderLoading || !m.hasOlder {
		t.Fatalf("prefetch state = loading %v hasOlder %v, want true true", m.olderLoading, m.hasOlder)
	}
	older := []Message{{Sender: "B", Text: "older"}}
	_, cmd = m.Update(tuiMessagesMsg{
		res: MessagesResult{
			Chat:      "产品群",
			ChatID:    "c1",
			ChatIndex: 0,
			Messages:  older,
			HasOlder:  false,
		},
		older:       true,
		prefetch:    true,
		requestChat: &chat,
	})
	if cmd != nil {
		t.Fatal("one prefetched page must not automatically chain more pages")
	}
	if m.olderLoading {
		t.Fatal("olderLoading was not cleared after prefetch result")
	}
	if len(m.messages) != 2 || m.messages[0].Text != "older" || m.messages[1].Text != "latest" {
		t.Fatalf("prefetched messages = %+v", m.messages)
	}
	if m.messages[0].Index != 0 || m.messages[1].Index != 1 {
		t.Fatalf("message indexes = %d,%d, want 0,1", m.messages[0].Index, m.messages[1].Index)
	}
	if m.msgScroll != 0 {
		t.Fatalf("prefetch should keep latest view at bottom, msgScroll=%d", m.msgScroll)
	}
	if m.hasOlder {
		t.Fatal("hasOlder should update from the older-page response")
	}
}

func TestTUIWheelUpNearTopLoadsOlderAndPreservesPosition(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 12
	chat := Chat{Index: 0, ID: "c1", Name: "产品群"}
	m.chats = []Chat{chat}
	m.cursor, m.active = 0, 0
	m.activeID, m.activeName = "c1", "产品群"
	for i := 0; i < 8; i++ {
		m.messages = append(m.messages, Message{Sender: "s", Text: fmt.Sprintf("line-%d", i)})
	}
	m.hasOlder = true
	_, contentH, _, leftW, rightW := m.layoutMetrics()
	width := m.messageContentWidth(rightW)
	maxUp := maxInt(len(m.messageLines(width))-contentH, 0)
	if maxUp == 0 {
		t.Fatal("test messages must overflow")
	}
	m.msgScroll = maxUp
	_, cmd := m.Update(tea.MouseMsg{
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonWheelUp,
		X:      leftW + 2,
		Y:      2,
	})
	if cmd == nil || !m.olderLoading {
		t.Fatalf("wheel up at top: cmd=%v olderLoading=%v, want both true", cmd != nil, m.olderLoading)
	}
	beforeLines := len(m.messageLines(width))
	older := []Message{{Sender: "old", Text: "old-0"}, {Sender: "old", Text: "old-1"}}
	_, cmd = m.Update(tuiMessagesMsg{
		res: MessagesResult{
			Chat:      "产品群",
			ChatID:    "c1",
			ChatIndex: 0,
			Messages:  older,
			HasOlder:  true,
		},
		older:       true,
		prefetch:    false,
		requestChat: &chat,
	})
	if cmd != nil {
		t.Fatal("older on-demand result should not automatically chain another page")
	}
	if m.olderLoading {
		t.Fatal("olderLoading was not cleared after on-demand result")
	}
	if len(m.messages) != 10 || m.messages[0].Text != "old-0" || m.messages[9].Text != "line-7" {
		t.Fatalf("messages after prepend = %+v", m.messages)
	}
	afterLines := len(m.messageLines(width))
	wantScroll := maxUp + (afterLines - beforeLines)
	if m.msgScroll != wantScroll {
		t.Fatalf("msgScroll = %d, want %d (preserve viewport while prepending)", m.msgScroll, wantScroll)
	}
	if !strings.Contains(m.View(), "old-0") {
		t.Errorf("top view should show newly prepended oldest message:\n%s", m.View())
	}
}

func TestTUIStaleOlderResultForInactiveChatIgnored(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 16
	a := Chat{Index: 0, ID: "a", Name: "A"}
	b := Chat{Index: 1, ID: "b", Name: "B"}
	m.chats = []Chat{a, b}
	m.active, m.activeID, m.activeName = 1, "b", "B"
	m.messages = []Message{{Sender: "B", Text: "newest-b"}}
	m.hasOlder = true
	m.olderLoading = true
	_, _ = m.Update(tuiMessagesMsg{
		res: MessagesResult{
			Chat:      "A",
			ChatID:    "a",
			ChatIndex: 0,
			Messages:  []Message{{Sender: "A", Text: "old-a"}},
			HasOlder:  false,
		},
		older:       true,
		prefetch:    false,
		requestChat: &a,
	})
	if len(m.messages) != 1 || m.messages[0].Text != "newest-b" {
		t.Fatalf("stale older result mutated active messages: %+v", m.messages)
	}
	if !m.olderLoading || !m.hasOlder {
		t.Fatalf("stale older result mutated loading state: loading=%v hasOlder=%v", m.olderLoading, m.hasOlder)
	}
}
