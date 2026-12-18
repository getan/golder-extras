package feishucli

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestMessagesJSExtractsFeishuDocumentLinks(t *testing.T) {
	for _, want := range []string{
		"linksOf", "a[href]", "data-href", "data-url",
		"docx|docs|wiki|sheets|base|file|drive|minutes|slides|mindnotes",
		"body.includes(u)", "missing.join",
	} {
		if !strings.Contains(messagesJS, want) {
			t.Errorf("messagesJS missing %q", want)
		}
	}
	if !strings.Contains(messagesHistoryJS, "linksOf") {
		t.Error("messagesHistoryJS must extract links too")
	}
}

func TestParseMessagesKeepsAppendedDocumentURL(t *testing.T) {
	raw := `[{"sender":"张三","time":"10:00","text":"季度规划\nhttps://example.feishu.cn/docx/doccn123"}]`
	messages, err := ParseMessages(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 || messages[0].Text != "季度规划\nhttps://example.feishu.cn/docx/doccn123" {
		t.Fatalf("messages = %+v", messages)
	}
}

func TestTUIViewRendersDocumentURLAsOSC8Hyperlink(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 20
	m.chats = []Chat{{Index: 0, ID: "c1", Name: "产品群"}}
	m.messages = []Message{{Sender: "张三", Text: "季度规划\nhttps://example.feishu.cn/docx/doccn123"}}
	view := m.View()
	url := "https://example.feishu.cn/docx/doccn123"
	if !strings.Contains(view, "\x1b]8;;"+url+"\x07"+url+"\x1b]8;;\x07") {
		t.Fatalf("view missing OSC 8 hyperlink around %q:\n%s", url, view)
	}
}

func TestWrapHyperlinkLinesKeepsEachWrappedSegmentClickable(t *testing.T) {
	url := "https://example.feishu.cn/docx/doccn1234567890"
	lines := wrapHyperlinkLines(url, 20)
	if len(lines) < 2 {
		t.Fatalf("wrapped hyperlink lines = %d, want multiple segments", len(lines))
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, "\x1b]8;;"+url+"\x07") || !strings.HasSuffix(line, "\x1b]8;;\x07") {
			t.Fatalf("segment is not a complete OSC 8 hyperlink: %q", line)
		}
		if lipgloss.Width(line) > 20 {
			t.Fatalf("segment display width = %d, want <= 20", lipgloss.Width(line))
		}
	}
}
