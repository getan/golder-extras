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
	detail         bool
	detailScroll   int
	detailNote     Note
	detailURL      string
	detailLoading  bool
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

type tuiDetailMsg struct {
	note Note
	url  string
	er   error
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

func (m *TUI) loadDetail(url string) tea.Cmd {
	return func() tea.Msg {
		var note Note
		err := CallOnce(m.ctx, m.state, "note", map[string]string{"url": url}, &note)
		return tuiDetailMsg{note: note, url: url, er: err}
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
	case tuiDetailMsg:
		if !m.detail || msg.url != m.detailURL {
			return m, nil
		}
		m.detailLoading = false
		if msg.er != nil {
			m.showErr(msg.er)
			return m, nil
		}
		m.clearErr()
		if msg.note.URL == "" {
			msg.note.URL = m.detailURL
		}
		m.detailNote = msg.note
		if maxScroll := m.detailMaxScroll(); m.detailScroll > maxScroll {
			m.detailScroll = maxScroll
		}
		m.msg = "已加载笔记正文"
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
	if m.detail {
		switch msg.String() {
		case "q", "ctrl+c":
			var st Status
			_ = CallOnce(m.ctx, m.state, "shutdown", nil, &st)
			return m, tea.Quit
		case "esc":
			m.detail = false
			m.detailScroll = 0
			m.detailLoading = false
			m.detailNote = Note{}
			m.detailURL = ""
			m.clearErr()
		case "o":
			return m, m.openSelected()
		case "j", "down":
			m.scrollDetail(1)
		case "k", "up":
			m.scrollDetail(-1)
		case "g":
			m.detailScroll = 0
		case "G":
			m.detailScroll = m.detailMaxScroll()
		}
		return m, nil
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
	case "enter":
		if m.cursor >= 0 && m.cursor < len(m.notes) {
			n := m.notes[m.cursor]
			m.detail = true
			m.detailScroll = 0
			m.detailNote = n
			m.detailURL = n.URL
			m.detailLoading = n.URL != ""
			if n.URL != "" {
				return m, m.loadDetail(n.URL)
			}
		}
	case "o":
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
	styleTitle   = lipgloss.NewStyle().Bold(true)
	styleActive  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205"))
	styleContent = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	styleURL     = lipgloss.NewStyle().Underline(true).Foreground(lipgloss.Color("39"))
	styleDim     = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	styleErr     = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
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
	}
	if m.loading {
		session += " · 加载中…"
	}
	fmt.Fprintf(&b, "%s %s  %s  %s\n", styleTitle.Render("小红书"),
		styleDim.Render("v"+Version), styleDim.Render(session), styleDim.Render("enter 详情 · o 打开 · r 刷新 · / 搜索 · l 登录 · j/k 移动 · q 退出"))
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
			body := clipDisplay(noteListText(n), maxInt(m.width-4, 10))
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
	if m.detailLoading {
		status = "正文加载中… · " + status
	}
	if m.err != nil {
		status = styleErr.Render("错误: " + m.err.Error())
	} else if m.status.Message != "" {
		status = m.status.Message + " · " + status
	}
	b.WriteString(clipDisplay(status, maxInt(m.width, 10)))
	return padToHeight(b.String(), m.height)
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
	title := fmt.Sprintf("小红书 v%s · 笔记详情", Version)
	if maxScroll > 0 {
		title += fmt.Sprintf(" · %d%%", (m.detailScroll*100)/maxScroll)
	}
	fmt.Fprintf(&b, "%s  %s\n", styleTitle.Render(title), styleDim.Render("Esc 返回 · o 浏览器打开 · j/k 滚动"))
	for i := 0; i < bodyH; i++ {
		idx := m.detailScroll + i
		if idx < len(lines) {
			b.WriteString(lines[idx])
		}
		b.WriteString("\n")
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
	if maxScroll > 0 {
		status = fmt.Sprintf("滚动 %d/%d · %s", m.detailScroll, maxScroll, status)
	}
	b.WriteString(clipDisplay(status, width))
	return padToHeight(b.String(), m.height)
}

func (m *TUI) detailLines(width int) []string {
	if m.cursor < 0 || m.cursor >= len(m.notes) {
		return []string{styleDim.Render("没有可查看的笔记")}
	}
	n := m.detailNoteValue()
	width = maxInt(width, 12)
	contentW := maxInt(width-4, 8)
	var lines []string
	who := n.Author
	if who == "" {
		who = "未知作者"
	}
	head := who
	if n.Type == "video" {
		head += " · 视频"
	}
	if !n.PublishedAt.IsZero() {
		head += " · " + n.PublishedAt.Local().Format("2006-01-02 15:04")
	}
	lines = append(lines, styleTitle.Render(clipDisplay(head, width)))
	lines = append(lines, styleDim.Render(clipDisplay(fmt.Sprintf(
		"♥ %d   ★ %d   💬 %d   ↻ %d", n.Likes, n.Collects, n.Comments, n.Shares), width)))
	lines = append(lines, "")

	title := strings.TrimSpace(n.Title)
	desc := strings.TrimSpace(n.Desc)
	if title != "" {
		for _, l := range wrapDisplayText(title, contentW) {
			if l == "" {
				lines = append(lines, "")
			} else {
				lines = append(lines, "  "+styleTitle.Render(l))
			}
		}
	}
	if desc != "" {
		if title != "" {
			lines = append(lines, "")
		}
		for _, l := range wrapDisplayText(desc, contentW) {
			if l == "" {
				lines = append(lines, "")
			} else {
				lines = append(lines, "  "+styleContent.Render(l))
			}
		}
	}
	if m.detailLoading {
		lines = append(lines, "  "+styleDim.Render("正文加载中…"))
	} else if title == "" && desc == "" {
		lines = append(lines, "  "+styleDim.Render("（无文字）"))
	}
	if len(n.Tags) > 0 {
		lines = append(lines, "", styleDim.Render(clipDisplay("  #"+strings.Join(n.Tags, " #"), width)))
	}
	if n.Type == "video" {
		lines = append(lines, styleDim.Render("  媒体: 视频"))
	} else if len(n.Images) > 0 {
		lines = append(lines, styleDim.Render(fmt.Sprintf("  媒体: %d 张图片", len(n.Images))))
	}
	if n.URL != "" {
		lines = append(lines, "")
		lines = append(lines, styleDim.Render("链接: ")+styleURL.Render(clipDisplay(n.URL, maxInt(width-8, 4))))
	}
	return lines
}

func (m *TUI) detailNoteValue() Note {
	if m.detailNote.ID != "" || m.detailNote.Title != "" || m.detailNote.Desc != "" ||
		m.detailNote.URL != "" || m.detailNote.Author != "" {
		return m.detailNote
	}
	if m.cursor >= 0 && m.cursor < len(m.notes) {
		return m.notes[m.cursor]
	}
	return Note{}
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

func wrapDisplayText(s string, width int) []string {
	width = maxInt(width, 1)
	var out []string
	for _, para := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		para = strings.TrimRight(para, "\r")
		if para == "" {
			out = append(out, "")
			continue
		}
		var line strings.Builder
		w := 0
		for _, r := range para {
			rw := lipgloss.Width(string(r))
			if w > 0 && w+rw > width {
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

func noteListText(n Note) string {
	title := strings.TrimSpace(n.Title)
	desc := strings.TrimSpace(n.Desc)
	switch {
	case title != "" && desc != "":
		return strings.ReplaceAll(title+" · "+desc, "\n", " ")
	case title != "":
		return strings.ReplaceAll(title, "\n", " ")
	case desc != "":
		return strings.ReplaceAll(desc, "\n", " ")
	case n.Type == "video":
		return "[视频]"
	case len(n.Images) > 0 || n.Cover != "":
		return "[图片]"
	default:
		return ""
	}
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
