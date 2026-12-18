package xcli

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
	posts          []Post
	cursor, offset int
	status         Status
	loading        bool
	autoTried      bool
	err            error
	errTicks       int
	msg            string
	postInput      textinput.Model
	posting        bool
}

type tuiStatusMsg struct {
	st Status
	er error
}

type tuiPostsMsg struct {
	res HomeResult
	er  error
}

type tuiActionMsg struct {
	st Status
	er error
}

type tuiPostDoneMsg struct {
	posted Posted
	er     error
}

type tuiTickMsg time.Time

// RunTUI starts the full-screen client.
func RunTUI(ctx context.Context, state State) error {
	m := newTUI(ctx, state)
	_, err := tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}

func newTUI(ctx context.Context, state State) *TUI {
	pi := textinput.New()
	pi.Placeholder = "发布纯文本帖子…"
	pi.CharLimit = 4000
	pi.Prompt = "✎ "
	return &TUI{ctx: ctx, state: state, postInput: pi}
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

// prepare restores the persistent X profile when a fresh daemon starts after
// a TUI/daemon restart, so the saved login is recognized before loading home.
func (m *TUI) prepare() tea.Cmd {
	return func() tea.Msg {
		var st Status
		err := CallOnce(m.ctx, m.state, "prepare", nil, &st)
		return tuiStatusMsg{st: st, er: err}
	}
}

func (m *TUI) loadHome() tea.Cmd {
	return func() tea.Msg {
		var res HomeResult
		err := CallOnce(m.ctx, m.state, "home", map[string]any{"limit": 30, "tab": "for-you"}, &res)
		return tuiPostsMsg{res: res, er: err}
	}
}

func (m *TUI) login() tea.Cmd {
	return func() tea.Msg {
		var st Status
		err := CallOnce(m.ctx, m.state, "login", nil, &st)
		return tuiActionMsg{st: st, er: err}
	}
}

// postTweet publishes a plain-text post. The person pressed p and Enter here,
// so this terminal command requests and consumes the confirmation ticket in
// one action; MCP callers can only obtain the ticket step.
func (m *TUI) postTweet(text string) tea.Cmd {
	return func() tea.Msg {
		var conf Confirmation
		if err := CallOnce(m.ctx, m.state, "post", postParams{Text: text}, &conf); err != nil {
			return tuiPostDoneMsg{er: err}
		}
		var ok map[string]bool
		if err := CallOnce(m.ctx, m.state, "confirm",
			confirmParams{ID: conf.ID, Approve: true}, &ok); err != nil {
			return tuiPostDoneMsg{er: err}
		}
		var posted Posted
		if err := CallOnce(m.ctx, m.state, "post",
			postParams{Text: text, ConfirmID: conf.ID}, &posted); err != nil {
			return tuiPostDoneMsg{er: err}
		}
		return tuiPostDoneMsg{posted: posted}
	}
}

func (m *TUI) openSelected() tea.Cmd {
	if m.cursor < 0 || m.cursor >= len(m.posts) {
		return nil
	}
	url := m.posts[m.cursor].URL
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
	case tuiPostsMsg:
		m.loading = false
		if msg.er != nil {
			m.showErr(msg.er)
			return m, nil
		}
		m.clearErr()
		m.posts = msg.res.Posts
		m.msg = fmt.Sprintf("已加载 %d 条推荐", len(m.posts))
		m.clamp()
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
	case tuiPostDoneMsg:
		if msg.er != nil {
			m.showErr(msg.er)
		} else {
			m.clearErr()
			m.msg = "已发布: " + msg.posted.URL
		}
		return m, nil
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
	if m.posting {
		switch msg.String() {
		case "esc":
			m.posting = false
			m.postInput.Blur()
			return m, nil
		case "enter":
			text := strings.TrimSpace(m.postInput.Value())
			m.posting = false
			m.postInput.Blur()
			if text == "" {
				m.msg = "发布内容为空"
				return m, nil
			}
			return m, m.postTweet(text)
		}
		var cmd tea.Cmd
		m.postInput, cmd = m.postInput.Update(msg)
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
		return m, tea.Batch(m.loadHome(), m.refreshStatus())
	case "l":
		m.loading = true
		return m, m.login()
	case "p":
		m.posting = true
		m.postInput.Reset()
		return m, m.postInput.Focus()
	case "j", "down":
		m.cursor++
		m.clamp()
	case "k", "up":
		m.cursor--
		m.clamp()
	case "g":
		m.cursor, m.offset = 0, 0
	case "G":
		m.cursor = len(m.posts) - 1
		m.clamp()
	case "enter", "o":
		return m, m.openSelected()
	case "esc":
		return m, nil
	}
	return m, nil
}

func (m *TUI) postsPerPage() int {
	h := (m.height - 4) / 2
	if h < 1 {
		h = 1
	}
	return h
}

func (m *TUI) clamp() {
	n := len(m.posts)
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
	h := m.postsPerPage()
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
	} else if m.status.Browser {
		session = "未登录"
	}
	if m.loading {
		session += " · 加载中…"
	}
	fmt.Fprintf(&b, "%s  %s  %s\n", styleTitle.Render("X 推荐流"),
		styleDim.Render(session), styleDim.Render("enter 打开 · r 刷新 · l 登录 · p 发帖 · j/k 移动 · q 退出"))

	per := m.postsPerPage()
	m.clamp()
	if len(m.posts) == 0 {
		empty := "还没有帖子。若未登录请按 l，登录完成后按 r 刷新。"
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
			if i >= len(m.posts) {
				b.WriteString("\n\n")
				continue
			}
			p := m.posts[i]
			head := postHeadline(p)
			body := clipDisplay(strings.ReplaceAll(p.Text, "\n", " "), maxInt(m.width-4, 10))
			if i == m.cursor {
				b.WriteString(styleActive.Render("› "+head) + "\n")
				b.WriteString(styleActive.Render("  "+body) + "\n")
			} else {
				b.WriteString("  " + head + "\n")
				b.WriteString("  " + body + "\n")
			}
		}
	}
	if m.posting {
		b.WriteString(clipDisplay(m.postInput.View()+"  (Enter 发布 · Esc 取消)", maxInt(m.width, 10)))
		return padToHeight(b.String(), m.height)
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

func postHeadline(p Post) string {
	when := ""
	if !p.CreatedAt.IsZero() {
		when = " · " + p.CreatedAt.Local().Format("01-02 15:04")
	}
	who := p.Author
	if p.Handle != "" {
		who += " @" + p.Handle
	}
	prefix := ""
	if p.Repost && p.RepostedBy != "" {
		prefix = "↻ @" + p.RepostedBy + " 转推 "
	}
	stats := ""
	if p.Likes > 0 || p.Reposts > 0 || p.Replies > 0 {
		stats = fmt.Sprintf("  ♥%d ↻%d 💬%d", p.Likes, p.Reposts, p.Replies)
	}
	return prefix + who + when + stats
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
