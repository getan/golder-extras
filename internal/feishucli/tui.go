package feishucli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const tuiErrorTicks = 4 // 3s ticks: keep an error visible for about 12 seconds

// TUI is the full-screen terminal client. Every action is one RPC to the daemon.
type TUI struct {
	ctx   context.Context
	state State

	width, height int
	chats         []Chat
	cursor        int
	active        int
	messages      []Message
	status        Status
	loading       bool
	autoTried     bool
	composing     bool
	input         textinput.Model
	err           error
	errTicks      int
	msg           string
}

type tuiStatusMsg struct {
	st Status
	er error
}

type tuiChatsMsg struct {
	res ChatListResult
	er  error
}

type tuiMessagesMsg struct {
	res MessagesResult
	er  error
}

type tuiSentMsg struct {
	er error
}

type tuiActionMsg struct {
	st Status
	er error
}

type tuiTickMsg time.Time

// RunTUI starts the full-screen client.
func RunTUI(ctx context.Context, state State) error {
	m := newTUI(ctx, state)
	_, err := tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}

func newTUI(ctx context.Context, state State) *TUI {
	ti := textinput.New()
	ti.Placeholder = "输入飞书消息…"
	ti.CharLimit = 2000
	ti.Prompt = "✎ "
	return &TUI{ctx: ctx, state: state, active: -1, input: ti}
}

func (m *TUI) Init() tea.Cmd {
	return tea.Batch(m.prepare(), tickTUI())
}

func tickTUI() tea.Cmd {
	return tea.Tick(3*time.Second, func(t time.Time) tea.Msg { return tuiTickMsg(t) })
}

func (m *TUI) refreshStatus() tea.Cmd {
	return func() tea.Msg {
		var st Status
		err := CallOnce(m.ctx, m.state, "status", nil, &st)
		return tuiStatusMsg{st: st, er: err}
	}
}

// prepare starts the browser and restores the messenger tab when `up` starts a
// fresh daemon (the previous daemon's Chrome was closed on exit).
func (m *TUI) prepare() tea.Cmd {
	return func() tea.Msg {
		var st Status
		err := CallOnce(m.ctx, m.state, "prepare", nil, &st)
		return tuiStatusMsg{st: st, er: err}
	}
}

func (m *TUI) loadChats() tea.Cmd {
	return func() tea.Msg {
		var res ChatListResult
		err := CallOnce(m.ctx, m.state, "chats", nil, &res)
		return tuiChatsMsg{res: res, er: err}
	}
}

func (m *TUI) loadMessages(chatIndex int) tea.Cmd {
	return func() tea.Msg {
		var res MessagesResult
		err := CallOnce(m.ctx, m.state, "messages", map[string]int{"chat_index": chatIndex}, &res)
		return tuiMessagesMsg{res: res, er: err}
	}
}

func (m *TUI) sendMessage(chatIndex int, text string) tea.Cmd {
	return func() tea.Msg {
		var conf Confirmation
		if err := CallOnce(m.ctx, m.state, "send",
			map[string]any{"chat_index": chatIndex, "text": text}, &conf); err != nil {
			return tuiSentMsg{er: err}
		}
		var ok map[string]bool
		if err := CallOnce(m.ctx, m.state, "confirm",
			map[string]any{"id": conf.ID, "approve": true}, &ok); err != nil {
			return tuiSentMsg{er: err}
		}
		var sent Sent
		if err := CallOnce(m.ctx, m.state, "send",
			map[string]any{"chat_index": chatIndex, "text": text, "confirm_id": conf.ID}, &sent); err != nil {
			return tuiSentMsg{er: err}
		}
		return tuiSentMsg{}
	}
}

func (m *TUI) login() tea.Cmd {
	return func() tea.Msg {
		var st Status
		err := CallOnce(m.ctx, m.state, "login", nil, &st)
		return tuiActionMsg{st: st, er: err}
	}
}

func (m *TUI) showErr(err error) {
	m.err, m.msg = err, ""
	m.errTicks = tuiErrorTicks
}

func (m *TUI) clearErr() {
	m.err = nil
	m.errTicks = 0
}

func (m *TUI) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case tuiStatusMsg:
		m.status = msg.st
		if msg.er != nil {
			m.showErr(msg.er)
			return m, nil
		}
		if msg.st.LoggedIn && !m.autoTried && !m.loading {
			m.autoTried, m.loading = true, true
			return m, m.loadChats()
		}
		return m, nil
	case tuiChatsMsg:
		m.loading = false
		if msg.er != nil {
			m.showErr(msg.er)
			return m, nil
		}
		m.clearErr()
		m.chats = msg.res.Chats
		m.msg = fmt.Sprintf("已加载 %d 个会话", len(m.chats))
		m.clamp()
		return m, nil
	case tuiMessagesMsg:
		m.loading = false
		if msg.er != nil {
			m.showErr(msg.er)
			return m, nil
		}
		m.clearErr()
		m.active = msg.res.ChatIndex
		m.messages = msg.res.Messages
		m.msg = fmt.Sprintf("%s · %d 条消息", msg.res.Chat, len(m.messages))
		return m, nil
	case tuiSentMsg:
		if msg.er != nil {
			m.showErr(msg.er)
			return m, nil
		}
		m.clearErr()
		m.msg = "已发送"
		return m, m.loadMessages(m.active)
	case tuiActionMsg:
		m.loading = false
		if msg.er != nil {
			m.showErr(msg.er)
			return m, nil
		}
		m.status = msg.st
		m.clearErr()
		m.msg = "浏览器操作已发送"
		return m, m.refreshStatus()
	case tuiTickMsg:
		if m.err != nil {
			if m.errTicks > 0 {
				m.errTicks--
			}
			if m.errTicks == 0 {
				m.err = nil
			}
		}
		return m, tea.Batch(m.refreshStatus(), tickTUI())
	case tea.KeyMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m *TUI) key(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.composing {
		switch msg.String() {
		case "esc":
			m.composing = false
			m.input.Blur()
			return m, nil
		case "enter":
			text := strings.TrimSpace(m.input.Value())
			m.composing = false
			m.input.Blur()
			if text == "" {
				return m, nil
			}
			target := m.active
			if target < 0 {
				target = m.cursor
			}
			if len(m.chats) == 0 {
				m.msg = "没有可发送的会话"
				return m, nil
			}
			return m, m.sendMessage(target, text)
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
	switch msg.String() {
	case "q", "ctrl+c":
		var st Status
		_ = CallOnce(m.ctx, m.state, "shutdown", nil, &st)
		return m, tea.Quit
	case "r":
		m.loading = true
		m.autoTried = true
		if m.active >= 0 {
			return m, tea.Batch(m.loadChats(), m.loadMessages(m.active))
		}
		return m, m.loadChats()
	case "l":
		m.loading = true
		return m, m.login()
	case "j", "down":
		m.cursor++
		m.clamp()
	case "k", "up":
		m.cursor--
		m.clamp()
	case "g":
		m.cursor = 0
	case "G":
		m.cursor = len(m.chats) - 1
		m.clamp()
	case "enter":
		if len(m.chats) == 0 {
			return m, nil
		}
		m.loading = true
		return m, m.loadMessages(m.cursor)
	case "i":
		if len(m.chats) == 0 {
			m.msg = "没有可发送的会话"
			return m, nil
		}
		m.composing = true
		m.input.Reset()
		return m, m.input.Focus()
	}
	return m, nil
}

func (m *TUI) clamp() {
	n := len(m.chats)
	if n == 0 {
		m.cursor = 0
		return
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	if m.cursor >= n {
		m.cursor = n - 1
	}
}

var (
	styleTitle  = lipgloss.NewStyle().Bold(true)
	styleActive = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205"))
	styleDim    = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	styleErr    = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
)

func (m *TUI) View() string {
	if m.width == 0 {
		return "loading…"
	}
	var b strings.Builder
	session := "未登录"
	if m.status.LoggedIn {
		session = "已登录"
	}
	if m.loading {
		session += " · 加载中…"
	}
	fmt.Fprintf(&b, "%s  %s  %s\n", styleTitle.Render("飞书"),
		styleDim.Render(session), styleDim.Render("j/k 会话 · enter 打开 · i 发消息 · r 刷新 · l 登录 · q 退出"))

	chatRows := 6
	if m.height > 0 && m.height-5 < chatRows {
		chatRows = m.height - 5
	}
	if chatRows < 1 {
		chatRows = 1
	}
	start := 0
	if m.cursor >= chatRows {
		start = m.cursor - chatRows + 1
	}
	for row := 0; row < chatRows; row++ {
		i := start + row
		if i >= len(m.chats) {
			b.WriteString(styleDim.Render("  （无会话）") + "\n")
			continue
		}
		c := m.chats[i]
		line := fmt.Sprintf("%s  %s", c.Name, c.Preview)
		if c.Unread > 0 {
			line = fmt.Sprintf("[%d] %s", c.Unread, line)
		}
		line = clipDisplay(line, maxInt(m.width-4, 10))
		if i == m.cursor {
			b.WriteString(styleActive.Render("› "+line) + "\n")
		} else {
			b.WriteString("  " + line + "\n")
		}
	}
	b.WriteString(styleDim.Render(strings.Repeat("─", maxInt(m.width, 10))) + "\n")

	used := 2 + chatRows
	composeRows := 0
	if m.composing {
		composeRows = 1
	}
	msgRows := m.height - used - composeRows - 1
	if msgRows < 1 {
		msgRows = 1
	}
	if len(m.messages) == 0 {
		b.WriteString(styleDim.Render("  （选择一个会话并按 enter 查看消息）") + "\n")
	} else {
		startMsg := 0
		if len(m.messages) > msgRows {
			startMsg = len(m.messages) - msgRows
		}
		for _, msg := range m.messages[startMsg:] {
			who := msg.Sender
			if who == "" {
				who = "?"
			}
			line := fmt.Sprintf("%s: %s", who, strings.ReplaceAll(msg.Text, "\n", " "))
			b.WriteString("  " + clipDisplay(line, maxInt(m.width-2, 10)) + "\n")
		}
	}
	if m.composing {
		b.WriteString(m.input.View() + "  (Enter 发送 · Esc 取消)\n")
	}
	status := "等待操作"
	if m.msg != "" {
		status = m.msg
	}
	if m.err != nil {
		status = styleErr.Render("错误: " + m.err.Error())
	} else if m.status.Message != "" {
		status = m.status.Message + " · " + status
	}
	b.WriteString(clipDisplay(status, maxInt(m.width, 10)))
	return padToHeight(b.String(), m.height)
}

func clipDisplay(s string, n int) string {
	if lipgloss.Width(s) <= n {
		return s
	}
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if w+rw > n-1 {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	return b.String() + "…"
}

func padToHeight(frame string, h int) string {
	if h <= 0 {
		return strings.TrimSuffix(frame, "\n")
	}
	frame = strings.TrimSuffix(frame, "\n")
	lines := strings.Count(frame, "\n") + 1
	if lines > h {
		return strings.Join(strings.Split(frame, "\n")[:h], "\n")
	}
	return frame + strings.Repeat("\n", h-lines)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
