package feishucli

import (
	"bytes"
	"context"
	"io"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestTUIOutputPositionsHardwareCursorAndSendsNotify(t *testing.T) {
	var buf bytes.Buffer
	cursor := &tuiCursorPosition{}
	out := newTUIOutput(&buf, cursor)
	cursor.set(17, 33, true)
	n, err := out.Write([]byte("frame"))
	if err != nil || n != len("frame") {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if got, want := buf.String(), "frame\x1b[18;34H"; got != want {
		t.Fatalf("cursor-positioned output = %q, want %q", got, want)
	}

	cursor.clear()
	buf.Reset()
	if _, err := out.Write([]byte("idle")); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != "idle" {
		t.Fatalf("idle output = %q, want no cursor position", got)
	}

	buf.Reset()
	out.Notify("飞书 · 产品群", "收到 2 条新消息\n世界; ok\x1b")
	want := "\x1b]777;notify;飞书 · 产品群;收到 2 条新消息 世界; ok\x07"
	if got := buf.String(); got != want {
		t.Fatalf("notify output = %q, want %q", got, want)
	}
	buf.Reset()
	out.Notify("a;b", "")
	if got, want := buf.String(), "\x1b]777;notify;a b;收到新消息\x07"; got != want {
		t.Fatalf("sanitized notify output = %q, want %q", got, want)
	}
}

func TestTUIOutputSatisfiesBubbleTeaTermFile(t *testing.T) {
	type termFile interface {
		io.ReadWriteCloser
		Fd() uintptr
	}
	out := newTUIOutput(os.Stdout, &tuiCursorPosition{})
	f, ok := any(out).(termFile)
	if !ok {
		t.Fatal("*tuiOutput must satisfy Bubble Tea's term.File interface so WindowSizeMsg/resize works")
	}
	if got, want := f.Fd(), os.Stdout.Fd(); got != want {
		t.Fatalf("Fd() = %d, want os.Stdout Fd %d", got, want)
	}
}

func TestTUICursorPositionTracksMessageAndSearchInput(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 20
	m.chats = []Chat{{Index: 0, ID: "c1", Name: "产品群"}}
	_, _, composerTop, leftW, _ := m.layoutMetrics()

	m.composing = true
	m.input.SetValue("你好")
	m.input.SetCursor(len([]rune("你好")))
	m.View()
	row, col, active := m.cursorPos.position()
	if !active || row != composerTop+1 || col != leftW+1+2+2+4 {
		t.Fatalf("composer end cursor = (%d,%d,%v), want (%d,%d,true)", row, col, active, composerTop+1, leftW+1+2+2+4)
	}

	m.input.SetValue("你好世界")
	m.input.SetCursor(1)
	m.View()
	row, col, active = m.cursorPos.position()
	if !active || row != composerTop+1 || col != leftW+1+2+2+2 {
		t.Fatalf("composer middle cursor = (%d,%d,%v), want (%d,%d,true)", row, col, active, composerTop+1, leftW+1+2+2+2)
	}

	m.composing = false
	m.searching = true
	m.search.SetValue("产品")
	m.search.SetCursor(2)
	m.View()
	row, col, active = m.cursorPos.position()
	if !active || row != 2 || col != 5+4 {
		t.Fatalf("search cursor = (%d,%d,%v), want (2,9,true)", row, col, active)
	}

	m.searching = false
	m.View()
	if _, _, active := m.cursorPos.position(); active {
		t.Fatal("idle view should clear hardware cursor position")
	}
}

func TestTUIComposerAlignedWithMessagePaneAndMouseHit(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 20
	m.chats = []Chat{{Index: 0, ID: "c1", Name: "产品群"}}
	_, _, composerTop, leftW, _ := m.layoutMetrics()
	rows := strings.Split(m.View(), "\n")
	if len(rows) != m.height {
		t.Fatalf("view rows = %d, want %d", len(rows), m.height)
	}
	top := rows[composerTop]
	corner := strings.Index(top, "╭")
	if corner < 0 {
		t.Fatalf("composer top row missing corner: %q", top)
	}
	if got := lipgloss.Width(top[:corner]); got != leftW+1 {
		t.Fatalf("composer starts at col %d, want right-pane col %d", got, leftW+1)
	}
	for i := 0; i < composerHeight; i++ {
		if got := lipgloss.Width(rows[composerTop+i]); got != m.width {
			t.Fatalf("composer row %d width = %d, want %d", i, got, m.width)
		}
	}

	_, _ = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 2, Y: composerTop + 1})
	if m.composing || m.input.Focused() {
		t.Fatal("click in left pane margin must not focus the right-pane composer")
	}
	_, _ = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: leftW + 2, Y: composerTop + 1})
	if !m.composing || !m.input.Focused() {
		t.Fatal("click in right-pane composer should focus the input")
	}
}
