package feishucli

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestTUIViewTwoPaneLayout(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 20
	m.status = Status{LoggedIn: true, Message: "logged in"}
	m.chats = []Chat{
		{Index: 0, Name: "【分流】AI接口告警", Unread: 60},
		{Index: 1, Name: "RAG产研群", Preview: "最新消息"},
	}
	m.cursor = 1
	m.active = 1
	m.messages = []Message{
		{Sender: "姚磊", Time: "10:11", Text: "第一条消息"},
		{Sender: "刘振宇", Time: "10:13", Text: strings.Repeat("很长的消息内容", 12)},
	}
	view := m.View()
	for _, want := range []string{
		"会话 · 2", "【分流】AI接口告警 [60]", "RAG产研群",
		"消息 · RAG产研群", "姚磊", "第一条消息", "│",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("two-pane view missing %q:\n%s", want, view)
		}
	}
	lines := strings.Split(view, "\n")
	if len(lines) != m.height {
		t.Fatalf("view has %d lines, want %d", len(lines), m.height)
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w > m.width {
			t.Errorf("line %d width = %d, want <= %d: %q", i, w, m.width, line)
		}
	}
	foundSplit := false
	for _, line := range lines {
		if strings.Contains(line, "【分流】AI接口告警") && strings.Contains(line, "│") {
			foundSplit = true
			break
		}
	}
	if !foundSplit {
		t.Error("expected the conversation list and message pane divider on the same row")
	}
}

func TestTUIViewComposerAndNarrow(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 90, 15
	m.chats = []Chat{{Name: "假勤"}}
	m.cursor, m.active = 0, 0
	m.messages = []Message{{Sender: "假勤", Time: "09:00", Text: "打卡提醒"}}
	m.composing = true
	m.input.SetValue("测试消息")
	view := m.View()
	for _, want := range []string{"测试消息", "│", "假勤", "打卡提醒"} {
		if !strings.Contains(view, want) {
			t.Errorf("composer view missing %q:\n%s", want, view)
		}
	}
	if lines := strings.Split(view, "\n"); len(lines) != m.height {
		t.Fatalf("composer view has %d lines, want %d", len(lines), m.height)
	}

	m.width, m.height = 40, 10
	narrow := m.View()
	if lines := strings.Split(narrow, "\n"); len(lines) != m.height {
		t.Fatalf("narrow view has %d lines, want %d", len(lines), m.height)
	}
}

func TestTUIViewAlwaysShowsComposer(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 20
	m.status = Status{LoggedIn: true}
	m.chats = []Chat{{Name: "产品群"}}
	m.messages = []Message{
		{Sender: "张三", Time: "10:00", Text: "你好"},
		{Sender: "我", Time: "10:01", Text: "收到", Self: true},
	}
	checkFrame := func(name, frame string) {
		t.Helper()
		lines := strings.Split(frame, "\n")
		if len(lines) != m.height {
			t.Fatalf("%s view has %d lines, want %d", name, len(lines), m.height)
		}
		for i, line := range lines {
			if w := lipgloss.Width(line); w > m.width {
				t.Errorf("%s line %d width = %d, want <= %d: %q", name, i, w, m.width, line)
			}
		}
	}

	view := m.View()
	for _, want := range []string{
		"输入消息", "按 i 输入飞书消息", "╭", "╰", "张三", "我", "收到",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("idle view missing %q:\n%s", want, view)
		}
	}
	checkFrame("idle", view)

	m.composing = true
	m.input.SetValue("测试消息")
	view = m.View()
	for _, want := range []string{"测试消息", "输入消息", "Enter 发送", "Esc 取消"} {
		if !strings.Contains(view, want) {
			t.Errorf("composing view missing %q:\n%s", want, view)
		}
	}
	checkFrame("composing", view)

	m.chats = nil
	m.loading = true
	view = m.View()
	if !strings.Contains(view, "正在加载会话") {
		t.Errorf("loading view should label the loading conversation list:\n%s", view)
	}
	checkFrame("loading", view)
}

func TestTUIMouseClicks(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 20
	m.chats = []Chat{{Index: 0, Name: "a"}, {Index: 1, Name: "b"}, {Index: 2, Name: "c"}}
	m.cursor = 0
	_, _, composerTop, leftW, _ := m.layoutMetrics()

	// Row 0 of the content area is the search box; chat rows start at row 1 (Y=3).
	_, cmd := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 5, Y: 5})
	if cmd == nil || m.cursor != 2 || !m.loading || m.composing {
		t.Fatalf("chat click: cmd=%v cursor=%d loading=%v composing=%v",
			cmd != nil, m.cursor, m.loading, m.composing)
	}

	// A scrolled list maps the visible row back to the full chat index.
	m.width, m.height = 100, 12
	m.chats = nil
	for i := 0; i < 10; i++ {
		m.chats = append(m.chats, Chat{Index: i, Name: fmt.Sprintf("chat-%d", i)})
	}
	m.cursor = 8
	m.loading = false
	_, cmd = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 5, Y: 3})
	if cmd == nil || m.cursor != 4 || !m.loading {
		t.Fatalf("scrolled chat click: cmd=%v cursor=%d loading=%v", cmd != nil, m.cursor, m.loading)
	}

	// Clicking the composer focuses it and clears an active search.
	m.width, m.height = 100, 20
	m.chats = []Chat{{Index: 0, Name: "a"}}
	m.cursor, m.loading = 0, false
	m.searching = true
	m.search.SetValue("abc")
	_, _ = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: leftW + 2, Y: composerTop + 1})
	if !m.composing || !m.input.Focused() || m.searching || m.search.Value() != "" {
		t.Fatalf("composer click: composing=%v focused=%v searching=%v query=%q",
			m.composing, m.input.Focused(), m.searching, m.search.Value())
	}

	// Clicking outside the composer blurs the input.
	_, _ = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: leftW + 2, Y: 3})
	if m.composing || m.input.Focused() {
		t.Fatalf("outside click did not blur composer: composing=%v focused=%v",
			m.composing, m.input.Focused())
	}

	// Clicking the search row focuses search and blurs the composer.
	m.composing = true
	m.input.Focus()
	_, _ = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 2, Y: 2})
	if !m.searching || !m.search.Focused() || m.composing || m.input.Focused() {
		t.Fatalf("search row click: searching=%v focused=%v composing=%v inputFocused=%v",
			m.searching, m.search.Focused(), m.composing, m.input.Focused())
	}
}

func TestTUISearchFiltersAndOpensChat(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 20
	m.chats = []Chat{
		{Index: 0, Name: "产品群", Preview: "明天上线"},
		{Index: 1, Name: "RAG产研群", Preview: "最新消息"},
		{Index: 2, Name: "李四", Preview: "你好"},
	}
	if !strings.Contains(m.View(), "搜索会话…") {
		t.Fatal("idle view must show the conversation search box")
	}

	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if !m.searching || !m.search.Focused() {
		t.Fatalf("slash did not focus search: searching=%v focused=%v", m.searching, m.search.Focused())
	}
	for _, r := range "群" {
		_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	if got := m.visibleChats(); len(got) != 2 || got[0].Index != 0 || got[1].Index != 1 {
		t.Fatalf("filtered chats = %+v", got)
	}
	view := m.View()
	for _, want := range []string{"会话 · 2/3", "产品群", "RAG产研群"} {
		if !strings.Contains(view, want) {
			t.Errorf("filtered view missing %q", want)
		}
	}
	if strings.Contains(view, "李四") {
		t.Errorf("filtered view should hide non-matching chat:\n%s", view)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if m.cursor != 1 {
		t.Fatalf("search down cursor = %d, want 1", m.cursor)
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || !m.loading || m.cursor != 1 || m.searching || m.search.Value() != "" {
		t.Fatalf("search enter: cmd=%v loading=%v cursor=%d searching=%v query=%q",
			cmd != nil, m.loading, m.cursor, m.searching, m.search.Value())
	}

	// Preview matches and the empty-result state, then Esc clears the filter.
	m.loading = false
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	for _, r := range "上线" {
		_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	if got := m.visibleChats(); len(got) != 1 || got[0].Index != 0 {
		t.Fatalf("preview filter chats = %+v", got)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}})
	if got := m.visibleChats(); len(got) != 0 {
		t.Fatalf("unexpected matches: %+v", got)
	}
	if !strings.Contains(m.View(), "没有匹配的会话") {
		t.Fatal("empty search should show no-match hint")
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.searching || m.search.Value() != "" || len(m.visibleChats()) != 3 {
		t.Fatalf("esc did not clear search: searching=%v query=%q visible=%d",
			m.searching, m.search.Value(), len(m.visibleChats()))
	}
}

func TestTUIMouseWheelScroll(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 12
	for i := 0; i < 6; i++ {
		m.chats = append(m.chats, Chat{Index: i, Name: fmt.Sprintf("chat-%d", i)})
	}
	_, contentH, composerTop, leftW, rightW := m.layoutMetrics()

	// The search row does not scroll the chat list.
	_, _ = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown, X: 1, Y: 2})
	if m.cursor != 0 {
		t.Fatalf("wheel over search row changed cursor to %d", m.cursor)
	}
	for i := 0; i < 5; i++ {
		_, _ = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown, X: 1, Y: 3})
	}
	if m.cursor != 5 {
		t.Fatalf("wheel down cursor = %d, want 5", m.cursor)
	}
	_, _ = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp, X: 1, Y: 3})
	if m.cursor != 4 {
		t.Fatalf("wheel up cursor = %d, want 4", m.cursor)
	}

	for i := 0; i < 12; i++ {
		m.messages = append(m.messages, Message{Sender: "s", Text: fmt.Sprintf("line-%d", i)})
	}
	rightX := leftW + 2
	_, _ = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp, X: rightX, Y: 2})
	if m.msgScroll != 3 {
		t.Fatalf("wheel up msgScroll = %d, want 3", m.msgScroll)
	}
	_, _ = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown, X: rightX, Y: 2})
	if m.msgScroll != 0 {
		t.Fatalf("wheel down msgScroll = %d, want 0", m.msgScroll)
	}
	_, _ = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown, X: rightX, Y: 2})
	if m.msgScroll != 0 {
		t.Fatalf("wheel down below zero = %d", m.msgScroll)
	}
	for i := 0; i < 100; i++ {
		_, _ = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp, X: rightX, Y: 2})
	}
	maxUp := maxInt(len(m.messageLines(m.messageContentWidth(rightW)))-contentH, 0)
	if m.msgScroll != maxUp {
		t.Fatalf("msgScroll = %d, want clamped %d", m.msgScroll, maxUp)
	}
	_, _ = m.Update(tuiMessagesMsg{res: MessagesResult{ChatIndex: 0, Chat: "chat-0", Messages: m.messages}})
	if m.msgScroll != 0 {
		t.Fatalf("new messages did not reset msgScroll: %d", m.msgScroll)
	}
	_, _ = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp, X: 5, Y: composerTop + 1})
	if m.msgScroll != 0 || m.cursor != 4 {
		t.Fatalf("wheel over composer changed state: cursor=%d scroll=%d", m.cursor, m.msgScroll)
	}
}

func TestTUIViewScrollbarAndLatestDefault(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 12 // contentH = 6
	m.chats = []Chat{{Index: 0, Name: "产品群"}, {Index: 1, Name: "RAG产研群"}}
	msgs := make([]Message, 0, 12)
	for i := 0; i < 12; i++ {
		msgs = append(msgs, Message{Sender: fmt.Sprintf("s%d", i), Text: fmt.Sprintf("line-%02d", i)})
	}
	_, _ = m.Update(tuiMessagesMsg{res: MessagesResult{ChatIndex: 0, Chat: "产品群", Messages: msgs}})
	if m.msgScroll != 0 {
		t.Fatalf("new conversation msgScroll = %d, want 0", m.msgScroll)
	}
	view := m.View()
	for _, want := range []string{"█", "· 100%", "line-11"} {
		if !strings.Contains(view, want) {
			t.Errorf("latest view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "line-00") {
		t.Error("latest view should not show the oldest message")
	}

	_, _, _, leftW, _ := m.layoutMetrics()
	for i := 0; i < 100; i++ {
		_, _ = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp, X: leftW + 2, Y: 2})
	}
	if m.msgScroll == 0 {
		t.Fatal("wheel up did not scroll messages")
	}
	view = m.View()
	if !strings.Contains(view, "line-00") {
		t.Errorf("top view should show the oldest message:\n%s", view)
	}
	if strings.Contains(view, "· 100%") || !strings.Contains(view, "· 0%") {
		t.Errorf("top view percent indicator incorrect:\n%s", view)
	}

	// Opening another conversation immediately resets the viewport to the latest.
	m.msgScroll = 10
	_, cmd := m.openChat(m.chats[1])
	if cmd == nil || m.msgScroll != 0 {
		t.Fatalf("openChat: cmd=%v msgScroll=%d, want non-nil and 0", cmd != nil, m.msgScroll)
	}
	_, _ = m.Update(tuiMessagesMsg{res: MessagesResult{
		ChatIndex: 1,
		Chat:      "RAG产研群",
		Messages:  []Message{{Sender: "A", Text: "newest"}},
	}})
	if m.msgScroll != 0 {
		t.Fatalf("loaded conversation msgScroll = %d, want 0", m.msgScroll)
	}
	if !strings.Contains(m.View(), "newest") {
		t.Error("opened conversation should default to showing latest messages")
	}
}

func TestPaneWidths(t *testing.T) {
	for _, total := range []int{20, 40, 60, 80, 100, 160} {
		left, right := paneWidths(total)
		if left < 1 || right < 1 || left+1+right != total {
			t.Errorf("paneWidths(%d) = (%d, %d), want positive and adding to %d with divider", total, left, right, total-1)
		}
	}
}

func TestWrapDisplay(t *testing.T) {
	lines := wrapDisplay("第一行很长\n\nabc def", 8)
	if len(lines) < 3 {
		t.Fatalf("wrapDisplay returned %v", lines)
	}
	for _, line := range lines {
		if w := lipgloss.Width(line); w > 8 {
			t.Errorf("wrapped line %q width = %d, want <= 8", line, w)
		}
	}
}
