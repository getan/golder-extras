package bcli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/getan/golder-extras/internal/bapi"
)

// Three tabs: 热门 is what a viewer opens first, 推荐 is the endless home feed,
// 搜索 is the one thing a list alone cannot do.
const (
	viewPopular = iota
	viewRecommend
	viewSearch
	viewCount
)

var viewNames = []string{"热门", "推荐", "搜索"}

// TUI is the full-screen client; every action is one RPC to the daemon.
type TUI struct {
	ctx   context.Context
	state State

	width, height int
	view          int
	cursor        int
	offset        int

	status    Status
	items     [][]bapi.Video
	loaded    [viewCount]bool
	query     textinput.Model
	typing    bool
	postInput textinput.Model
	posting   bool
	msg       string
	err       error
	// errTicks counts how many 2s status ticks the current error stays on
	// screen. A successful status poll must not clear an action error early.
	errTicks int

	// recPage is the last recommendation page loaded; morePending guards
	// against firing several page loads while one is still in flight.
	recPage     int
	morePending bool
}

type statusMsg struct {
	st Status
	er error
}

type listMsg struct {
	view int
	got  []bapi.Video
	er   error
	// append means this page extends the list instead of replacing it.
	append bool
	page   int
}

type actionMsg struct {
	st Status
	er error
}

type postDoneMsg struct {
	url string
	er  error
}

// playbackMsg carries the tea.Cmd that hands the terminal to mpv. It is a
// message rather than a direct return because resolution happens in a command
// (off the UI goroutine) and only the resulting message may start a process
// that takes over the tty.
type playbackMsg struct {
	res  Resolution
	exec tea.Cmd
}

// playStartedMsg means the daemon-owned player accepted a new track. The TUI
// is not suspended, so Enter on another row just replaces what is playing.
type playStartedMsg struct{ res Resolution }

type playFailedMsg struct{ er error }

// playDoneMsg returns from mpv: the video ended, or the person quit it.
type playDoneMsg struct {
	now NowPlaying
	er  error
}

type tickMsg time.Time

func tick() tea.Cmd {
	return tea.Tick(2*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// errorVisibleTicks keeps an error visible for about 10 seconds (5 * 2s ticks),
// which gives enough time to read it or take a screenshot.
const errorVisibleTicks = 5

// RunTUI starts the full-screen client.
func RunTUI(ctx context.Context, state State) error {
	m := newTUI(ctx, state)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseAllMotion())
	_, err := p.Run()
	return err
}

// newTUI builds the model with every per-view slice allocated.
//
// items is indexed by the view number as soon as the first list arrives, so a
// nil slice panicked on the very first load ("index out of range [0] with
// length 0"). The constructor is the one place that allocation happens; a bare
// &TUI{} literal is exactly how the crash was introduced.
func newTUI(ctx context.Context, state State) *TUI {
	ti := textinput.New()
	ti.Placeholder = "搜索视频…"
	ti.CharLimit = 120
	ti.Prompt = "⌕ "
	pi := textinput.New()
	pi.Placeholder = "发布纯文本动态…"
	pi.CharLimit = 2000
	pi.Prompt = "✎ "
	return &TUI{
		ctx:       ctx,
		state:     state,
		query:     ti,
		postInput: pi,
		items:     make([][]bapi.Video, viewCount),
	}
}

func (m *TUI) Init() tea.Cmd {
	return tea.Batch(m.refreshStatus(), m.load(viewPopular), tick())
}

func (m *TUI) refreshStatus() tea.Cmd {
	return func() tea.Msg {
		var st Status
		err := CallOnce(m.ctx, m.state, "status", nil, &st)
		return statusMsg{st: st, er: err}
	}
}

func (m *TUI) load(v int) tea.Cmd {
	return func() tea.Msg {
		var got []bapi.Video
		var err error
		switch v {
		case viewPopular:
			err = CallOnce(m.ctx, m.state, "popular", map[string]int{"count": 30}, &got)
		case viewRecommend:
			err = CallOnce(m.ctx, m.state, "recommend",
				map[string]int{"count": 30, "page": 1}, &got)
		case viewSearch:
			q := strings.TrimSpace(m.query.Value())
			if q == "" {
				return listMsg{view: v}
			}
			err = CallOnce(m.ctx, m.state, "search",
				map[string]any{"query": q, "count": 30}, &got)
		}
		return listMsg{view: v, got: got, er: err}
	}
}

// loadMore appends the next recommendation page; the home feed is endless, so
// the list grows when the cursor reaches the last row.
func (m *TUI) loadMore(v int) tea.Cmd {
	if v != viewRecommend || m.morePending || !m.loaded[v] {
		return nil
	}
	m.morePending = true
	page := m.recPage + 1
	return func() tea.Msg {
		var got []bapi.Video
		err := CallOnce(m.ctx, m.state, "recommend",
			map[string]int{"count": 30, "page": page}, &got)
		return listMsg{view: v, got: got, er: err, append: true, page: page}
	}
}

// refresh reloads the current list in place.
func (m *TUI) refresh() tea.Cmd {
	m.msg = "刷新中…"
	m.loaded[m.view] = false
	if m.view == viewRecommend {
		m.recPage = 0
	}
	return m.load(m.view)
}

// play resolves the selected video through the daemon, then hands the picture
// to this terminal: the daemon is detached and cannot paint, so the mpv child
// must belong to the process that owns the pane.
func (m *TUI) play(i int) tea.Cmd {
	list := m.list(m.view)
	if i < 0 || i >= len(list) {
		return nil
	}
	bvid := list[i].ID
	m.msg = "正在解析…"
	if !ForegroundRequested() {
		// Background path: the daemon's mpv window plays, the pane stays live.
		return func() tea.Msg {
			var res Resolution
			if err := CallOnce(m.ctx, m.state, "play", map[string]string{"bvid": bvid}, &res); err != nil {
				return playFailedMsg{er: err}
			}
			return playStartedMsg{res: res}
		}
	}
	return func() tea.Msg {
		var res Resolution
		if err := CallOnce(m.ctx, m.state, "resolve",
			map[string]string{"bvid": bvid}, &res); err != nil {
			return playFailedMsg{er: err}
		}
		cmd, err := PlayCommand(res.Stream, TitleFor(res.Now))
		if err != nil {
			return playFailedMsg{er: err}
		}
		// ExecProcess suspends the TUI, runs mpv on the pane's tty, and
		// resumes the UI when it exits. That handoff is what puts the frames
		// on screen.
		return playbackMsg{res: res, exec: tea.ExecProcess(cmd, func(err error) tea.Msg {
			return playDoneMsg{now: res.Now, er: err}
		})}
	}
}

func (m *TUI) call(method string, params any) tea.Cmd {
	return func() tea.Msg {
		var st Status
		err := CallOnce(m.ctx, m.state, method, params, &st)
		return actionMsg{st: st, er: err}
	}
}

// postDynamic publishes a plain-text dynamic. The person pressed p and Enter
// here, so this terminal command requests and consumes the confirmation ticket
// in one action; MCP callers can only obtain the ticket step.
func (m *TUI) postDynamic(text string) tea.Cmd {
	return func() tea.Msg {
		var conf Confirmation
		if err := CallOnce(m.ctx, m.state, "post", postParams{Text: text}, &conf); err != nil {
			return postDoneMsg{er: err}
		}
		var ok map[string]bool
		if err := CallOnce(m.ctx, m.state, "confirm",
			confirmParams{ID: conf.ID, Approve: true}, &ok); err != nil {
			return postDoneMsg{er: err}
		}
		var posted bapi.DynamicPost
		if err := CallOnce(m.ctx, m.state, "post",
			postParams{Text: text, ConfirmID: conf.ID}, &posted); err != nil {
			return postDoneMsg{er: err}
		}
		return postDoneMsg{url: posted.URL}
	}
}

func (m *TUI) list(v int) []bapi.Video {
	if v < 0 || v >= viewCount {
		return nil
	}
	if v >= len(m.items) {
		return nil
	}
	return m.items[v]
}

// setItems stores one view's rows. Every write goes through here so a model
// built as a bare literal cannot re-introduce the nil-slice panic.
func (m *TUI) setItems(v int, got []bapi.Video) {
	if v < 0 || v >= viewCount {
		return
	}
	if len(m.items) < viewCount {
		grown := make([][]bapi.Video, viewCount)
		copy(grown, m.items)
		m.items = grown
	}
	m.items[v] = got
	m.loaded[v] = true
}

// viewName is the tab label for a view, safe for any value.
func viewName(v int) string {
	if v < 0 || v >= len(viewNames) {
		return ""
	}
	return viewNames[v]
}

func (m *TUI) len() int { return len(m.list(m.view)) }

func (m *TUI) setView(v int) {
	if v < 0 || v >= viewCount {
		return
	}
	m.view, m.cursor, m.offset = v, 0, 0
	m.typing = false
	m.query.Blur()
}

func (m *TUI) showErr(err error) {
	m.err, m.msg = err, ""
	if err != nil {
		m.errTicks = errorVisibleTicks
	} else {
		m.errTicks = 0
	}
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
	case statusMsg:
		m.status = msg.st
		// A successful status poll must not wipe an action error; the 2s tick
		// used to clear a click-play failure before it could be read.
		if msg.er != nil {
			m.showErr(msg.er)
		}
		return m, nil
	case listMsg:
		if msg.er != nil {
			m.showErr(msg.er)
			m.morePending = false
			return m, nil
		}
		m.clearErr()
		if msg.append {
			m.morePending = false
			if msg.view == viewRecommend && msg.page > m.recPage {
				m.recPage = msg.page
			}
			merged := append(m.list(msg.view), msg.got...)
			m.setItems(msg.view, merged)
			m.msg = fmt.Sprintf("推荐：已加载 %d 条", len(merged))
			return m, nil
		}
		m.setItems(msg.view, msg.got)
		if msg.view == viewRecommend {
			m.recPage = 1
		}
		m.cursor, m.offset = 0, 0
		m.msg = fmt.Sprintf("%s：%d 个结果", viewName(msg.view), len(msg.got))
		return m, nil
	case actionMsg:
		m.status = msg.st
		if msg.er != nil {
			m.showErr(msg.er)
		} else {
			m.clearErr()
			m.msg = ""
		}
		return m, m.refreshStatus()
	case postDoneMsg:
		if msg.er != nil {
			m.showErr(msg.er)
		} else {
			m.clearErr()
			m.msg = "已发布动态: " + msg.url
		}
		return m, nil
	case playbackMsg:
		m.status.Now = &msg.res.Now
		m.msg = fmt.Sprintf("播放中：%s", TitleFor(msg.res.Now))
		return m, msg.exec
	case playStartedMsg:
		m.status.Now = &msg.res.Now
		m.clearErr()
		m.msg = fmt.Sprintf("播放中：%s", TitleFor(msg.res.Now))
		return m, m.refreshStatus()
	case playFailedMsg:
		m.showErr(msg.er)
		return m, nil
	case playDoneMsg:
		m.status.Now = &msg.now
		if msg.er != nil {
			m.showErr(msg.er)
		} else {
			m.clearErr()
			m.msg = "已停止"
		}
		return m, m.refreshStatus()
	case tickMsg:
		if m.err != nil {
			if m.errTicks > 0 {
				m.errTicks--
			}
			if m.errTicks == 0 {
				m.err = nil
			}
		}
		return m, tea.Batch(m.refreshStatus(), tick())
	case tea.KeyMsg:
		return m.key(msg)
	case tea.MouseMsg:
		return m.mouse(msg)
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
			return m, m.postDynamic(text)
		}
		var cmd tea.Cmd
		m.postInput, cmd = m.postInput.Update(msg)
		return m, cmd
	}
	if m.typing {
		switch msg.String() {
		case "esc":
			m.typing = false
			m.query.Blur()
			return m, nil
		case "enter":
			m.typing = false
			m.query.Blur()
			return m, m.load(viewSearch)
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
	case "tab":
		m.setView((m.view + 1) % viewCount)
		if !m.loaded[m.view] {
			return m, m.load(m.view)
		}
	case "1":
		m.setView(viewPopular)
		if !m.loaded[viewPopular] {
			return m, m.load(viewPopular)
		}
	case "2":
		m.setView(viewRecommend)
		if !m.loaded[viewRecommend] {
			return m, m.load(viewRecommend)
		}
	case "3":
		m.setView(viewSearch)
	case "/":
		m.setView(viewSearch)
		m.typing = true
		return m, m.query.Focus()
	case "p":
		m.typing = false
		m.query.Blur()
		m.posting = true
		m.postInput.Reset()
		return m, m.postInput.Focus()
	case "j", "down":
		return m, m.move(1)
	case "k", "up":
		return m, m.move(-1)
	case "g":
		m.cursor, m.offset = 0, 0
	case "G":
		m.cursor = m.len() - 1
		m.clamp()
		return m, m.loadMore(viewRecommend)
	case "enter":
		return m, m.play(m.cursor)
	case "r":
		return m, m.refresh()
	case " ":
		method := "pause"
		if pb := m.status.Playback; pb != nil && pb.State == "paused" {
			method = "resume"
		}
		return m, m.call(method, nil)
	case "left", "h":
		return m, m.seekBy(-5)
	case "right", "l":
		return m, m.seekBy(5)
	case "s":
		return m, m.call("stop", nil)
	}
	return m, nil
}

// seekBy moves the background player relative to where it is now. Seeking is
// absolute on the daemon side, so the current position is read first.
func (m *TUI) seekBy(sec float64) tea.Cmd {
	cur := 0.0
	if pb := m.status.Playback; pb != nil {
		cur = pb.Position
	}
	target := cur + sec
	if target < 0 {
		target = 0
	}
	return m.call("seek", map[string]float64{"seconds": target})
}

func (m *TUI) mouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		return m, m.move(-3)
	case tea.MouseButtonWheelDown:
		return m, m.move(3)
	case tea.MouseButtonLeft:
		if msg.Action != tea.MouseActionPress {
			return m, nil
		}
		if msg.Y == 1 && msg.X/10 < viewCount {
			m.setView(msg.X / 10)
			if !m.loaded[m.view] {
				return m, m.load(m.view)
			}
			return m, nil
		}
		if msg.Y >= 3 && msg.Y < m.height-1 {
			if idx := m.offset + (msg.Y - 3); idx >= 0 && idx < m.len() {
				m.cursor = idx
				return m, m.play(idx)
			}
		}
	}
	return m, nil
}

func (m *TUI) move(d int) tea.Cmd {
	m.cursor += d
	m.clamp()
	if m.view == viewRecommend && m.len() > 0 && m.cursor >= m.len()-1 {
		return m.loadMore(viewRecommend)
	}
	return nil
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
	// Report the session's ceiling, not a fixed number: a signed-in session
	// asks for 1080P, and the play line above shows what a stream actually got.
	who := "访客 480P"
	if m.status.LoggedIn {
		who = m.status.Name + " · 1080P"
	}
	fmt.Fprintf(&b, "%s %s  %s  %s  %s\n", styleTitle.Render("哔哩哔哩"),
		styleDim.Render("v"+Version), styleDim.Render(who), styleDim.Render(PlaybackMode()), styleDim.Render(m.playLine()))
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
	if m.posting {
		b.WriteString(m.postInput.View() + "  (Enter 发布动态 · Esc 取消)\n")
	} else if m.typing {
		b.WriteString(m.query.View() + "\n")
	} else if m.view == viewSearch && strings.TrimSpace(m.query.Value()) != "" {
		b.WriteString(styleDim.Render("⌕ "+m.query.Value()+"  (/ 修改)") + "\n")
	} else {
		b.WriteString(styleDim.Render("⌕ / 搜索 · p 发帖 · enter 播放 · r 刷新 · space 暂停 · ←/→ 快退快进") + "\n")
	}
	rows := m.list(m.view)
	h := m.listHeight()
	m.clamp()
	for row := 0; row < h; row++ {
		i := m.offset + row
		if i >= len(rows) {
			b.WriteString("\n")
			continue
		}
		line := clipCells(m.rowText(rows[i]), max(m.width-2, 10))
		if i == m.cursor {
			b.WriteString(styleActive.Render("› "+line) + "\n")
		} else {
			b.WriteString("  " + line + "\n")
		}
	}
	status := "enter 播放 · r 刷新 · q 退出并停止"
	if m.msg != "" {
		status = m.msg
	}
	if m.err != nil {
		status = styleErr.Render("错误: " + m.err.Error())
	}
	b.WriteString(clipCells(status, max(m.width, 10)))
	return padToHeight(b.String(), m.height)
}

func (m *TUI) playLine() string {
	if m.status.Now == nil {
		return ""
	}
	line := fmt.Sprintf("%dp", m.status.Now.Height)
	if pb := m.status.Playback; pb != nil {
		switch pb.State {
		case "playing":
			line += " ▶"
		case "paused":
			line += " ⏸"
		}
		if pb.Duration > 0 {
			line += fmt.Sprintf(" %s/%s",
				bapi.FormatDuration(int(pb.Position)), bapi.FormatDuration(int(pb.Duration)))
		}
	}
	return line
}

func (m *TUI) rowText(v bapi.Video) string {
	return fmt.Sprintf("%s %s %s %s", padCells(bapi.FormatDuration(v.Duration), 7),
		padCells(v.Owner, 14), bapi.FormatAgo(v.PubDate), bapi.CleanText(v.Title))
}

func clampVol(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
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
