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

const (
	tuiErrorTicks  = 4 // 3s ticks: keep an error visible for about 12 seconds
	composerHeight = 3
)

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
		m.input.Width = maxInt(m.width-30, 8)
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
	styleTitle      = lipgloss.NewStyle().Bold(true)
	styleActive     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205"))
	styleOpened     = lipgloss.NewStyle().Foreground(lipgloss.Color("39"))
	stylePaneTitle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	styleSender     = lipgloss.NewStyle().Bold(true)
	styleSelfSender = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("42"))
	styleDim        = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	styleErr        = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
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
	head := "飞书  " + session
	if len(m.chats) > 0 {
		head += fmt.Sprintf(" · %d 个会话", len(m.chats))
	}
	headStyled := styleTitle.Render("飞书") + "  " + styleDim.Render(session)
	if len(m.chats) > 0 {
		headStyled += styleDim.Render(fmt.Sprintf(" · %d 个会话", len(m.chats)))
	}
	hint := "j/k 选择 · Enter 打开 · i 输入 · r 刷新 · l 登录 · q 退出"
	if lipgloss.Width(headStyled)+2+lipgloss.Width(hint) <= m.width {
		pad := m.width - lipgloss.Width(headStyled) - lipgloss.Width(hint)
		b.WriteString(headStyled + strings.Repeat(" ", maxInt(pad, 2)) + styleDim.Render(hint) + "\n")
	} else {
		b.WriteString(clipDisplay(head, m.width) + "\n")
	}

	bodyH := maxInt(m.height-2-composerHeight, 1)
	leftW, rightW := paneWidths(m.width)
	bodyRows := make([]string, 0, bodyH)

	leftHeader := "会话"
	if len(m.chats) > 0 {
		leftHeader = fmt.Sprintf("会话 · %d", len(m.chats))
	}
	leftHeaderCell := padDisplay(stylePaneTitle.Render(clipDisplay(leftHeader, leftW)), leftW)
	rightHeader := "消息"
	switch {
	case m.active >= 0 && m.active < len(m.chats):
		rightHeader = "消息 · " + m.chats[m.active].Name
	case m.loading:
		rightHeader = "消息 · 加载中…"
	}
	rightHeaderCell := padDisplay(stylePaneTitle.Render(clipDisplay(rightHeader, rightW)), rightW)
	bodyRows = append(bodyRows, leftHeaderCell+styleDim.Render("│")+rightHeaderCell)

	contentH := bodyH - 1
	if contentH < 0 {
		contentH = 0
	}

	var msgLines []string
	switch {
	case len(m.messages) > 0:
		msgLines = m.messageLines(rightW)
	case m.loading:
		msgLines = []string{styleDim.Render(clipDisplay("  正在加载消息…", rightW))}
	default:
		msgLines = []string{styleDim.Render(clipDisplay("  选择左侧会话，按 Enter 查看消息", rightW))}
	}
	if len(msgLines) > contentH {
		msgLines = msgLines[len(msgLines)-contentH:]
	}

	listStart := 0
	if len(m.chats) > 0 && contentH > 0 && m.cursor >= contentH {
		listStart = m.cursor - contentH + 1
	}
	for r := 0; r < contentH; r++ {
		var leftCell string
		i := listStart + r
		switch {
		case len(m.chats) == 0:
			if r == 0 {
				text := "  暂无会话"
				if m.loading {
					text = "  正在加载会话…"
				}
				leftCell = padDisplay(styleDim.Render(clipDisplay(text, leftW)), leftW)
			} else {
				leftCell = strings.Repeat(" ", leftW)
			}
		case i >= len(m.chats):
			leftCell = strings.Repeat(" ", leftW)
		default:
			leftCell = m.chatCell(i, leftW)
		}

		rightCell := strings.Repeat(" ", rightW)
		if r < len(msgLines) && msgLines[r] != "" {
			rightCell = padDisplay(msgLines[r], rightW)
		}
		bodyRows = append(bodyRows, leftCell+styleDim.Render("│")+rightCell)
	}
	for _, row := range bodyRows {
		b.WriteString(row + "\n")
	}
	for _, row := range m.composerBox() {
		b.WriteString(row + "\n")
	}
	b.WriteString(m.statusLine())
	return padToHeight(b.String(), m.height)
}

func (m *TUI) chatCell(i, width int) string {
	c := m.chats[i]
	prefix := "  "
	switch {
	case i == m.cursor:
		prefix = "› "
	case i == m.active:
		prefix = "• "
	}
	line := c.Name
	if c.Unread > 0 {
		line += fmt.Sprintf(" [%d]", c.Unread)
	}
	if c.Preview != "" {
		if room := width - lipgloss.Width(prefix) - lipgloss.Width(line) - 2; room > 4 {
			line += "  " + clipDisplay(c.Preview, room)
		}
	}
	raw := clipDisplay(prefix+line, width)
	switch {
	case i == m.cursor:
		return padDisplay(styleActive.Render(raw), width)
	case i == m.active:
		return padDisplay(styleOpened.Render(raw), width)
	default:
		return padDisplay(raw, width)
	}
}

func (m *TUI) messageLines(width int) []string {
	inner := maxInt(width-2, 4)
	var lines []string
	for i, msg := range m.messages {
		who := msg.Sender
		if who == "" {
			who = "?"
		}
		headerStyle := styleSender
		if msg.Self {
			headerStyle = styleSelfSender
			if who == "?" {
				who = "我"
			}
		}
		head := who
		if msg.Time != "" {
			head += "  " + msg.Time
		}
		lines = append(lines, headerStyle.Render(clipDisplay(head, width)))
		for _, l := range wrapDisplay(strings.TrimSpace(msg.Text), inner) {
			lines = append(lines, "  "+l)
		}
		if i < len(m.messages)-1 {
			lines = append(lines, "")
		}
	}
	return lines
}

func (m *TUI) composerBox() []string {
	width := m.width
	if width < 4 {
		return []string{
			clipDisplay("输入消息", maxInt(width, 1)),
			clipDisplay("按 i 输入", maxInt(width, 1)),
			strings.Repeat(" ", maxInt(width, 1)),
		}
	}
	border := styleDim
	if m.composing {
		border = styleOpened
	}
	innerW := width - 2
	label := " 输入消息 "
	labelW := lipgloss.Width(label)
	var top string
	if width >= labelW+3 {
		top = border.Render("╭─") + stylePaneTitle.Render(label) +
			border.Render(strings.Repeat("─", width-labelW-3)+"╮")
	} else {
		top = border.Render("╭" + strings.Repeat("─", innerW) + "╮")
	}
	contentW := innerW - 2
	if contentW < 1 {
		contentW = innerW
	}
	content := m.composerText(contentW)
	var mid string
	if innerW >= 3 {
		mid = border.Render("│") + " " + padDisplay(content, contentW) + " " + border.Render("│")
	} else {
		mid = border.Render("│") + padDisplay(content, innerW) + border.Render("│")
	}
	bottom := border.Render("╰" + strings.Repeat("─", innerW) + "╯")
	return []string{top, mid, bottom}
}

func (m *TUI) composerText(width int) string {
	if width < 1 {
		width = 1
	}
	if m.composing {
		view := m.input.View()
		hint := "Enter 发送 · Esc 取消"
		hintW := lipgloss.Width(hint)
		if hintW+2 < width {
			if lipgloss.Width(view) > width-hintW-2 {
				view = clipDisplay("✎ "+m.input.Value(), maxInt(width-hintW-2, 1))
			}
			gap := width - lipgloss.Width(view) - hintW
			return view + strings.Repeat(" ", maxInt(gap, 1)) + styleDim.Render(hint)
		}
		if lipgloss.Width(view) > width {
			return clipDisplay("✎ "+m.input.Value(), width)
		}
		return padDisplay(view, width)
	}
	prompt := "✎ 按 i 输入飞书消息…"
	if len(m.chats) == 0 {
		prompt = "✎ 暂无会话，先打开左侧会话后按 i 输入"
	}
	hint := "i 输入"
	if lipgloss.Width(prompt)+lipgloss.Width(hint)+2 <= width {
		gap := width - lipgloss.Width(prompt) - lipgloss.Width(hint)
		return styleDim.Render(prompt) + strings.Repeat(" ", maxInt(gap, 1)) + styleDim.Render(hint)
	}
	return styleDim.Render(clipDisplay(prompt, width))
}

func (m *TUI) statusLine() string {
	text := "等待操作"
	if m.msg != "" {
		text = m.msg
	}
	if m.err != nil {
		return styleErr.Render(clipDisplay("错误: "+m.err.Error(), maxInt(m.width, 10)))
	}
	if m.status.Message != "" {
		text = m.status.Message + " · " + text
	}
	return clipDisplay(text, maxInt(m.width, 10))
}

// paneWidths splits the terminal into a conversation list on the left, a
// one-column divider, and the conversation messages on the right.
func paneWidths(total int) (int, int) {
	if total < 20 {
		left := maxInt(total/3, 1)
		return left, maxInt(total-left-1, 1)
	}
	left := total / 4
	if left < 20 {
		left = 20
	}
	if left > 36 {
		left = 36
	}
	if left > total-14 {
		left = maxInt(10, total/2-1)
	}
	return left, total - left - 1
}

// padDisplay right-pads a single-line cell to n display columns. The cell may
// contain ANSI styling; lipgloss.Width ignores escape sequences.
func padDisplay(s string, n int) string {
	if n <= 0 {
		return ""
	}
	w := lipgloss.Width(s)
	if w >= n {
		return s
	}
	return s + strings.Repeat(" ", n-w)
}

// wrapDisplay wraps a message body to n display columns, preserving explicit
// line breaks and double-width characters.
func wrapDisplay(s string, n int) []string {
	if n < 1 {
		n = 1
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		if para == "" {
			out = append(out, "")
			continue
		}
		var line strings.Builder
		w := 0
		for _, r := range para {
			rw := lipgloss.Width(string(r))
			if w+rw > n && line.Len() > 0 {
				out = append(out, line.String())
				line.Reset()
				w = 0
			}
			line.WriteRune(r)
			w += rw
		}
		if line.Len() > 0 {
			out = append(out, line.String())
		}
	}
	return out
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
