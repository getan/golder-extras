package feishucli

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
)

const composerSendHint = "Enter 发送 · Esc 取消"

type tuiCursorPosition struct {
	mu     sync.Mutex
	row    int
	col    int
	active bool
}

func (p *tuiCursorPosition) set(row, col int, active bool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.row, p.col, p.active = row, col, active
	p.mu.Unlock()
}

func (p *tuiCursorPosition) clear() {
	if p == nil {
		return
	}
	p.set(0, 0, false)
}

func (p *tuiCursorPosition) position() (row, col int, active bool) {
	if p == nil {
		return 0, 0, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.row, p.col, p.active
}

// tuiOutput wraps Bubble Tea's renderer output. Bubble Tea v1 finishes every
// frame by moving the real terminal cursor to the status line, which makes
// terminal IMEs (and their candidate windows) anchor far from an input field.
// After each frame we move the hidden hardware cursor back to the active
// composer or search cursor so IME composition happens in place.
type tuiOutput struct {
	*os.File
	out    io.Writer
	cursor *tuiCursorPosition
	mu     sync.Mutex
}

var _ interface {
	io.ReadWriteCloser
	Fd() uintptr
} = (*tuiOutput)(nil)

func newTUIOutput(out io.Writer, cursor *tuiCursorPosition) *tuiOutput {
	w := &tuiOutput{out: out, cursor: cursor}
	if f, ok := out.(*os.File); ok {
		w.File = f
	}
	return w
}

func (w *tuiOutput) target() io.Writer {
	if w.out != nil {
		return w.out
	}
	if w.File != nil {
		return w.File
	}
	return io.Discard
}

func (w *tuiOutput) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.target()
	n, err := out.Write(p)
	if err != nil {
		return n, err
	}
	if n < len(p) {
		return n, io.ErrShortWrite
	}
	if w.cursor != nil {
		if row, col, ok := w.cursor.position(); ok {
			_, _ = fmt.Fprintf(out, "\x1b[%d;%dH", row+1, col+1)
		}
	}
	return n, nil
}

// Notify sends a urxvt-compatible OSC 777 desktop notification. tuios-mini
// parses OSC 9/777/99 from pane output and turns them into notification events/
// dock toasts.
func (w *tuiOutput) Notify(title, body string) {
	if w == nil {
		return
	}
	title = sanitizeNotifyText(title, 64, false)
	body = sanitizeNotifyText(body, 240, true)
	if title == "" {
		title = "飞书"
	}
	if body == "" {
		body = "收到新消息"
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	_, _ = fmt.Fprintf(w.target(), "\x1b]777;notify;%s;%s\x07", title, body)
}

func sanitizeNotifyText(s string, maxRunes int, allowSemicolon bool) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\r' || r == '\t' || r == '\v' || r == '\f':
			b.WriteByte(' ')
		case r < 0x20 || r == 0x7f:
			continue
		case r == ';' && !allowSemicolon:
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if maxRunes > 0 {
		runes := []rune(out)
		if len(runes) > maxRunes {
			out = string(runes[:maxRunes]) + "…"
		}
	}
	return out
}

// textInputDisplay returns a normalized textinput view and its cursor column.
// Normalizing the internal horizontal window from value/position keeps the
// displayed cursor and the hardware cursor column deterministic as text
// scrolls.
func textInputDisplay(m textinput.Model) (string, int) {
	runes := []rune(m.Value())
	pos := m.Position()
	if pos < 0 {
		pos = 0
	}
	if pos > len(runes) {
		pos = len(runes)
	}
	view := m
	view.SetValue(m.Value())
	view.SetCursor(len(runes))
	view.SetCursor(pos)
	return view.View(), textInputCursorColumn(view, pos)
}

func textInputCursorColumn(m textinput.Model, pos int) int {
	runes := []rune(m.Value())
	if pos < 0 {
		pos = 0
	}
	if pos > len(runes) {
		pos = len(runes)
	}
	promptW := lipgloss.Width(m.Prompt)
	if len(runes) == 0 || m.Width <= 0 || lipgloss.Width(string(runes)) <= m.Width {
		return promptW + lipgloss.Width(string(runes[:pos]))
	}
	i := len(runes) - 1
	w := 0
	for i > 0 && w < m.Width {
		w += lipgloss.Width(string(runes[i]))
		if w <= m.Width {
			i--
		}
	}
	endOffset := i + 1
	start := endOffset
	if pos < endOffset {
		start = pos
	}
	return promptW + lipgloss.Width(string(runes[start:pos]))
}

func (m *TUI) composerCursorColumn(contentWidth int) int {
	if contentWidth < 1 {
		contentWidth = 1
	}
	_, col := textInputDisplay(m.input)
	maxText := contentWidth - 1
	if hintW := lipgloss.Width(composerSendHint); hintW+2 < contentWidth {
		maxText = contentWidth - hintW - 2
	}
	if maxText < 0 {
		maxText = 0
	}
	if col > maxText {
		col = maxText
	}
	if col < 0 {
		col = 0
	}
	return col
}

func (m *TUI) clearCursorPosition() {
	if m.cursorPos != nil {
		m.cursorPos.clear()
	}
}

func (m *TUI) updateCursorPosition() {
	if m.cursorPos == nil {
		return
	}
	bodyH, contentH, composerTop, leftW, rightW := m.layoutMetrics()
	if m.width <= 0 || m.height <= 0 || bodyH <= 0 {
		m.cursorPos.clear()
		return
	}
	if m.searching && contentH > 0 && leftW > 0 && 2 < m.height {
		_, col := textInputDisplay(m.search)
		if col > leftW-1 {
			col = leftW - 1
		}
		if col < 0 {
			col = 0
		}
		m.cursorPos.set(2, col, true)
		return
	}
	if m.composing && rightW >= 4 {
		row := composerTop + 1
		if row >= 0 && row < m.height {
			innerW := rightW - 2
			contentW := innerW - 2
			startCol := 2
			if contentW < 1 {
				contentW = innerW
				startCol = 1
			}
			col := leftW + 1 + startCol + m.composerCursorColumn(contentW)
			if col > m.width-2 {
				col = m.width - 2
			}
			if col < 0 {
				col = 0
			}
			m.cursorPos.set(row, col, true)
			return
		}
	}
	m.cursorPos.clear()
}
