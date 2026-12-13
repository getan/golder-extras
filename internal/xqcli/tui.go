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
	feed     []xqapi.Status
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
	return &TUI{ctx: ctx, state: state, input: ti}
}

func (m *TUI) Init() tea.Cmd {
	return tea.Batch(m.loadStatus(), m.loadWatch(), m.loadFeed(), xqTick())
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

func (m *TUI) loadFeed() tea.Cmd {
	return func() tea.Msg {
		var feed []xqapi.Status
		err := CallOnce(m.ctx, m.state, "timeline", timelineParams{Limit: 20}, &feed)
		return xqFeedMsg{feed: feed, er: err}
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
		m.move(1)
	case "k", "up":
		m.move(-1)
	case "g":
		m.cursor, m.offset = 0, 0
	case "G":
		m.cursor = m.len() - 1
		m.clamp()
	case "r":
		return m, tea.Batch(m.loadStatus(), m.loadWatch(), m.loadFeed())
	case "/":
		m.startInput("search")
		return m, textinput.Blink
	case "c":
		m.startInput("cube")
		return m, textinput.Blink
	case "enter":
		return m, m.openCursor()
	}
	return m, nil
}

func (m *TUI) startInput(mode string) {
	m.inputMode = mode
	m.input.SetValue("")
	m.input.Focus()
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
			out = append(out, fmt.Sprintf("%-10s %-14s %9.3f %+7.2f%%", q.Symbol, clip(name, 14), q.Current, q.Percent))
		}
		return out
	case viewFeed:
		out := make([]string, 0, len(m.feed))
		for _, s := range m.feed {
			out = append(out, fmt.Sprintf("%-14s %-8s %s", clip(s.UserName, 14), xqapi.FormatAgo(s.CreatedAt), clip(oneLine(s.Text), 60)))
		}
		return out
	case viewSearch:
		out := make([]string, 0, len(m.hits))
		for _, h := range m.hits {
			out = append(out, fmt.Sprintf("%-10s %s", h.Symbol, h.Name))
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
	fmt.Fprintf(&b, "%s  %s  %s\n", xqTitle.Render("雪球"), xqDim.Render(who),
		xqDim.Render(fmt.Sprintf("自选 %d · 动态 %d", len(m.items), len(m.feed))))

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
	} else {
		b.WriteString(xqDim.Render("按 / 搜索 · c 输入组合代码 · r 刷新") + "\n")
	}

	switch m.view {
	case viewDetail:
		b.WriteString(m.detailView())
	case viewCube:
		b.WriteString(m.cubeView())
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
			if i == m.cursor {
				b.WriteString(xqActive.Render("› "+rows[i]) + "\n")
			} else {
				b.WriteString("  " + rows[i] + "\n")
			}
		}
	}

	msg := "1-5/tab 切换 · j/k 移动 · enter 打开 · / 搜索 · c 组合 · r 刷新 · q 退出"
	if m.view == viewWatch && len(m.items) == 0 {
		msg = "自选需要登录：golder-xueqiu login（匿名只能看行情）"
	}
	if m.err != nil {
		msg = xqErr.Render("错误: " + m.err.Error())
	} else if m.message != "" {
		msg = xqDim.Render(m.message)
	}
	b.WriteString(msg)
	return b.String()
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
	b.WriteString(xqDim.Render("近 30 日收盘（旧→新）") + "\n")
	limit := m.listHeight() - 5
	if limit < 1 {
		limit = 1
	}
	for i := 0; i < len(m.bars) && i < limit; i++ {
		bar := m.bars[i]
		fmt.Fprintf(&b, "%s  C %.3f  %+.2f%%\n", formatTime(bar.Time), bar.Close, bar.Percent)
	}
	return b.String()
}

func (m *TUI) cubeView() string {
	if m.cube == nil {
		return "按 c 输入组合代码（ZH 开头），回车查看净值与持仓\n"
	}
	c := *m.cube
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n", c.Symbol, c.Name)
	fmt.Fprintf(&b, "净值 %.4f  日 %.2f%%  月 %.2f%%  累计 %.2f%%  年化 %.2f%%\n",
		c.NetValue, c.DailyGain, c.MonthlyGain, c.TotalGain, c.Annualized)
	for _, h := range m.holdings {
		fmt.Fprintf(&b, "  %-10s %-14s %6.2f%%\n", h.Symbol, clip(h.Name, 14), h.Weight)
	}
	return b.String()
}
