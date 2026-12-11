package necli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/getan/golder-extras/internal/api"
	"github.com/getan/golder-extras/internal/player"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The four views, in tab order. Liked is first because it is the surface a
// person opens this program for; Roam is the second.
const (
	viewLiked = iota
	viewRoam
	viewSearch
	viewQueue
	viewCount
)

var viewNames = []string{"喜欢", "漫游", "搜索", "队列"}

// TUI is the full-screen client. It never holds the login or the player: every
// action is one RPC to the daemon, exactly like the line UI and the MCP adapter.
type TUI struct {
	ctx   context.Context
	state State

	width, height int
	view          int
	cursor        int
	offset        int
	query         textinput.Model
	searching     bool
	status        Status
	queue         queueResult
	liked         []api.Song
	roam          []api.Song
	roamLoaded    bool
	found         []api.Song
	likedNow      bool
	likedKnown    bool
	// pendingLike is the ticket from the first l press. The second press
	// consumes it: two deliberate keypresses with a visible prompt in between
	// are the person's confirmation, which is what the gate is for. An agent
	// over MCP still cannot complete it, because it cannot press a key here.
	pendingLike  string
	pendingTrack int64
	message      string
	err          error
}

type statusMsg struct {
	st playerStatus
	er error
}

// fullStatusMsg carries the network-backed status, refreshed only when the
// person acts or the TUI starts, not by the once-a-second tick.
type fullStatusMsg struct {
	st Status
	er error
}

type searchMsg struct {
	q   string
	er  error
	got []api.Song
}

type listMsg struct {
	view int
	er   error
	got  []api.Song
}

type queueMsg struct {
	q  queueResult
	er error
}

type actionMsg struct {
	er error
}

type likeStateMsg struct {
	id    int64
	liked bool
	er    error
}

// tickMsg refreshes what the daemon has done since the last look: a track that
// ended on its own, or one the agent started over MCP.
type tickMsg time.Time

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// RunTUI starts the full-screen client. It returns only when the person quits
// or the terminal goes away; the daemon is untouched.
func RunTUI(ctx context.Context, state State) error {
	m := newTUI(ctx, state)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseAllMotion())
	_, err := p.Run()
	return err
}

func newTUI(ctx context.Context, state State) *TUI {
	ti := textinput.New()
	ti.Placeholder = "搜索歌曲…"
	ti.CharLimit = 120
	ti.Prompt = "⌕ "
	return &TUI{ctx: ctx, state: state, query: ti}
}

func (m *TUI) Init() tea.Cmd {
	return tea.Batch(m.refreshStatus(), m.refreshFullStatus(), m.refreshQueue(), m.loadList(viewLiked), tick())
}

// openView switches tab and loads what that view needs on first use. Roam is
// personal FM: the batch changes between loads, so it is fetched when the tab is
// opened and again on r rather than kept from startup.
func (m *TUI) openView(v int) tea.Cmd {
	m.setView(v)
	switch v {
	case viewRoam:
		if !m.roamLoaded {
			return m.loadList(viewRoam)
		}
	}
	return nil
}

func (m *TUI) refreshStatus() tea.Cmd {
	return func() tea.Msg {
		var st playerStatus
		err := CallOnce(m.ctx, m.state, "player_status", nil, &st)
		return statusMsg{st: st, er: err}
	}
}

func (m *TUI) refreshFullStatus() tea.Cmd {
	return func() tea.Msg {
		var st Status
		err := CallOnce(m.ctx, m.state, "status", nil, &st)
		return fullStatusMsg{st: st, er: err}
	}
}

func (m *TUI) refreshQueue() tea.Cmd {
	return func() tea.Msg {
		var q queueResult
		err := CallOnce(m.ctx, m.state, "queue", nil, &q)
		return queueMsg{q: q, er: err}
	}
}

// loadList fetches one of the provider-backed lists. Queue is local and does
// not go through here.
func (m *TUI) loadList(view int) tea.Cmd {
	return func() tea.Msg {
		var songs []api.Song
		var err error
		switch view {
		case viewLiked:
			err = CallOnce(m.ctx, m.state, "liked", searchParams{Limit: 500}, &songs)
		case viewRoam:
			err = CallOnce(m.ctx, m.state, "roam", searchParams{Limit: 60}, &songs)
		}
		return listMsg{view: view, got: songs, er: err}
	}
}

func (m *TUI) call(method string, params any) tea.Cmd {
	return func() tea.Msg {
		var st Status
		err := CallOnce(m.ctx, m.state, method, params, &st)
		return actionMsg{er: err}
	}
}

func (m *TUI) search(q string) tea.Cmd {
	return func() tea.Msg {
		var songs []api.Song
		err := CallOnce(m.ctx, m.state, "search", searchParams{Query: q, Limit: 50}, &songs)
		return searchMsg{q: q, got: songs, er: err}
	}
}

func (m *TUI) refreshLikeState() tea.Cmd {
	id := m.status.Track.ID
	if id == 0 {
		return nil
	}
	return func() tea.Msg {
		var res struct {
			Liked bool `json:"liked"`
		}
		err := CallOnce(m.ctx, m.state, "like_state", idParams{ID: id}, &res)
		return likeStateMsg{id: id, liked: res.Liked, er: err}
	}
}

// likeCurrent asks the daemon for a like ticket on the playing track; the
// terminal shows the pending request, and /approve <id> performs the write.
func (m *TUI) likeCurrent() tea.Cmd {
	id := m.status.Track.ID
	return func() tea.Msg {
		var out json.RawMessage
		err := CallOnce(m.ctx, m.state, "like_current", likeParams{SongID: id}, &out)
		return likeTicketMsg{raw: out, er: err, track: id}
	}
}

// likeOrConfirm is the single path behind both the l key and a heart click:
// the first press requests a ticket, the second consumes it. That is the same
// gate the MCP tool goes through; an agent cannot press keys in this terminal.
func (m *TUI) likeOrConfirm() tea.Cmd {
	if m.status.Track.ID == 0 {
		m.message = "没有在播放的歌曲"
		return nil
	}
	if m.pendingLike != "" && m.pendingTrack == m.status.Track.ID {
		return m.confirmLike(m.pendingLike, m.pendingTrack)
	}
	return m.likeCurrent()
}

type likeTicketMsg struct {
	raw   json.RawMessage
	er    error
	track int64
}

// confirmLike consumes a ticket and performs the write.
func (m *TUI) confirmLike(ticket string, track int64) tea.Cmd {
	return func() tea.Msg {
		var out map[string]any
		err := CallOnce(m.ctx, m.state, "like", likeParams{SongID: track, ConfirmID: ticket}, &out)
		return likeDoneMsg{er: err}
	}
}

type likeDoneMsg struct {
	er error
}

// play starts the cursor row. On a provider list it replaces the queue with the
// whole visible list and starts at the clicked row, which is how a person
// expects "play from here" to behave.
func (m *TUI) play(i int) tea.Cmd {
	if m.view == viewQueue {
		if i < 0 || i >= len(m.queue.Tracks) {
			return nil
		}
		return m.call("play_queue", idParams{ID: m.queue.Tracks[i].ID})
	}
	list := m.list(m.view)
	if i < 0 || i >= len(list) {
		return nil
	}
	items := make([]playListItem, 0, len(list))
	for _, s := range list {
		items = append(items, playListItem{ID: s.ID, Name: s.Name,
			Artist: strings.Join(s.Artists, " / ")})
	}
	return m.call("play_list", playListParams{Tracks: items, Start: i})
}

func (m *TUI) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case statusMsg:
		m.status.Backend, m.status.Track = msg.st.Backend, msg.st.Track
		m.status.State, m.status.Volume = msg.st.State, msg.st.Volume
		m.status.Queue = msg.st.Queue
		m.err = msg.er
		if m.pendingLike != "" && msg.st.Track.ID != m.pendingTrack {
			m.pendingLike, m.pendingTrack = "", 0
			m.message = "歌曲已切换，喜欢确认已取消"
		}
		return m, nil
	case fullStatusMsg:
		// Only the account comes from the provider; the play state is local and
		// must not be overwritten by a slower network answer.
		m.status.Account = msg.st.Account
		m.status.Caps = msg.st.Caps
		m.err = msg.er
		return m, nil
	case queueMsg:
		m.queue, m.err = msg.q, msg.er
		return m, nil
	case listMsg:
		if msg.er != nil {
			m.err, m.message = msg.er, ""
			return m, nil
		}
		switch msg.view {
		case viewLiked:
			m.liked = msg.got
			m.message = fmt.Sprintf("我喜欢的音乐：%d 首", len(msg.got))
		case viewRoam:
			m.roam = msg.got
			m.roamLoaded = true
			m.message = fmt.Sprintf("漫游：%d 首", len(msg.got))
		}
		m.err = nil
		m.cursor, m.offset = 0, 0
		return m, nil
	case tickMsg:
		return m, tea.Batch(m.refreshStatus(), m.refreshQueue(), tick())
	case searchMsg:
		if msg.er != nil {
			m.err, m.message = msg.er, ""
		} else {
			m.found, m.err = msg.got, nil
			m.message = fmt.Sprintf("%q：%d 个结果", msg.q, len(msg.got))
		}
		m.view, m.cursor, m.offset, m.searching = viewSearch, 0, 0, false
		m.query.Blur()
		return m, nil
	case actionMsg:
		m.err = msg.er
		return m, tea.Batch(m.refreshStatus(), m.refreshFullStatus(), m.refreshQueue(), m.refreshLikeState())
	case likeStateMsg:
		if msg.er == nil && msg.id == m.status.Track.ID {
			m.likedNow, m.likedKnown = msg.liked, true
		}
		return m, nil
	case likeTicketMsg:
		if msg.er != nil {
			m.err = msg.er
			return m, nil
		}
		var conf struct {
			ID      string `json:"id"`
			Summary string `json:"summary"`
			Expires string `json:"expires"`
		}
		if err := json.Unmarshal(msg.raw, &conf); err != nil || conf.ID == "" {
			m.message = "已提交喜欢"
			return m, m.refreshLikeState()
		}
		m.pendingLike, m.pendingTrack = conf.ID, msg.track
		m.message = fmt.Sprintf("喜欢《%s》？再按一次 l 确认（2 分钟内有效）", m.status.Track.Name)
		return m, nil
	case likeDoneMsg:
		m.pendingLike, m.pendingTrack = "", 0
		if msg.er != nil {
			m.err = msg.er
			return m, nil
		}
		m.message = "已喜欢"
		return m, m.refreshLikeState()
	case tea.KeyMsg:
		return m.key(msg)
	case tea.MouseMsg:
		return m.mouse(msg)
	}
	return m, nil
}

func (m *TUI) key(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.searching {
		switch msg.Type {
		case tea.KeyEsc:
			m.searching = false
			m.query.Blur()
			return m, nil
		case tea.KeyEnter:
			q := strings.TrimSpace(m.query.Value())
			if q == "" {
				m.searching = false
				m.query.Blur()
				return m, nil
			}
			m.message = "搜索 " + q + "…"
			return m, m.search(q)
		}
		var cmd tea.Cmd
		m.query, cmd = m.query.Update(msg)
		return m, cmd
	}

	switch keyAction(msg) {
	case ActQuit:
		// Closing the UI must not leave audio (or an idle mpv) behind a closed
		// window. shutdown stops the player and asks the daemon to return, so
		// its mpv child process exits too.
		var st Status
		_ = CallOnce(m.ctx, m.state, "shutdown", nil, &st)
		return m, tea.Quit
	case ActView1:
		return m, m.openView(viewLiked)
	case ActView2:
		return m, m.openView(viewRoam)
	case ActView3:
		return m, m.openView(viewSearch)
	case ActView4:
		return m, m.openView(viewQueue)
	case ActTab:
		return m, m.openView((m.view + 1) % viewCount)
	case ActRoamAgain:
		// r on the roam tab draws a new batch; elsewhere it does nothing.
		if m.view == viewRoam {
			return m, m.loadList(viewRoam)
		}
	case ActLike:
		return m, m.likeOrConfirm()
	case ActUp:
		m.move(-1)
	case ActDown:
		m.move(1)
	case ActPageUp:
		m.move(-10)
	case ActPageDown:
		m.move(10)
	case ActFirst:
		m.cursor, m.offset = 0, 0
	case ActLast:
		m.cursor = m.len() - 1
		m.clamp()
	case ActSubmit:
		if cmd := m.play(m.cursor); cmd != nil {
			return m, cmd
		}
	case ActPause:
		if m.playing() {
			return m, m.call("pause", nil)
		}
		return m, m.call("resume", nil)
	case ActNext:
		return m, m.call("next", nil)
	case ActPrev:
		return m, m.call("prev", nil)
	case ActVolUp:
		return m, m.call("volume", volumeParams{Percent: clampVolume(m.status.Volume + 5)})
	case ActVolDown:
		return m, m.call("volume", volumeParams{Percent: clampVolume(m.status.Volume - 5)})
	case ActSearch:
		m.setView(viewSearch)
		m.searching = true
		m.query.Focus()
		return m, textinput.Blink
	}
	return m, nil
}

// setView switches tab, resets the cursor, and lazily loads a provider list the
// first time it is opened (roam is personal FM and changes between loads, so a
// reload key is deliberately not part of this first version).
func (m *TUI) setView(v int) {
	if v < 0 || v >= viewCount {
		return
	}
	m.view, m.cursor, m.offset = v, 0, 0
	m.searching = false
	m.query.Blur()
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
	l := m.layout()
	switch l.hit(msg.X, msg.Y) {
	case ClickTab:
		return m, m.openView(msg.X / 10)
	case ClickList:
		if idx, ok := m.rowAt(msg.Y); ok {
			m.cursor = idx
			// One click starts the row. That is what a music list affords: a
			// click means "play this", and starting playback is cheap to undo.
			if cmd := m.play(idx); cmd != nil {
				return m, cmd
			}
		}
	case ClickPlayPause:
		if m.playing() {
			return m, m.call("pause", nil)
		}
		return m, m.call("resume", nil)
	case ClickNext:
		return m, m.call("next", nil)
	case ClickPrev:
		return m, m.call("prev", nil)
	case ClickVolumeBar:
		frac := (msg.X - l.volumeStart) * 100 / l.volumeWidth
		return m, m.call("volume", volumeParams{Percent: clampVolume(frac)})
	case ClickHeart:
		return m, m.likeOrConfirm()
	case ClickSearchBox:
		m.setView(viewSearch)
		m.searching = true
		m.query.Focus()
		return m, textinput.Blink
	}
	return m, nil
}

// list returns the provider-backed rows of one view. The queue is separate
// because its entries are player.Track, not api.Song.
func (m *TUI) list(view int) []api.Song {
	switch view {
	case viewLiked:
		return m.liked
	case viewRoam:
		return m.roam
	case viewSearch:
		return m.found
	}
	return nil
}

func (m *TUI) len() int {
	if m.view == viewQueue {
		return len(m.queue.Tracks)
	}
	return len(m.list(m.view))
}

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

func (m *TUI) rowAt(y int) (int, bool) {
	l := m.layout()
	if y < l.listTop || y >= l.listTop+l.listHeight {
		return 0, false
	}
	i := m.offset + (y - l.listTop)
	if i < 0 || i >= m.len() {
		return 0, false
	}
	return i, true
}

func (m *TUI) listHeight() int {
	// Four fixed rows above the list (now playing, meta, tabs, search), the
	// control bar and the help line below it.
	h := m.height - 6
	if h < 3 {
		h = 3
	}
	return h
}

// playing is the local truth: the player state arrives every tick.
func (m *TUI) playing() bool { return m.status.State == player.StatePlaying }

func (m *TUI) layout() layout {
	l := layout{width: m.width, height: m.height, volumeStart: 8, volumeWidth: 12}
	l.heartStart = lipgloss.Width(fmt.Sprintf("%s %s %s   %s   ", "⏮", "▶", "⏭", volumeBar(0)))
	l.tabsRow = 2
	l.searchRow = 3
	l.listTop = 4
	l.listHeight = m.listHeight()
	l.controlRow = l.listTop + l.listHeight
	return l
}

func clampVolume(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

var (
	titleStyle  = lipgloss.NewStyle().Bold(true)
	activeStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205"))
	dimStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
)

// tab renders one fixed-width (10-cell) tab, so a click maps to x/10.
func tab(i int, active bool) string {
	label := fmt.Sprintf("%d %s", i+1, viewNames[i])
	pad := 8 - lipgloss.Width(label)
	if pad < 0 {
		pad = 0
	}
	label += strings.Repeat(" ", pad)
	if active {
		return "[" + label + "]"
	}
	return " " + label + " "
}

func (m *TUI) View() string {
	if m.width == 0 {
		return "loading…"
	}
	var b strings.Builder
	np := "nothing playing"
	state := string(m.status.State)
	if m.status.Track.Name != "" {
		np = titleStyle.Render(m.status.Track.Name)
		if m.status.Track.Artist != "" {
			np += dimStyle.Render(" — " + m.status.Track.Artist)
		}
	}
	fmt.Fprintf(&b, "%s  %s\n", np, dimStyle.Render(state))
	fmt.Fprintf(&b, "%s\n", dimStyle.Render(fmt.Sprintf(
		"%s · 音量 %d%% · 队列 %d · %s %s · 喜欢 %d · 漫游 %d",
		m.status.Backend, m.status.Volume, len(m.queue.Tracks), accountLine(m.status),
		heart(m.likedNow, m.likedKnown), len(m.liked), len(m.roam))))

	var tabs strings.Builder
	for i := 0; i < viewCount; i++ {
		tabs.WriteString(tab(i, i == m.view))
	}
	b.WriteString(tabs.String() + "\n")

	// Search box: a live input in the search view, a clickable hint elsewhere.
	if m.view == viewSearch {
		b.WriteString(m.query.View() + "\n")
	} else {
		b.WriteString(dimStyle.Render("⌕ 按 / 或点击这里搜索") + "\n")
	}

	h := m.listHeight()
	n := m.len()
	m.clamp()
	for row := 0; row < h; row++ {
		i := m.offset + row
		if i >= n {
			b.WriteString("\n")
			continue
		}
		b.WriteString(m.renderRow(i, i == m.cursor) + "\n")
	}

	playIcon := "▶"
	if m.playing() {
		playIcon = "⏸"
	}
	fmt.Fprintf(&b, "%s %s %s   %s   %s   %s\n",
		dimStyle.Render("⏮"), activeStyle.Render(playIcon), dimStyle.Render("⏭"),
		volumeBar(m.status.Volume),
		heart(m.likedNow, m.likedKnown),
		dimStyle.Render("− / +"))

	msg := "1-4/tab 切换 · j/k 移动 · enter 播放 · space 暂停 · n/p 切歌 · l/点♥ 喜欢 · r 重新漫游 · / 搜索 · q 退出并停止"
	if m.err != nil {
		msg = errStyle.Render("错误: " + m.err.Error())
	} else if m.message != "" {
		msg = dimStyle.Render(m.message)
	}
	b.WriteString(msg)
	return b.String()
}

func (m *TUI) renderRow(i int, selected bool) string {
	var label, sub string
	if m.view == viewQueue {
		if i >= len(m.queue.Tracks) {
			return ""
		}
		t := m.queue.Tracks[i]
		label, sub = t.Name, t.Artist
		if i == m.queue.Index {
			label = "▸ " + label
		}
	} else {
		list := m.list(m.view)
		if i >= len(list) {
			return ""
		}
		s := list[i]
		label, sub = s.Name, strings.Join(s.Artists, " / ")
	}
	line := fmt.Sprintf("%-44s %s", clip(label, 44), dimStyle.Render(clip(sub, 28)))
	if selected {
		return activeStyle.Render("› " + line)
	}
	return "  " + line
}

func accountLine(st Status) string {
	if !st.Account.LoggedIn {
		return "未登录"
	}
	if st.Account.Nickname != "" && st.Account.UserID > 0 {
		return fmt.Sprintf("%s (%d)", st.Account.Nickname, st.Account.UserID)
	}
	if st.Account.Nickname != "" {
		return st.Account.Nickname
	}
	if st.Account.UserID > 0 {
		return fmt.Sprintf("uid %d", st.Account.UserID)
	}
	return "logged in"
}

// heart shows the like state of the current track; unknown is drawn as a
// hollow heart because "not liked" and "not checked" are different facts.
func heart(liked, known bool) string {
	if !known {
		return "♡"
	}
	if liked {
		return activeStyle.Render("♥")
	}
	return "♡"
}

func volumeBar(vol int) string {
	const width = 10
	filled := vol * width / 100
	return dimStyle.Render("[") + activeStyle.Render(strings.Repeat("█", filled)) +
		dimStyle.Render(strings.Repeat("░", width-filled)+"]")
}
