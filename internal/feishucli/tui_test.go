package feishucli

import (
	"context"
	"strings"
	"testing"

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
