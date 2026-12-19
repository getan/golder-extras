package xhscli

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

	width, height  int
	notes          []Note
	cursor, offset int
	status         Status
	loading        bool
	autoTried      bool
	searching      bool
	query          textinput.Model
	err            error
	errTicks       int
	msg            string
}

type tuiStatusMsg struct {
	st Status
	er error
}

type tuiNotesMsg struct {
	res FeedResult
	er  error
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
	qi := textinput.New()
	qi.Placeholder = "搜索小红书笔记…"
	qi.CharLimit = 120
	qi.Prompt = "⌕ "
	return &TUI{ctx: ctx, state: state, query: qi}
}

func (m *TUI) Init() tea.Cmd {
	return tea.Batch(m.refreshStatus(), tickTUI())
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

func (m *TUI) loadHome() tea.Cmd {
	return func() tea.Msg {
		var res FeedResult
		err := CallOnce(m.ctx, m.state, "home", map[string]any{"limit": 30}, &res)
		return tuiNotesMsg{res: res, er: err}
	}
}

func (m *TUI) searchNotes(keyword string) tea.Cmd {
	return func() tea.Msg {
		var res FeedResult
		err := CallOnce(m.ctx, m.state, "search",
			map[string]any{"keyword": keyword, "limit": 30}, &res)
		return tuiNotesMsg{res: res, er: err}
	}
}

func (m *TUI) login() tea.Cmd {
	return func() tea.Msg {
		var st Status
		err := CallOnce(m.ctx, m.state, "login", nil, &st)
		return tuiActionMsg{st: st, er: err}
	}
}

func (m *TUI) openSelected() tea.Cmd {
	if m.cursor < 0 || m.cursor >= len(m.notes) {
		return nil
	}
	url := m.notes[m.cursor].URL
	if url == "" {
		return nil
	}
	return func() tea.Msg {
		var st Status
		err := CallOnce(m.ctx, m.state, "open", map[string]string{"url": url}, &st)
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
			return m, m.loadHome()
		}
		return m, nil
	case tuiNotesMsg:
		m.loading = false
		if msg.er != nil {
			m.showErr(msg.er)
			return m, nil
		}
		m.clearErr()
		m.notes = msg.res.Notes
		m.msg = fmt.Sprintf("已加载 %d 条笔记", len(m.notes))
		m.cursor, m.offset = 0, 0
		return m, nil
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
	if m.searching {
		switch msg.String() {
		case "esc":
			m.searching = false
			m.query.Blur()
			return m, nil
		case "enter":
			keyword := strings.TrimSpace(m.query.Value())
			m.searching = false
			m.query.Blur()
			if keyword == "" {
				return m, nil
			}
			m.loading = true
			m.autoTried = true
			return m, m.searchNotes(keyword)
		}
		var cmd tea.Cmd
		m.query, cmd = m.query.Update(msg)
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
		return m, m.loadHome()
	case "/":
		m.searching = true
		m.query.Reset()
		return m, m.query.Focus()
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
		m.cursor, m.offset = 0, 0
	case "G":
		m.cursor = len(m.notes) - 1
		m.clamp()
	case "enter", "o":
		return m, m.openSelected()
	}
	return m, nil
}

func (m *TUI) notesPerPage() int {
	h := (m.height - 4) / 2
	if h < 1 {
		h = 1
	}
	return h
}

func (m *TUI) clamp() {
	n := len(m.notes)
	if n == 0 {
		m.cursor, m.offset = 0, 0
		return
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	if m.cursor >= n {
		m.cursor = n - 1
	}
	h := m.notesPerPage()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+h {
		m.offset = m.cursor - h + 1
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
	fmt.Fprintf(&b, "%s %s  %s  %s\n", styleTitle.Render("小红书"),
		styleDim.Render("v"+Version), styleDim.Render(session), styleDim.Render("enter 打开 · r 刷新 · / 搜索 · l 登录 · j/k 移动 · q 退出"))
	if m.searching {
		b.WriteString(m.query.View() + "  (Enter 搜索 · Esc 取消)\n")
	} else {
		b.WriteString(styleDim.Render("⌕ / 搜索笔记") + "\n")
	}

	per := m.notesPerPage()
	m.clamp()
	if len(m.notes) == 0 {
		empty := "还没有笔记。若未登录请按 l，登录完成后按 r 刷新；按 / 搜索。"
		for i := 0; i < per*2; i++ {
			if i == 0 {
				b.WriteString(styleDim.Render(clipDisplay(empty, maxInt(m.width, 10))) + "\n")
			} else {
				b.WriteString("\n")
			}
		}
	} else {
		for row := 0; row < per; row++ {
			i := m.offset + row
			if i >= len(m.notes) {
				b.WriteString("\n\n")
				continue
			}
			n := m.notes[i]
			head := noteHeadline(n)
			body := clipDisplay(strings.ReplaceAll(n.Desc, "\n", " "), maxInt(m.width-4, 10))
			if i == m.cursor {
				b.WriteString(styleActive.Render("› "+head) + "\n")
				b.WriteString(styleActive.Render("  "+body) + "\n")
			} else {
				b.WriteString("  " + head + "\n")
				b.WriteString("  " + body + "\n")
			}
		}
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

func noteHeadline(n Note) string {
	who := n.Author
	if who == "" {
		who = "未知作者"
	}
	kind := ""
	if n.Type == "video" {
		kind = " ▶"
	}
	return fmt.Sprintf("%s%s  ♥%d ★%d 💬%d", who, kind, n.Likes, n.Collects, n.Comments)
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
