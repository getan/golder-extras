package xqcli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/getan/golder-extras/internal/xqapi"
)

// Views, in tab order.
const (
	viewWatch = iota
	viewDetail
	viewCube
	viewFeed
	viewSearch
	viewCount
)

var xqViewNames = []string{"自选", "详情", "组合", "动态", "搜索"}

// TUI is the full-screen client. Every action is one RPC to the daemon, so the
// TUI, the CLI and the MCP adapter share one cookie and one throttle.
type TUI struct {
	ctx   context.Context
	state State

	width, height int
	view          int
	cursor        int
	offset        int
	input         textinput.Model
	inputMode     string // "", "search", "cube", "user"
	status        Status

	groups   []xqapi.WatchGroup
	items    []xqapi.WatchItem
	quotes   []xqapi.Quote
	detail   *xqapi.Quote
	bars     []xqapi.Candle
	cube     *xqapi.Cube
	holdings []xqapi.Holding
	hotCubes []xqapi.HotCube
	profit   string // ranking window for 组合广场
	feed     []xqapi.Status
	feedNext int64
	feedDone bool
	feedBusy bool
	feedSeen map[int64]bool
	feedOpen *xqapi.Status
	feedPos  int
	feedSrc  xqapi.FeedSource
	hits     []xqapi.SymbolHit
	message  string
	err      error
}

type xqStatusMsg struct {
	st Status
	er error
}

type xqWatchMsg struct {
	groups []xqapi.WatchGroup
	items  []xqapi.WatchItem
	quotes []xqapi.Quote
	er     error
}

type xqDetailMsg struct {
	symbol string
	q      xqapi.Quote
	bars   []xqapi.Candle
	er     error
}

type xqCubeMsg struct {
	symbol   string
	cube     xqapi.Cube
	holdings []xqapi.Holding
	er       error
}

type xqFeedMsg struct {
	feed []xqapi.Status
	er   error
}

type xqFeedPageMsg struct {
	page   xqapi.FeedPage
	append bool
	source xqapi.FeedSource
	er     error
}

type xqHotCubesMsg struct {
	list []xqapi.HotCube
	er   error
}

type xqStatusTextMsg struct {
	id   int64
	text string
	er   error
}

type xqSearchMsg struct {
	hits []xqapi.SymbolHit
	er   error
}

type xqTickMsg time.Time

func xqTick() tea.Cmd {
	return tea.Tick(5*time.Second, func(t time.Time) tea.Msg { return xqTickMsg(t) })
}

// RunTUI starts the full-screen client. It returns when the person quits; the
// daemon keeps running so the agent's MCP calls are unaffected.
func RunTUI(ctx context.Context, state State) error {
	m := newTUI(ctx, state)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseAllMotion())
	_, err := p.Run()
	return err
}

func newTUI(ctx context.Context, state State) *TUI {
	ti := textinput.New()
	ti.Placeholder = "代码 / 名称"
	ti.CharLimit = 64
	ti.Prompt = "⌕ "
	return &TUI{ctx: ctx, state: state, input: ti, profit: "monthly_gain",
		feedSeen: map[int64]bool{}, feedSrc: xqapi.SourceFollowing}
}

func (m *TUI) Init() tea.Cmd {
	return tea.Batch(m.loadStatus(), m.loadWatch(), m.loadHotCubes(), m.loadFeedPage(0, false), xqTick())
}

func (m *TUI) loadStatus() tea.Cmd {
	return func() tea.Msg {
		var st Status
		err := CallOnce(m.ctx, m.state, "status", nil, &st)
		return xqStatusMsg{st: st, er: err}
	}
}

func (m *TUI) loadWatch() tea.Cmd {
	return func() tea.Msg {
		var groups []xqapi.WatchGroup
		if err := CallOnce(m.ctx, m.state, "watch_groups", nil, &groups); err != nil {
			return xqWatchMsg{er: err}
		}
		if len(groups) == 0 {
			return xqWatchMsg{}
		}
		items, err := m.watchItems(groups[0].ID)
		if err != nil {
			return xqWatchMsg{groups: groups, er: err}
		}
		quotes := m.batchQuotes(items)
		return xqWatchMsg{groups: groups, items: items, quotes: quotes}
	}
}

func (m *TUI) watchItems(pid int64) ([]xqapi.WatchItem, error) {
	var items []xqapi.WatchItem
	err := CallOnce(m.ctx, m.state, "watch_items", watchParams{PID: pid}, &items)
	return items, err
}

func (m *TUI) batchQuotes(items []xqapi.WatchItem) []xqapi.Quote {
	if len(items) == 0 {
		return nil
	}
	symbols := make([]string, 0, len(items))
	for _, it := range items {
		symbols = append(symbols, it.Symbol)
	}
	var qs []xqapi.Quote
	if err := CallOnce(m.ctx, m.state, "quotes", symbolsParams{Symbols: symbols}, &qs); err != nil {
		return nil
	}
	return qs
}

func (m *TUI) loadDetail(symbol string) tea.Cmd {
	return func() tea.Msg {
		var q xqapi.Quote
		if err := CallOnce(m.ctx, m.state, "quote", symbolParams{Symbol: symbol}, &q); err != nil {
			return xqDetailMsg{symbol: symbol, er: err}
		}
		var bars []xqapi.Candle
		_ = CallOnce(m.ctx, m.state, "kline",
			klineParams{Symbol: symbol, Period: "day", Count: 30}, &bars)
		return xqDetailMsg{symbol: symbol, q: q, bars: bars}
	}
}

func (m *TUI) loadCube(symbol string) tea.Cmd {
	return func() tea.Msg {
		var c xqapi.Cube
		if err := CallOnce(m.ctx, m.state, "cube", cubeParams{Symbol: symbol}, &c); err != nil {
			return xqCubeMsg{symbol: symbol, er: err}
		}
		var hs []xqapi.Holding
		_ = CallOnce(m.ctx, m.state, "holdings", cubeParams{Symbol: symbol}, &hs)
		return xqCubeMsg{symbol: symbol, cube: c, holdings: hs}
	}
}

// loadFeedPage fetches one page of the dynamic feed. append=false replaces the
// list with the newest page (refresh); append=true adds the next older page.
func (m *TUI) loadFeedPage(maxID int64, appendMode bool) tea.Cmd {
	m.feedBusy = true
	src := m.feedSrc
	return func() tea.Msg {
		var page xqapi.FeedPage
		err := CallOnce(m.ctx, m.state, "timeline_page",
			timelinePageParams{MaxID: maxID, Limit: 20, Source: string(src)}, &page)
		return xqFeedPageMsg{page: page, append: appendMode, source: src, er: err}
	}
}

// setFeedSource switches the 动态 submenu tab and reloads from page one.
func (m *TUI) setFeedSource(src xqapi.FeedSource) tea.Cmd {
	m.feedSrc = src
	m.feed, m.feedSeen, m.feedNext, m.feedDone = nil, map[int64]bool{}, 0, false
	m.feedOpen, m.feedPos = nil, 0
	m.cursor, m.offset = 0, 0
	return m.loadFeedPage(0, false)
}

// cycleFeedSource moves through the 动态 submenu by delta, wrapping around.
func (m *TUI) cycleFeedSource(delta int) tea.Cmd {
	cur := 0
	for i, s := range xqapi.FeedSources {
		if s == m.feedSrc {
			cur = i
			break
		}
	}
	n := len(xqapi.FeedSources)
	next := xqapi.FeedSources[((cur+delta)%n+n)%n]
	return m.setFeedSource(next)
}

// loadHotCubes discovers 组合广场's current ranking, so the 组合 tab does not
// require knowing a ZH code in advance.
func (m *TUI) loadHotCubes() tea.Cmd {
	profit := m.profit
	return func() tea.Msg {
		var list []xqapi.HotCube
		err := CallOnce(m.ctx, m.state, "hot_cubes",
			hotCubesParams{Profit: profit, Limit: 20}, &list)
		return xqHotCubesMsg{list: list, er: err}
	}
}

// loadStatusText fetches one post's full body. The feed ships a provider
// summary, so opening a post must ask for the real text; until it arrives the
// reader shows the list copy, and on failure it keeps it and says why.
func (m *TUI) loadStatusText(userID, id int64) tea.Cmd {
	return func() tea.Msg {
		var s xqapi.Status
		err := CallOnce(m.ctx, m.state, "status_show", statusParams{ID: id, UserID: userID}, &s)
		return xqStatusTextMsg{id: id, text: s.Text, er: err}
	}
}

func (m *TUI) doSearch(q string) tea.Cmd {
	return func() tea.Msg {
		var hits []xqapi.SymbolHit
		err := CallOnce(m.ctx, m.state, "search", searchParams{Query: q, Limit: 15}, &hits)
		return xqSearchMsg{hits: hits, er: err}
	}
}

func (m *TUI) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case xqStatusMsg:
		m.status, m.err = msg.st, msg.er
		return m, nil
	case xqWatchMsg:
		m.groups, m.items, m.quotes = msg.groups, msg.items, msg.quotes
		m.err = msg.er
		return m, nil
	case xqDetailMsg:
		if msg.er != nil {
			m.err = msg.er
		} else {
			m.detail, m.bars, m.err = &msg.q, msg.bars, nil
			m.view = viewDetail
		}
		return m, nil
	case xqCubeMsg:
		if msg.er != nil {
			m.err = msg.er
		} else {
			m.cube, m.holdings, m.err = &msg.cube, msg.holdings, nil
			m.view = viewCube
		}
		return m, nil
	case xqFeedMsg:
		m.feed, m.err = msg.feed, msg.er
		return m, nil
	case xqFeedPageMsg:
		m.feedBusy = false
		// A page for a source the person already switched away from must not
		// overwrite the newer list.
		if msg.source != "" && msg.source != m.feedSrc {
			return m, nil
		}
		if msg.er != nil {
			m.err = msg.er
			return m, nil
		}
		m.err = nil
		if !msg.append {
			m.feed = nil
			m.feedSeen = map[int64]bool{}
		}
		added := 0
		for _, s := range msg.page.Statuses {
			if s.ID == 0 || m.feedSeen[s.ID] {
				continue
			}
			m.feedSeen[s.ID] = true
			m.feed = append(m.feed, s)
			added++
		}
		m.feedNext = msg.page.NextMaxID
		m.feedDone = msg.page.NextMaxID <= 0
		switch {
		case msg.append && added == 0:
			m.feedDone = true
			m.message = "没有更多动态了"
		case msg.append:
			m.message = fmt.Sprintf("又加载了 %d 条（共 %d 条）", added, len(m.feed))
		default:
			m.message = fmt.Sprintf("%s 已刷新，%d 条", msg.source.Label(), len(m.feed))
		}
		return m, nil
	case xqHotCubesMsg:
		m.hotCubes, m.err = msg.list, msg.er
		return m, nil
	case xqStatusTextMsg:
		// Only replace the reader's text if the person is still looking at the
		// same post; a slow fetch must not overwrite a newer selection.
		if msg.er != nil {
			m.message = "全文加载失败，显示的是摘要：" + msg.er.Error()
			return m, nil
		}
		if m.feedOpen != nil && m.feedOpen.ID == msg.id {
			m.feedOpen.Text = msg.text
			if m.feedPos > m.feedOpenMax() {
				m.feedPos = m.feedOpenMax()
			}
		}
		return m, nil
	case xqSearchMsg:
		if msg.er != nil {
			m.err, m.message = msg.er, ""
		} else {
			m.hits, m.err = msg.hits, nil
			m.message = fmt.Sprintf("%d 个结果", len(msg.hits))
		}
		m.view, m.cursor, m.offset = viewSearch, 0, 0
		return m, nil
	case xqTickMsg:
		return m, tea.Batch(m.loadStatus(), xqTick())
	case tea.KeyMsg:
		return m.key(msg)
	case tea.MouseMsg:
		return m.mouse(msg)
	}
	return m, nil
}

func (m *TUI) key(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.inputMode != "" {
		switch msg.Type {
		case tea.KeyEsc:
			m.inputMode = ""
			m.input.Blur()
			return m, nil
		case tea.KeyEnter:
			value := strings.TrimSpace(m.input.Value())
			mode := m.inputMode
			m.inputMode = ""
			m.input.Blur()
			switch {
			case value == "":
				return m, nil
			case mode == "search":
				return m, m.doSearch(value)
			case mode == "cube":
				return m, m.loadCube(strings.ToUpper(value))
			case mode == "user":
				return m, m.loadDetail(value) // user ids are not instruments; see README
			}
			return m, nil
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}

	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc":
		if m.feedOpen != nil {
			m.feedOpen = nil
		} else if m.view == viewCube && m.cube != nil {
			m.cube, m.holdings = nil, nil
			m.cursor, m.offset = 0, 0
		} else if m.view == viewDetail && m.detail != nil {
			m.detail = nil
		}
		return m, nil
	case "tab":
		m.view = (m.view + 1) % viewCount
		m.cursor, m.offset = 0, 0
		return m, nil
	case "1":
		m.view = viewWatch
	case "2":
		m.view = viewDetail
	case "3":
		m.view = viewCube
	case "4":
		m.view = viewFeed
	case "5":
		m.view = viewSearch
	case "j", "down":
		if m.feedOpen != nil {
			if m.feedPos < m.feedOpenMax() {
				m.feedPos++
			}
			return m, nil
		}
		m.move(1)
		return m, m.maybeLoadMore()
	case "k", "up":
		if m.feedOpen != nil {
			if m.feedPos > 0 {
				m.feedPos--
			}
			return m, nil
		}
		m.move(-1)
	case "g":
		if m.feedOpen != nil {
			m.feedPos = 0
			return m, nil
		}
		m.cursor, m.offset = 0, 0
	case "G":
		m.cursor = m.len() - 1
		m.clamp()
	case "r":
		// Refresh replaces the feed's first page; with a cursor-based feed,
		// re-reading page one is the only honest way to pick up new posts. The
		// message line reports what came back, so an unchanged feed is visible
		// rather than looking like a dead key.
		return m, m.refresh()
	case "R":
		// Force the next refresh to start from scratch even after "no more".
		m.feedDone = false
		return m, tea.Batch(m.loadFeedPage(0, false))
	case "/":
		m.startInput("search")
		return m, textinput.Blink
	case "c":
		m.startInput("cube")
		return m, textinput.Blink
	case "p":
		// Cycle the 组合广场 ranking window.
		switch m.profit {
		case "monthly_gain":
			m.profit = "daily_gain"
		case "daily_gain":
			m.profit = "annualized_gain_rate"
		default:
			m.profit = "monthly_gain"
		}
		m.cursor, m.offset = 0, 0
		return m, m.loadHotCubes()
	case "s":
		// Second-level tabs under 动态: 关注 / 热门 / 7x24 / 资讯 / 视频 / …
		return m, m.cycleFeedSource(1)
	case "S":
		return m, m.cycleFeedSource(-1)
	case "enter":
		return m, m.openCursor()
	}
	return m, nil
}

// maybeLoadMore asks for the next page when the cursor reaches the end of a
// feed that still has a cursor. Without it, "infinite" would stop at 20 rows.
func (m *TUI) maybeLoadMore() tea.Cmd {
	if m.view != viewFeed || m.feedBusy || m.feedDone {
		return nil
	}
	if m.cursor < len(m.feed)-1 {
		return nil
	}
	return m.loadFeedPage(m.feedNext, true)
}

func (m *TUI) startInput(mode string) {
	m.inputMode = mode
	m.input.SetValue("")
	m.input.Focus()
}

// refresh reloads what the current view actually shows, so `r` never looks
// dead because it refreshed a tab the person is not looking at. The dynamic
// feed always re-reads page one: a cursor feed has no "new since" query, so
// re-reading the newest page is the only honest refresh.
func (m *TUI) refresh() tea.Cmd {
	cmds := []tea.Cmd{m.loadStatus()}
	switch m.view {
	case viewWatch:
		cmds = append(cmds, m.loadWatch())
	case viewCube:
		if m.cube != nil {
			sym := m.cube.Symbol
			cmds = append(cmds, m.loadCube(sym))
		} else {
			cmds = append(cmds, m.loadHotCubes())
		}
	case viewFeed:
		cmds = append(cmds, m.loadFeedPage(0, false))
	case viewDetail:
		if m.detail != nil {
			cmds = append(cmds, m.loadDetail(m.detail.Symbol))
		}
	}
	return tea.Batch(cmds...)
}

func (m *TUI) openCursor() tea.Cmd {
	switch m.view {
	case viewWatch:
		if m.cursor < len(m.quotes) {
			return m.loadDetail(m.quotes[m.cursor].Symbol)
		}
		if m.cursor < len(m.items) {
			return m.loadDetail(m.items[m.cursor].Symbol)
		}
	case viewSearch:
		if m.cursor < len(m.hits) {
			return m.loadDetail(m.hits[m.cursor].Symbol)
		}
	case viewFeed:
		if m.cursor < len(m.feed) {
			s := m.feed[m.cursor]
			m.feedOpen = &s
			m.feedPos = 0
			// The list row is a provider summary; fetch the real body.
			return m.loadStatusText(s.UserID, s.ID)
		}
	case viewCube:
		if m.cube != nil {
			return nil
		}
		if m.cursor < len(m.hotCubes) {
			return m.loadCube(m.hotCubes[m.cursor].Symbol)
		}
	}
	return nil
}

func (m *TUI) mouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		m.move(-3)
		return m, nil
	case tea.MouseButtonWheelDown:
		m.move(3)
		return m, nil
	}
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	if msg.Y == 1 { // tab row
		if idx := msg.X / 12; idx >= 0 && idx < viewCount {
			m.view, m.cursor, m.offset = idx, 0, 0
		}
		return m, nil
	}
	if msg.Y >= 3 && msg.Y < m.height-2 {
		if idx := m.offset + (msg.Y - 3); idx >= 0 && idx < m.len() {
			m.cursor = idx
			return m, m.openCursor()
		}
	}
	return m, nil
}

func (m *TUI) list() []string {
	switch m.view {
	case viewWatch:
		out := make([]string, 0, len(m.quotes))
		for i, q := range m.quotes {
			name := q.Name
			if name == "" && i < len(m.items) {
				name = m.items[i].Name
			}
			out = append(out, fmt.Sprintf("%s %s %9.3f %+7.2f%%",
				padCells(q.Symbol, 10), padCells(name, 16), q.Current, q.Percent))
		}
		return out
	case viewFeed:
		out := make([]string, 0, len(m.feed))
		for _, s := range m.feed {
			out = append(out, fmt.Sprintf("%s %s %s",
				padCells(s.UserName, 14), padCells(xqapi.FormatAgo(s.CreatedAt), 8), clip(oneLine(s.Text), 60)))
		}
		return out
	case viewCube:
		if m.cube != nil {
			return nil
		}
		out := make([]string, 0, len(m.hotCubes))
		for _, c := range m.hotCubes {
			out = append(out, fmt.Sprintf("%s %s 月 %+7.2f%%  累计 %+8.2f%%  %d人",
				padCells(c.Symbol, 8), padCells(c.Name, 16), c.MonthlyGain, c.TotalGain, c.Followers))
		}
		return out
	case viewSearch:
		out := make([]string, 0, len(m.hits))
		for _, h := range m.hits {
			out = append(out, fmt.Sprintf("%s %s", padCells(h.Symbol, 10), h.Name))
		}
		return out
	}
	return nil
}

func (m *TUI) len() int { return len(m.list()) }

func (m *TUI) move(delta int) {
	m.cursor += delta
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

func (m *TUI) listHeight() int {
	h := m.height - 6
	if h < 3 {
		h = 3
	}
	return h
}

var (
	xqTitle  = lipgloss.NewStyle().Bold(true)
	xqActive = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205"))
	xqDim    = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	xqErr    = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
)

func (m *TUI) View() string {
	if m.width == 0 {
		return "loading…"
	}
	var b strings.Builder
	who := "匿名"
	if m.status.LoggedIn {
		who = "已登录 " + m.status.UserID
	}
	fmt.Fprintf(&b, "%s %s  %s  %s\n", xqTitle.Render("雪球"), xqDim.Render("v"+Version),
		xqDim.Render(who), xqDim.Render(fmt.Sprintf("自选 %d · 动态 %d", len(m.items), len(m.feed))))

	for i, name := range xqViewNames {
		label := fmt.Sprintf("%d %s", i+1, name)
		pad := 10 - lipgloss.Width(label)
		if pad < 0 {
			pad = 0
		}
		label += strings.Repeat(" ", pad)
		if i == m.view {
			b.WriteString("[" + label + "]")
		} else {
			b.WriteString(" " + label + " ")
		}
	}
	b.WriteString("\n")

	if m.inputMode != "" {
		b.WriteString(m.input.View() + "\n")
	} else if m.view == viewFeed {
		// Second-level tabs under 动态, so the eight home-page feeds stay off
		// the primary bar. `s` cycles them.
		b.WriteString(m.feedSourceBar() + "\n")
	} else {
		b.WriteString(xqDim.Render("按 / 搜索 · c 输入组合代码 · r 刷新") + "\n")
	}

	switch m.view {
	case viewDetail:
		b.WriteString(m.detailView())
	case viewCube:
		// Two modes share this tab: the 组合广场 list (no cube opened) and one
		// 组合's detail. Only the list goes through the shared row renderer;
		// cubView used to be called unconditionally, which returned an empty
		// string for the list and made the tab look like it held one row.
		if m.cube != nil {
			b.WriteString(m.cubeView())
			break
		}
		fallthrough
	case viewFeed:
		if m.feedOpen != nil {
			b.WriteString(m.feedOpenView())
			break
		}
		fallthrough
	default:
		h := m.listHeight()
		rows := m.list()
		m.clamp()
		for row := 0; row < h; row++ {
			i := m.offset + row
			if i >= len(rows) {
				b.WriteString("\n")
				continue
			}
			// Clip to the terminal: a row wider than the screen soft-wraps and
			// silently doubles the frame's height, which hides rows.
			text := clipCells(rows[i], max(m.width-2, 10))
			if i == m.cursor {
				b.WriteString(xqActive.Render("› "+text) + "\n")
			} else {
				b.WriteString("  " + text + "\n")
			}
		}
	}

	msg := "1-5/tab 切换 · j/k 移动 · enter 打开 · / 搜索 · c 组合 · r 刷新 · q 退出"
	if m.view == viewWatch && len(m.items) == 0 {
		msg = "自选需要登录：golder-xueqiu login（匿名只能看行情）"
	}
	if m.view == viewCube && m.cube == nil {
		msg = "组合广场 · p 切换 月/日/年化 榜单 · enter 查看组合 · c 直接输入代码"
	}
	if m.view == viewFeed {
		switch {
		case m.feedOpen != nil:
			msg = "j/k 滚动全文 · esc 返回列表"
		case m.feedBusy:
			msg = "正在加载…"
		case m.feedDone:
			msg = "已经到底了 · R 从头再刷 · j/k 移动 · enter 看全文"
		default:
			msg = "j/k 移动到底部自动加载 · enter 看全文 · r 刷新"
		}
	}
	if m.err != nil {
		msg = xqErr.Render("错误: " + m.err.Error())
	} else if m.message != "" {
		msg = xqDim.Render(m.message)
	}
	b.WriteString(clipCells(msg, max(m.width, 10)))
	// Bubble Tea only repaints the cells a frame covers. A shorter frame (for
	// example 搜索 with no results after a tall 动态 list) therefore left the
	// previous frame's rows visible at the bottom. Padding every frame to the
	// terminal height makes each render self-contained.
	return padToHeight(b.String(), m.height)
}

// padToHeight appends blank lines until the frame has exactly h lines.
//
// The frame must not end with a newline: Bubble Tea measures the frame as a
// block, and a trailing newline makes h+1 rows for an h-line terminal. A
// too-tall frame scrolls the terminal by one row, which shifts the whole UI up
// and leaves the previous frame's last row visible at the bottom — the stale
// 动态 row that appeared under 自选.
func padToHeight(frame string, h int) string {
	if h <= 0 {
		return strings.TrimSuffix(frame, "\n")
	}
	frame = strings.TrimSuffix(frame, "\n")
	lines := strings.Count(frame, "\n")
	if frame != "" {
		lines++
	}
	if lines >= h {
		// Too tall already: drop the excess rather than let the terminal scroll.
		if lines > h {
			frame = strings.Join(strings.Split(frame, "\n")[:h], "\n")
		}
		return frame
	}
	if frame == "" {
		return strings.Repeat("\n", h-1)
	}
	return frame + strings.Repeat("\n", h-lines)
}

func (m *TUI) detailView() string {
	if m.detail == nil {
		return "按 / 搜索并回车，或从自选里 enter 打开一只股票\n"
	}
	q := *m.detail
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s  %s\n", q.Symbol, q.Name, xqDim.Render(q.Status))
	fmt.Fprintf(&b, "现价 %.3f  涨跌 %.2f%%  开 %.3f  高 %.3f  低 %.3f  昨收 %.3f\n",
		q.Current, q.Percent, q.Open, q.High, q.Low, q.LastClose)
	fmt.Fprintf(&b, "成交额 %.0f  换手 %.2f%%  PE %.2f  PB %.2f\n",
		q.Amount, q.Turnover, q.PeTTM, q.Pb)
	b.WriteString(trendChart(m.bars, min(m.width-6, 72), 8))
	return b.String()
}

// trendChart draws closes as a small line chart: enough to see the shape of a
// month without pretending to be a candlestick terminal.
func trendChart(bars []xqapi.Candle, width, height int) string {
	if len(bars) < 2 {
		return xqDim.Render("（暂无走势数据）") + "\n"
	}
	if width < 10 {
		width = 10
	}
	if width > len(bars)*2 {
		width = len(bars) * 2
	}
	lo, hi := bars[0].Close, bars[0].Close
	for _, b := range bars {
		if b.Close < lo {
			lo = b.Close
		}
		if b.Close > hi {
			hi = b.Close
		}
	}
	span := hi - lo
	if span == 0 {
		span = 1
	}
	// Sample the series down to the available columns.
	cols := make([]float64, width)
	for x := 0; x < width; x++ {
		idx := x * (len(bars) - 1) / max(width-1, 1)
		cols[x] = bars[idx].Close
	}
	grid := make([][]rune, height)
	for y := range grid {
		grid[y] = make([]rune, width)
		for x := range grid[y] {
			grid[y][x] = ' '
		}
	}
	for x, v := range cols {
		y := int(float64(height-1) * (hi - v) / span)
		y = max(0, min(height-1, y))
		grid[y][x] = '•'
		if x > 0 {
			py := int(float64(height-1) * (hi - cols[x-1]) / span)
			py = max(0, min(height-1, py))
			for yy := min(py, y) + 1; yy < max(py, y); yy++ {
				grid[yy][x] = '│'
			}
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", xqDim.Render(fmt.Sprintf("近 %d 日收盘趋势  %.2f → %.2f  高 %.2f  低 %.2f  区间 %+.1f%%",
		len(bars), bars[0].Close, bars[len(bars)-1].Close, hi, lo, (bars[len(bars)-1].Close/bars[0].Close-1)*100)))
	for y := range grid {
		label := ""
		if y == 0 {
			label = fmt.Sprintf("%8.2f ", hi)
		} else if y == height-1 {
			label = fmt.Sprintf("%8.2f ", lo)
		} else {
			label = "         "
		}
		fmt.Fprintf(&b, "%s%s\n", xqDim.Render(label), string(grid[y]))
	}
	return b.String()
}

func (m *TUI) cubeView() string {
	if m.cube == nil {
		if len(m.hotCubes) == 0 {
			return "组合广场加载中…（需要登录；按 c 可直接输入 ZH 代码）\n"
		}
		return ""
	}
	c := *m.cube
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n", c.Symbol, c.Name)
	fmt.Fprintf(&b, "净值 %.4f  日 %.2f%%  月 %.2f%%  累计 %.2f%%  年化 %.2f%%\n",
		c.NetValue, c.DailyGain, c.MonthlyGain, c.TotalGain, c.Annualized)
	b.WriteString(xqDim.Render("持仓") + "\n")
	for _, h := range m.holdings {
		fmt.Fprintf(&b, "  %-10s %-14s %6.2f%%\n", h.Symbol, clip(h.Name, 14), h.Weight)
	}
	if m.holdings == nil {
		b.WriteString(xqDim.Render("  （持仓未公开或暂无调仓记录）") + "\n")
	}
	b.WriteString(xqDim.Render("esc 返回组合广场") + "\n")
	return b.String()
}

func (m *TUI) feedOpenView() string {
	s := *m.feedOpen
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s\n", xqTitle.Render(s.UserName), xqDim.Render(xqapi.FormatAgo(s.CreatedAt)))
	fmt.Fprintf(&b, "%s\n\n", xqDim.Render(fmt.Sprintf("赞 %d · 回复 %d · 转发 %d", s.Likes, s.Replies, s.Retweets)))
	// Wrap by display columns, not runes: a Chinese character is two columns,
	// so rune-based wrapping produced lines twice as wide as the terminal. The
	// terminal then soft-wrapped each of them again, which pushed the frame
	// past its height and hid the middle of the post.
	lines := wrapText(s.Text, max(m.width-2, 20))
	h := m.feedBodyRows()
	end := min(len(lines), m.feedPos+h)
	for i := m.feedPos; i < end; i++ {
		b.WriteString(lines[i] + "\n")
	}
	b.WriteString(xqDim.Render(fmt.Sprintf("第 %d–%d 行 / 共 %d 行 · j/k 滚动 · esc 返回", m.feedPos+1, end, len(lines))))
	return b.String()
}

// feedOpenMax bounds the scroll offset so j stops at the last screen of text.
func (m *TUI) feedOpenMax() int {
	if m.feedOpen == nil {
		return 0
	}
	return max(0, len(wrapText(m.feedOpen.Text, max(m.width-2, 20)))-m.feedBodyRows())
}

// feedBodyRows is how many body lines fit between the reader's header and its
// scroll indicator.
//
// The frame is: title + tabs + hint (3), reader header name + counters + blank
// (3), the body, and the indicator (1) — so the body gets height-7. The budget
// used to be height-6, which made the reader one row taller than the terminal;
// the terminal scrolled and the middle of a long post was never on screen.
func (m *TUI) feedBodyRows() int {
	return max(1, m.height-7)
}

// feedSourceBar renders the second-level 动态 tabs. It stays one line: eight
// sources fit a normal terminal, and a bar that wraps would cost the list a
// row on every frame.
func (m *TUI) feedSourceBar() string {
	var b strings.Builder
	for i, s := range xqapi.FeedSources {
		label := s.Label()
		if s == m.feedSrc {
			label = "[" + label + "]"
		} else {
			label = " " + label + " "
		}
		if i > 0 {
			b.WriteString(" ")
		}
		if s == m.feedSrc {
			b.WriteString(xqActive.Render(label))
		} else {
			b.WriteString(xqDim.Render(label))
		}
	}
	b.WriteString(xqDim.Render("  s/S 切换来源"))
	return clipCells(b.String(), max(m.width, 20))
}

// wrapText splits text into display-width-bounded lines, preserving explicit
// newlines. It never drops characters: every rune ends up in exactly one line.
func wrapText(s string, width int) []string {
	if width < 1 {
		width = 1
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		out = append(out, wrapCells(para, width)...)
	}
	return out
}

// wrapCells wraps one paragraph at width display columns.
func wrapCells(s string, width int) []string {
	if s == "" {
		return []string{""}
	}
	var out []string
	var cur strings.Builder
	used := 0
	for _, r := range s {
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
	return out
}

// wrapRunes is kept for callers that genuinely measure in runes (the line UI's
// fixed-width console). The TUI uses wrapText.
func wrapRunes(s string, width int) []string {
	if s == "" {
		return []string{""}
	}
	var out []string
	var cur []rune
	for _, r := range s {
		cur = append(cur, r)
		if len(cur) >= width {
			out = append(out, string(cur))
			cur = cur[:0]
		}
	}
	if len(cur) > 0 {
		out = append(out, string(cur))
	}
	return out
}
