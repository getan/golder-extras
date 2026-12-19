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
	detail         bool
	detailScroll   int
	status         Status
	loading        bool
	autoTried      bool
	err            error
	errTicks       int
	msg            string
	postInput      textinput.Model
	posting        bool
	replyURL       string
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
	reply  bool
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

// replyTweet publishes a reply to the selected post. The local Enter keypress
// requests and consumes the confirmation ticket in one terminal action.
func (m *TUI) replyTweet(url, text string) tea.Cmd {
	return func() tea.Msg {
		var conf Confirmation
		if err := CallOnce(m.ctx, m.state, "reply", replyParams{URL: url, Text: text}, &conf); err != nil {
			return tuiPostDoneMsg{er: err, reply: true}
		}
		var ok map[string]bool
		if err := CallOnce(m.ctx, m.state, "confirm",
			confirmParams{ID: conf.ID, Approve: true}, &ok); err != nil {
			return tuiPostDoneMsg{er: err, reply: true}
		}
		var posted Posted
		if err := CallOnce(m.ctx, m.state, "reply",
			replyParams{URL: url, Text: text, ConfirmID: conf.ID}, &posted); err != nil {
			return tuiPostDoneMsg{er: err, reply: true}
		}
		return tuiPostDoneMsg{posted: posted, reply: true}
	}
}

func (m *TUI) startPost() tea.Cmd {
	m.posting = true
	m.replyURL = ""
	m.postInput.Placeholder = "发布纯文本帖子…"
	m.postInput.Prompt = "✎ "
	m.postInput.Reset()
	return m.postInput.Focus()
}

func (m *TUI) startReply() tea.Cmd {
	if m.cursor < 0 || m.cursor >= len(m.posts) {
		return nil
	}
	p := m.posts[m.cursor]
	if strings.TrimSpace(p.URL) == "" {
		m.msg = "当前帖子没有可回复的链接"
		return nil
	}
	m.posting = true
	m.replyURL = p.URL
	who := strings.TrimSpace(p.Handle)
	if who == "" {
		who = strings.TrimSpace(p.Author)
	}
	if who != "" {
		m.postInput.Placeholder = "回复 @" + who + "…"
	} else {
		m.postInput.Placeholder = "写评论…"
	}
	m.postInput.Prompt = "↩ "
	m.postInput.Reset()
	return m.postInput.Focus()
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
			if msg.reply {
				m.msg = "已评论: " + msg.posted.URL
			} else {
				m.msg = "已发布: " + msg.posted.URL
			}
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
			m.replyURL = ""
			m.postInput.Blur()
			return m, nil
		case "enter":
			text := strings.TrimSpace(m.postInput.Value())
			replyURL := m.replyURL
			m.posting = false
			m.replyURL = ""
			m.postInput.Blur()
			if text == "" {
				if replyURL != "" {
					m.msg = "评论内容为空"
				} else {
					m.msg = "发布内容为空"
				}
				return m, nil
			}
			if replyURL != "" {
				return m, m.replyTweet(replyURL, text)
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
		return m, m.startPost()
	case "c":
		return m, m.startReply()
	case "j", "down":
		if m.detail {
			m.scrollDetail(1)
			return m, nil
		}
		m.cursor++
		m.clamp()
	case "k", "up":
		if m.detail {
			m.scrollDetail(-1)
			return m, nil
		}
		m.cursor--
		m.clamp()
	case "g":
		if m.detail {
			m.detailScroll = 0
			return m, nil
		}
		m.cursor, m.offset = 0, 0
	case "G":
		if m.detail {
			m.detailScroll = m.detailMaxScroll()
			return m, nil
		}
		m.cursor = len(m.posts) - 1
		m.clamp()
	case "enter":
		if m.detail {
			return m, nil
		}
		if m.cursor >= 0 && m.cursor < len(m.posts) {
			m.detail = true
			m.detailScroll = 0
		}
		return m, nil
	case "o":
		return m, m.openSelected()
	case "esc":
		if m.detail {
			m.detail = false
			m.detailScroll = 0
		}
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
	styleTitle         = lipgloss.NewStyle().Bold(true)
	styleActive        = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205"))
	styleAuthor        = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	styleContent       = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	styleContentSelect = lipgloss.NewStyle().Foreground(lipgloss.Color("255"))
	styleURL           = lipgloss.NewStyle().Underline(true).Foreground(lipgloss.Color("39"))
	styleDim           = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	styleErr           = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	stylePlain         = lipgloss.NewStyle()
)

func (m *TUI) View() string {
	if m.width == 0 {
		return "loading…"
	}
	if m.detail {
		return m.detailView()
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
	fmt.Fprintf(&b, "%s %s  %s  %s\n", styleTitle.Render("X 推荐流"),
		styleDim.Render("v"+Version), styleDim.Render(session), styleDim.Render("enter 详情 · c 评论 · o 打开 · r 刷新 · l 登录 · p 发帖 · j/k 移动 · q 退出"))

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
			selected := i == m.cursor
			b.WriteString(postAuthorLine(p, selected, m.width) + "\n")
			b.WriteString(postContentLine(p, selected, m.width) + "\n")
		}
	}
	if m.posting {
		hint := "(Enter 发布 · Esc 取消)"
		if m.replyURL != "" {
			hint = "(Enter 评论 · Esc 取消)"
		}
		b.WriteString(clipDisplay(m.postInput.View()+"  "+hint, maxInt(m.width, 10)))
		return padToHeight(b.String(), m.height)
	}
	b.WriteString(clipDisplay(m.statusText(), maxInt(m.width, 10)))
	return padToHeight(b.String(), m.height)
}

func (m *TUI) statusText() string {
	status := "等待操作"
	if m.msg != "" {
		status = m.msg
	}
	if m.err != nil {
		return styleErr.Render("错误: " + m.err.Error())
	}
	if m.status.Message != "" {
		status = m.status.Message + " · " + status
	}
	return status
}

type tuiSegment struct {
	text  string
	style lipgloss.Style
}

func renderTuiSegments(width int, segs ...tuiSegment) string {
	width = maxInt(width, 1)
	remain := width
	var b strings.Builder
	for _, seg := range segs {
		if seg.text == "" || remain <= 0 {
			continue
		}
		text := seg.text
		if lipgloss.Width(text) > remain {
			text = clipDisplay(text, remain)
		}
		b.WriteString(seg.style.Render(text))
		remain -= lipgloss.Width(text)
		if remain <= 0 {
			break
		}
	}
	return b.String()
}

func postAuthorLine(p Post, selected bool, width int) string {
	who := p.Author
	if who == "" {
		who = "?"
	}
	marker := tuiSegment{"  ", stylePlain}
	authorStyle := styleAuthor
	if selected {
		marker = tuiSegment{"› ", styleActive}
		authorStyle = styleActive
	}
	segs := []tuiSegment{marker}
	if p.Repost && p.RepostedBy != "" {
		segs = append(segs, tuiSegment{"↻ @" + p.RepostedBy + " 转推  ", styleDim})
	}
	segs = append(segs, tuiSegment{who, authorStyle})
	if p.Handle != "" {
		segs = append(segs, tuiSegment{" @" + p.Handle, styleDim})
	}
	if !p.CreatedAt.IsZero() {
		segs = append(segs, tuiSegment{" · " + p.CreatedAt.Local().Format("01-02 15:04"), styleDim})
	}
	if p.Likes > 0 || p.Reposts > 0 || p.Replies > 0 {
		segs = append(segs, tuiSegment{fmt.Sprintf("  ♥%d ↻%d 💬%d", p.Likes, p.Reposts, p.Replies), styleDim})
	}
	return renderTuiSegments(width, segs...)
}

func postContentLine(p Post, selected bool, width int) string {
	width = maxInt(width, 10)
	body := strings.TrimSpace(strings.ReplaceAll(p.Text, "\n", " "))
	if body == "" && len(p.Media) > 0 {
		body = "[图片/视频]"
	}
	body = clipDisplay(body, maxInt(width-4, 4))
	contentStyle := styleContent
	if selected {
		contentStyle = styleContentSelect
	}
	return styleDim.Render("  │ ") + contentStyle.Render(body)
}

func (m *TUI) detailView() string {
	width := maxInt(m.width, 10)
	lines := m.detailLines(width)
	bodyH := maxInt(m.height-2, 1)
	maxScroll := maxInt(len(lines)-bodyH, 0)
	if m.detailScroll < 0 {
		m.detailScroll = 0
	}
	if m.detailScroll > maxScroll {
		m.detailScroll = maxScroll
	}
	var b strings.Builder
	title := "X 帖子详情"
	if maxScroll > 0 {
		title += fmt.Sprintf(" · %d%%", (m.detailScroll*100)/maxScroll)
	}
	fmt.Fprintf(&b, "%s  %s\n", styleTitle.Render(title), styleDim.Render("Esc 返回 · o 浏览器打开 · c 评论 · j/k 滚动"))
	for i := 0; i < bodyH; i++ {
		idx := m.detailScroll + i
		if idx < len(lines) {
			b.WriteString(lines[idx])
		}
		b.WriteString("\n")
	}
	if m.posting {
		hint := "(Enter 评论 · Esc 取消)"
		b.WriteString(clipDisplay(m.postInput.View()+"  "+hint, width))
		return padToHeight(b.String(), m.height)
	}
	status := m.statusText()
	if maxScroll > 0 {
		status = fmt.Sprintf("滚动 %d/%d · %s", m.detailScroll, maxScroll, status)
	}
	b.WriteString(clipDisplay(status, width))
	return padToHeight(b.String(), m.height)
}

func (m *TUI) detailLines(width int) []string {
	if m.cursor < 0 || m.cursor >= len(m.posts) {
		return []string{styleDim.Render("没有可查看的帖子")}
	}
	p := m.posts[m.cursor]
	width = maxInt(width, 12)
	contentW := maxInt(width-4, 8)
	var lines []string
	if p.Repost && p.RepostedBy != "" {
		lines = append(lines, styleDim.Render(clipDisplay("↻ @"+p.RepostedBy+" 转推", width)))
	}
	who := p.Author
	if who == "" {
		who = "?"
	}
	segs := []tuiSegment{{who, styleAuthor}}
	if p.Handle != "" {
		segs = append(segs, tuiSegment{" @" + p.Handle, styleDim})
	}
	if !p.CreatedAt.IsZero() {
		segs = append(segs, tuiSegment{" · " + p.CreatedAt.Local().Format("2006-01-02 15:04"), styleDim})
	}
	lines = append(lines, renderTuiSegments(width, segs...))
	stats := fmt.Sprintf("♥ %d   ↻ %d   💬 %d   ❝ %d   👁 %d", p.Likes, p.Reposts, p.Replies, p.Quotes, p.Views)
	lines = append(lines, styleDim.Render(clipDisplay(stats, width)))
	lines = append(lines, "")
	text := strings.TrimSpace(p.Text)
	if text == "" {
		text = "（无文本）"
	}
	for _, l := range wrapTUI(text, contentW) {
		if l == "" {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, "  "+styleContent.Render(l))
	}
	if len(p.Media) > 0 {
		lines = append(lines, "")
		for _, media := range p.Media {
			label := "[图片]"
			if strings.EqualFold(media.Type, "video") || strings.EqualFold(media.Type, "animated_gif") {
				label = "[视频]"
			}
			lines = append(lines, styleDim.Render(label+" ")+styleURL.Render(clipDisplay(media.URL, maxInt(width-8, 4))))
		}
	}
	if p.URL != "" {
		lines = append(lines, "")
		lines = append(lines, styleDim.Render("原帖: ")+styleURL.Render(clipDisplay(p.URL, maxInt(width-8, 4))))
	}
	return lines
}

func (m *TUI) detailMaxScroll() int {
	lines := m.detailLines(maxInt(m.width, 10))
	bodyH := maxInt(m.height-2, 1)
	return maxInt(len(lines)-bodyH, 0)
}

func (m *TUI) scrollDetail(delta int) {
	m.detailScroll += delta
	if m.detailScroll < 0 {
		m.detailScroll = 0
	}
	if maxScroll := m.detailMaxScroll(); m.detailScroll > maxScroll {
		m.detailScroll = maxScroll
	}
}

func wrapTUI(s string, n int) []string {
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
	if len(out) == 0 {
		return []string{""}
	}
	return out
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
