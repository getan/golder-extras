package wbcli

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/getan/golder-extras/internal/wbapi"
)

// Views, in tab order. The user asked for 推荐 and 热搜 only.
const (
	viewHot = iota
	viewSearch
	viewCount
)

var viewNames = []string{"推荐", "热搜"}

// TUI is the full-screen client. Every action is one RPC to the daemon.
type TUI struct {
	ctx   context.Context
	state State

	width, height int
	view          int
	cursor        int
	offset        int
	status        Status

	hot    []wbapi.Status
	next   int64
	done   bool
	busy   bool
	seen   map[int64]bool
	words  []wbapi.HotWord
	open   *wbapi.Status
	openAt int
	msg    string
	err    error
}

type statusMsg struct {
	st Status
	er error
}

type hotMsg struct {
	page   wbapi.FeedPage
	append bool
	er     error
}

type searchMsg struct {
	words []wbapi.HotWord
	er    error
}

type tickMsg time.Time

func tick() tea.Cmd {
	return tea.Tick(5*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// RunTUI starts the full-screen client.
func RunTUI(ctx context.Context, state State) error {
	m := &TUI{ctx: ctx, state: state, seen: map[int64]bool{}}
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseAllMotion())
	_, err := p.Run()
	return err
}

func (m *TUI) Init() tea.Cmd {
	return tea.Batch(m.loadStatus(), m.loadHot(0, false), m.loadWords(), tick())
}

func (m *TUI) loadStatus() tea.Cmd {
	return func() tea.Msg {
		var st Status
		err := CallOnce(m.ctx, m.state, "status", nil, &st)
		return statusMsg{st: st, er: err}
	}
}

func (m *TUI) loadHot(maxID int64, appendMode bool) tea.Cmd {
	m.busy = true
	return func() tea.Msg {
		var page wbapi.FeedPage
		err := CallOnce(m.ctx, m.state, "hot", feedParams{Count: 20, MaxID: maxID}, &page)
		return hotMsg{page: page, append: appendMode, er: err}
	}
}

func (m *TUI) loadWords() tea.Cmd {
	return func() tea.Msg {
		var words []wbapi.HotWord
		err := CallOnce(m.ctx, m.state, "hot_search", nil, &words)
		return searchMsg{words: words, er: err}
	}
}

func (m *TUI) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case statusMsg:
		m.status, m.err = msg.st, msg.er
		return m, nil
	case hotMsg:
		m.busy = false
		if msg.er != nil {
			m.err = msg.er
			return m, nil
		}
		m.err = nil
		if !msg.append {
			m.hot = nil
			m.seen = map[int64]bool{}
		}
		added := 0
		for _, s := range msg.page.Statuses {
			if s.ID == 0 || m.seen[s.ID] {
				continue
			}
			m.seen[s.ID] = true
			m.hot = append(m.hot, s)
			added++
		}
		m.next = msg.page.NextMaxID
		m.done = msg.page.NextMaxID <= 0
		switch {
		case msg.append && added == 0:
			m.done, m.msg = true, "没有更多了"
		case msg.append:
			m.msg = fmt.Sprintf("又加载 %d 条（共 %d）", added, len(m.hot))
		default:
			m.msg = fmt.Sprintf("推荐已刷新，%d 条", len(m.hot))
		}
		return m, nil
	case searchMsg:
		m.words, m.err = msg.words, msg.er
		return m, nil
	case tickMsg:
		return m, tea.Batch(m.loadStatus(), tick())
	case tea.KeyMsg:
		return m.key(msg)
	case tea.MouseMsg:
		return m.mouse(msg)
	}
	return m, nil
}

func (m *TUI) key(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.open = nil
		return m, nil
	case "tab":
		m.view = (m.view + 1) % viewCount
		m.cursor, m.offset = 0, 0
	case "1":
		m.view, m.cursor, m.offset = viewHot, 0, 0
	case "2":
		m.view, m.cursor, m.offset = viewSearch, 0, 0
	case "j", "down":
		if m.open != nil {
			m.openAt++
			return m, nil
		}
		m.move(1)
		return m, m.maybeMore()
	case "k", "up":
		if m.open != nil {
			if m.openAt > 0 {
				m.openAt--
			}
			return m, nil
		}
		m.move(-1)
	case "g":
		m.cursor, m.offset = 0, 0
	case "G":
		m.cursor = m.len() - 1
		m.clamp()
	case "r":
		return m, tea.Batch(m.loadStatus(), m.loadHot(0, false), m.loadWords())
	case "enter":
		if m.view == viewHot && m.cursor < len(m.hot) {
			s := m.hot[m.cursor]
			m.open, m.openAt = &s, 0
		}
	}
	return m, nil
}

func (m *TUI) mouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		m.move(-3)
		return m, nil
	case tea.MouseButtonWheelDown:
		m.move(3)
		return m, m.maybeMore()
	}
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	if msg.Y == 1 && msg.X/12 < viewCount {
		m.view, m.cursor, m.offset = msg.X/12, 0, 0
		return m, nil
	}
	if msg.Y >= 3 && msg.Y < m.height-2 {
		if idx := m.offset + (msg.Y - 3); idx >= 0 && idx < m.len() {
			m.cursor = idx
			if m.view == viewHot && idx < len(m.hot) {
				s := m.hot[idx]
				m.open, m.openAt = &s, 0
			}
		}
	}
	return m, nil
}

func (m *TUI) maybeMore() tea.Cmd {
	if m.view != viewHot || m.busy || m.done || m.open != nil {
		return nil
	}
	if m.cursor < len(m.hot)-1 {
		return nil
	}
	return m.loadHot(m.next, true)
}

func (m *TUI) move(d int) {
	m.cursor += d
	m.clamp()
}

func (m *TUI) clamp() {
	n := m.len()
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
	h := m.listHeight()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+h {
		m.offset = m.cursor - h + 1
	}
}

func (m *TUI) len() int {
	if m.view == viewHot {
		return len(m.hot)
	}
	return len(m.words)
}

func (m *TUI) listHeight() int {
	h := m.height - 5
	if h < 3 {
		h = 3
	}
	return h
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
	who := "访客"
	if m.status.LoggedIn {
		who = "已登录 " + m.status.Name
	}
	fmt.Fprintf(&b, "%s %s  %s  %s\n", styleTitle.Render("微博"), styleDim.Render("v"+Version),
		styleDim.Render(who), styleDim.Render(fmt.Sprintf("推荐 %d · 热搜 %d", len(m.hot), len(m.words))))

	for i, name := range viewNames {
		label := fmt.Sprintf("%d %s", i+1, name)
		for lipgloss.Width(label) < 10 {
			label += " "
		}
		if i == m.view {
			b.WriteString("[" + label + "]")
		} else {
			b.WriteString(" " + label + " ")
		}
	}
	b.WriteString("\n")
	b.WriteString(styleDim.Render("j/k 移动 · enter 看全文 · r 刷新 · tab 切换") + "\n")

	if m.open != nil {
		b.WriteString(m.openView())
	} else {
		rows := m.rows()
		h := m.listHeight()
		m.clamp()
		for row := 0; row < h; row++ {
			i := m.offset + row
			if i >= len(rows) {
				b.WriteString("\n")
				continue
			}
			line := clipCells(rows[i], max(m.width-2, 10))
			if i == m.cursor {
				b.WriteString(styleActive.Render("› "+line) + "\n")
			} else {
				b.WriteString("  " + line + "\n")
			}
		}
	}

	status := "enter 看全文 · r 刷新 · q 退出"
	switch {
	case m.open != nil:
		status = "j/k 滚动全文 · esc 返回"
	case m.busy:
		status = "正在加载…"
	case m.done:
		status = "到底了 · r 刷新"
	case m.msg != "":
		status = m.msg
	}
	if m.err != nil {
		status = styleErr.Render("错误: " + m.err.Error())
	}
	b.WriteString(clipCells(status, max(m.width, 10)))
	return padToHeight(b.String(), m.height)
}

func (m *TUI) rows() []string {
	if m.view == viewSearch {
		out := make([]string, 0, len(m.words))
		for _, w := range m.words {
			out = append(out, fmt.Sprintf("%2d. %s  %s", w.Rank, w.Word, heat(w.Heat)))
		}
		return out
	}
	out := make([]string, 0, len(m.hot))
	for _, s := range m.hot {
		out = append(out, fmt.Sprintf("%s %s %s",
			padCells(s.UserName, 16), padCells(wbapi.FormatAgo(s.CreatedAt), 9), oneLine(s.Text)))
	}
	return out
}

func (m *TUI) openView() string {
	s := *m.open
	lines := wrapText(s.Text, max(m.width-2, 20))
	h := max(1, m.height-7)
	end := min(len(lines), m.openAt+h)
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s\n", styleTitle.Render(s.UserName), styleDim.Render(wbapi.FormatAgo(s.CreatedAt)))
	fmt.Fprintf(&b, "%s\n", styleDim.Render(fmt.Sprintf("赞 %d · 评论 %d · 转发 %d", s.Likes, s.Comments, s.Reposts)))
	for i := m.openAt; i < end; i++ {
		b.WriteString(lines[i] + "\n")
	}
	b.WriteString(styleDim.Render(fmt.Sprintf("第 %d–%d 行 / 共 %d 行", m.openAt+1, end, len(lines))))
	return b.String()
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

func padCells(s string, n int) string {
	w := lipgloss.Width(s)
	if w >= n {
		return clipCells(s, n)
	}
	return s + strings.Repeat(" ", n-w)
}

func clipCells(s string, n int) string {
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

func wrapText(s string, width int) []string {
	if width < 1 {
		width = 1
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		if para == "" {
			out = append(out, "")
			continue
		}
		var cur strings.Builder
		used := 0
		for _, r := range para {
			rw := lipgloss.Width(string(r))
			if used+rw > width && used > 0 {
				out = append(out, cur.String())
				cur.Reset()
				used = 0
			}
			cur.WriteRune(r)
			used += rw
		}
		if cur.Len() > 0 {
			out = append(out, cur.String())
		}
	}
	return out
}
