package necli

import (
	"context"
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
	lyrics        []api.LyricLine
	lyricsFor     int64
	lyricsDone    bool
	repeat        RepeatMode
	message       string
	err           error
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

type lyricsMsg struct {
	id    int64
	lines []api.LyricLine
	er    error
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

// rerollMsg is the answer to 换一批. It carries the new status so the control
// bar reflects the freshly started song without waiting for the next tick.
type rerollMsg struct {
	st Status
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

// rerollRoam asks the daemon for a different batch. The daemon replaces the
// queue and starts the first song, so the list must be reloaded afterwards:
// showing the old batch would contradict what is playing.
func (m *TUI) rerollRoam() tea.Cmd {
	m.message = "正在换一批…"
	return func() tea.Msg {
		var st Status
		err := CallOnce(m.ctx, m.state, "roam_reroll", nil, &st)
		return rerollMsg{st: st, er: err}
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

// fetchLyrics loads the timed lines for one track. The panel is driven by the
// player position, so the lines are fetched once per track, not per tick.
func (m *TUI) fetchLyrics(id int64) tea.Cmd {
	return func() tea.Msg {
		var lines []api.LyricLine
		err := CallOnce(m.ctx, m.state, "lyrics", idParams{ID: id}, &lines)
		return lyricsMsg{id: id, lines: lines, er: err}
	}
}

// lyricRows is the height of the always-on lyric panel: previous, current and
// next line. No lyrics means no panel, so the list keeps its full height.
func (m *TUI) lyricRows() int {
	// The panel keeps its slot while a track is loading or has no lyrics, so
	// the list does not jump between frames; it is simply empty.
	if m.lyricsFor > 0 {
		return 3
	}
	return 0
}

// lyricIndex is the line playing at pos.
func lyricIndex(lines []api.LyricLine, pos float64) int {
	idx := 0
	for i, l := range lines {
		if l.Time <= pos {
			idx = i
		} else {
			break
		}
	}
	return idx
}

// toggleLike flips the playing track's liked state in one action. The person's
// click or key press is the confirmation, so the ticket is requested and
// consumed inside this one command; an agent over MCP still cannot do that,
// because the MCP tool only ever gets the ticket step.
func (m *TUI) toggleLike() tea.Cmd {
	id := m.status.Track.ID
	if id == 0 {
		m.message = "没有在播放的歌曲"
		return nil
	}
	// A like is a write against the account. Without a session the request
	// fails server-side and the click looks broken, so say what is missing.
	if !m.status.Account.LoggedIn {
		m.message = "未登录：运行 golder-netease up 扫码登录后才能喜欢"
		return nil
	}
	want := !(m.likedKnown && m.likedNow)
	return func() tea.Msg {
		var conf Confirmation
		if err := CallOnce(m.ctx, m.state, "like",
			likeParams{SongID: id, Liked: &want}, &conf); err != nil {
			return likeDoneMsg{er: err}
		}
		if conf.ID == "" {
			return likeDoneMsg{liked: want}
		}
		var ok map[string]bool
		if err := CallOnce(m.ctx, m.state, "confirm",
			confirmParams{ID: conf.ID, Approve: true}, &ok); err != nil {
			return likeDoneMsg{er: err}
		}
		var res map[string]any
		if err := CallOnce(m.ctx, m.state, "like",
			likeParams{SongID: id, ConfirmID: conf.ID, Liked: &want}, &res); err != nil {
			return likeDoneMsg{er: err}
		}
		return likeDoneMsg{liked: want}
	}
}

type likeDoneMsg struct {
	liked bool
	er    error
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
	// Roam is personal FM: the daemon should fetch another batch at the end
	// instead of looping the handful of songs one call returns.
	return m.call("play_list", playListParams{Tracks: items, Start: i,
		StartID: list[i].ID, Endless: m.view == viewRoam})
}

func (m *TUI) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case statusMsg:
		m.status.Backend, m.status.Track = msg.st.Backend, msg.st.Track
		m.status.State, m.status.Volume = msg.st.State, msg.st.Volume
		m.status.Position = msg.st.Position
		if msg.st.Repeat != "" {
			m.repeat = msg.st.Repeat
		}
		m.status.Queue = msg.st.Queue
		m.err = msg.er
		if id := msg.st.Track.ID; id != m.lyricsFor {
			m.lyricsFor, m.lyrics = id, nil
			m.lyricsDone = false
			if id > 0 {
				return m, m.fetchLyrics(id)
			}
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
		m.growRoamFromQueue()
		return m, nil
	case rerollMsg:
		if msg.er != nil {
			m.err, m.message = msg.er, ""
			return m, nil
		}
		m.err = nil
		m.status = msg.st
		// The daemon replaced the queue and started a new song; reload the
		// list so the tab shows the batch that is actually playing.
		m.roam, m.roamLoaded = nil, false
		m.cursor, m.offset = 0, 0
		return m, tea.Batch(m.refreshStatus(), m.refreshQueue(), m.loadList(viewRoam))
	case lyricsMsg:
		if msg.id == m.lyricsFor {
			if msg.er == nil {
				m.lyrics = msg.lines
			} else {
				m.lyrics = nil
			}
			m.lyricsDone = true
		}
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
	case likeDoneMsg:
		if msg.er != nil {
			m.err = msg.er
			return m, nil
		}
		m.likedNow, m.likedKnown = msg.liked, true
		if msg.liked {
			m.message = "已喜欢"
		} else {
			m.message = "已取消喜欢"
		}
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
		// r on the roam tab discards this batch and starts a different one;
		// elsewhere it does nothing.
		if m.view == viewRoam {
			return m, m.rerollRoam()
		}
	case ActLike:
		return m, m.toggleLike()
	case ActRepeat:
		m.repeat = m.repeat.next()
		return m, m.setRepeat(m.repeat)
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
		// Enter on the row that is already playing is a pause toggle, which is
		// what a person expects from a second Enter; a different row still
		// starts that row.
		if m.status.Track.ID != 0 && m.currentRowID() == m.status.Track.ID {
			return m, m.togglePlay()
		}
		if cmd := m.play(m.cursor); cmd != nil {
			return m, cmd
		}
	case ActPause:
		return m, m.togglePlay()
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

// growRoamFromQueue keeps the 漫游 tab showing what will actually play. The
// daemon appends a fresh PersonalFM batch when the queue reaches its end; the
// list follows, so scrolling down reveals those songs instead of a list that
// ends while music keeps coming.
func (m *TUI) growRoamFromQueue() {
	if len(m.roam) == 0 || len(m.queue.Tracks) <= len(m.roam) {
		return
	}
	known := make(map[int64]bool, len(m.roam))
	for _, s := range m.roam {
		known[s.ID] = true
	}
	for _, t := range m.queue.Tracks {
		if t.ID == 0 || known[t.ID] {
			continue
		}
		known[t.ID] = true
		artist := t.Artist
		var artists []string
		if artist != "" {
			artists = strings.Split(artist, " / ")
		}
		m.roam = append(m.roam, api.Song{ID: t.ID, Name: t.Name, Artists: artists})
	}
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
		return m, m.togglePlay()
	case ClickNext:
		return m, m.call("next", nil)
	case ClickPrev:
		return m, m.call("prev", nil)
	case ClickVolumeBar:
		// volumeBar renders a bracket plus 10 cells; the hit box starts at the
		// bracket, so a click on "[" is already 0% and one past the bar is not
		// inside it.
		frac := (msg.X - l.volumeStart) * 100 / max(1, l.volumeWidth-2)
		return m, m.call("volume", volumeParams{Percent: clampVolume(frac)})
	case ClickHeart:
		return m, m.toggleLike()
	case ClickVolDown:
		return m, m.call("volume", volumeParams{Percent: clampVolume(m.status.Volume - 5)})
	case ClickVolUp:
		return m, m.call("volume", volumeParams{Percent: clampVolume(m.status.Volume + 5)})
	case ClickReroll:
		return m, m.rerollRoam()
	case ClickRepeat:
		m.repeat = m.repeat.next()
		return m, m.setRepeat(m.repeat)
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
	h := m.height - 6 - m.lyricRows()
	if h < 3 {
		h = 3
	}
	return h
}

// playing is the local truth: the player state arrives every tick.
func (m *TUI) playing() bool { return m.status.State == player.StatePlaying }

// paused is the only state where "resume" is the meaningful action; idle and
// stopped need a track, which the list click provides.
func (m *TUI) paused() bool { return m.status.State == player.StatePaused }

// togglePlay is the one action behind the space bar and the play button:
// playing pauses, paused resumes, and idle starts the selected row (or the
// queue head) so the button always does something useful.
func (m *TUI) togglePlay() tea.Cmd {
	switch {
	case m.playing():
		return m.call("pause", nil)
	case m.paused():
		return m.call("resume", nil)
	}
	if m.len() > 0 {
		return m.play(m.cursor)
	}
	return nil
}

// setRepeat persists the mode through the daemon, which owns the file and the
// auto-advance decision.
func (m *TUI) setRepeat(mode RepeatMode) tea.Cmd {
	return func() tea.Msg {
		var res map[string]string
		err := CallOnce(m.ctx, m.state, "repeat", repeatParams{Mode: string(mode)}, &res)
		return actionMsg{er: err}
	}
}

func (m *TUI) layout() layout {
	// Geometry comes from the same strings View renders, measured with the
	// same width function: glyph widths (⏮, 🔁, CJK) differ between terminals,
	// and a hard-coded column was exactly why buttons and the volume bar had
	// dead or shifted hit boxes.
	prev, play, next, repeat := m.controlLabels()
	l := layout{width: m.width, height: m.height, volumeWidth: 12, heartStart: 0}
	x := 0
	l.prevStart, l.prevWidth = x, lipgloss.Width(prev)
	x += l.prevWidth + 2
	l.playStart, l.playWidth = x, lipgloss.Width(play)
	x += l.playWidth + 2
	l.nextStart, l.nextWidth = x, lipgloss.Width(next)
	x += l.nextWidth + 2
	l.repeatStart, l.repeatWidth = x, lipgloss.Width(repeat)
	x += l.repeatWidth + 2
	l.volumeStart = x
	x += l.volumeWidth + 2
	// The heart and the − / + control are measured from the same strings View
	// renders, separated by the same two spaces. The old +3 put the heart one
	// cell right of where it was drawn, so every click missed it.
	l.heartStart, l.heartWidth = x, 1
	x += l.heartWidth + 2
	// "− / +" is rendered as one dim label; the − and + halves are separate
	// hit boxes inside it, so both the string and the geometry come from here.
	step := volumeStepLabel()
	l.volDownStart, l.volDownWidth = x, lipgloss.Width("−")
	l.volUpStart = x + lipgloss.Width(step) - lipgloss.Width("+")
	l.volUpWidth = lipgloss.Width("+")
	// 换一批 sits after the volume steps, measured the same way as every other
	// control so its hit box cannot drift off the glyphs.
	x += lipgloss.Width(step) + 2
	l.rerollStart, l.rerollWidth = x, lipgloss.Width(rerollLabel)
	rows := m.lyricRows()
	l.tabsRow = 2 + rows
	l.searchRow = l.tabsRow + 1
	l.listTop = l.searchRow + 1
	l.listHeight = m.listHeight()
	l.controlRow = l.listTop + l.listHeight
	return l
}

// controlLabels is the one definition of the transport bar text. View renders
// exactly these strings and layout measures exactly these strings, so a click
// lands on what the person sees.
func (m *TUI) controlLabels() (prev, play, next, repeat string) {
	play = "▶ 播放"
	switch {
	case m.playing():
		play = "⏸ 暂停"
	case m.paused():
		play = "▶ 继续"
	}
	icon := "🔁"
	switch m.repeat {
	case RepeatOne:
		icon = "🔂"
	case RepeatShuffle:
		icon = "🔀"
	}
	return "⏮ 上一首", play, "⏭ 下一首", icon + " " + m.repeat.label()
}

// currentRowID is the track the cursor points at in the active view, or 0.
// Enter uses it to tell "the row that is already playing" from "a new row".
func (m *TUI) currentRowID() int64 {
	if m.view == viewQueue {
		if m.cursor < 0 || m.cursor >= len(m.queue.Tracks) {
			return 0
		}
		return m.queue.Tracks[m.cursor].ID
	}
	list := m.list(m.view)
	if m.cursor < 0 || m.cursor >= len(list) {
		return 0
	}
	return list[m.cursor].ID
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
	titleStyle   = lipgloss.NewStyle().Bold(true)
	activeStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205"))
	playingStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("214"))
	dimStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	errStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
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
	// The app name leads every frame, the same way golder-xueqiu leads with
	// 雪球: without it the first line is a track title, and a person looking at
	// a terminal cannot tell which program they are in.
	fmt.Fprintf(&b, "%s %s  %s  %s\n", titleStyle.Render("云音乐"), dimStyle.Render("v"+Version), np, dimStyle.Render(state))
	fmt.Fprintf(&b, "%s\n", dimStyle.Render(fmt.Sprintf(
		"%s · 音量 %d%% · 队列 %d · %s %s · 喜欢 %d · 漫游 %d",
		m.status.Backend, m.status.Volume, len(m.queue.Tracks), accountLine(m.status),
		heart(m.likedNow, m.likedKnown), len(m.liked), len(m.roam))))

	// Lyric panel: previous / current / next line, driven by the player
	// position. It appears by itself once lines are known and hides when a
	// track has none, so the list keeps its full height otherwise.
	if m.lyricRows() > 0 {
		if len(m.lyrics) == 0 {
			placeholder := "♪ 纯音乐 / 暂无歌词"
			if !m.lyricsDone {
				placeholder = "♪ 歌词加载中…"
			}
			fmt.Fprintf(&b, "%s\n\n\n", dimStyle.Render(placeholder))
		} else {
			idx := lyricIndex(m.lyrics, m.status.Position)
			line := func(i int) string {
				if i < 0 || i >= len(m.lyrics) {
					return ""
				}
				return clip(m.lyrics[i].Text, max(10, m.width-6))
			}
			fmt.Fprintf(&b, "%s\n", dimStyle.Render(line(idx-1)))
			fmt.Fprintf(&b, "%s\n", activeStyle.Render(line(idx)))
			fmt.Fprintf(&b, "%s\n", dimStyle.Render(line(idx+1)))
		}
	}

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

	prevLabel, playLabel, nextLabel, repeatLabel := m.controlLabels()
	// The clickable − / + label is one visible string, rendered from here and
	// measured by layout(), so the two can never drift apart again.
	fmt.Fprintf(&b, "%s  %s  %s  %s  %s  %s  %s\n",
		dimStyle.Render(prevLabel),
		activeStyle.Render(playLabel),
		dimStyle.Render(nextLabel),
		activeStyle.Render(repeatLabel),
		volumeBar(m.status.Volume),
		heart(m.likedNow, m.likedKnown),
		dimStyle.Render(volumeStepLabel()+"  "+rerollLabel))

	msg := "1-4/tab 切换 · j/k 移动 · enter 播放 · space 播放/暂停 · n/p 切歌 · m 循环模式 · l/点♥ 喜欢 · r 换一批 · / 搜索 · q 退出并停止"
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
	playing := false
	// The playing marker is the track id from the player, not the cursor and
	// not the queue index: it must move by itself when playback advances, in
	// every view (liked/roam/search/queue).
	playingID := m.status.Track.ID
	if m.view == viewQueue {
		if i >= len(m.queue.Tracks) {
			return ""
		}
		t := m.queue.Tracks[i]
		label, sub = t.Name, t.Artist
		playing = playingID != 0 && t.ID == playingID
	} else {
		list := m.list(m.view)
		if i >= len(list) {
			return ""
		}
		s := list[i]
		label, sub = s.Name, strings.Join(s.Artists, " / ")
		playing = playingID != 0 && s.ID == playingID
	}
	line := fmt.Sprintf("%-44s %s", clip(label, 44), dimStyle.Render(clip(sub, 28)))
	switch {
	case playing:
		return playingStyle.Render("♪ " + line)
	case selected:
		return activeStyle.Render("› " + line)
	default:
		return "  " + line
	}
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

// volumeStepLabel is the clickable "− / +" control. View renders exactly this
// string and layout measures exactly this string, so the two halves cannot
// drift off their hit boxes.
func volumeStepLabel() string { return "− / +" }

// rerollLabel is the explicit "换一批" control. Like the volume label, View
// renders this exact string and layout measures it, so a click lands on what
// the person sees.
const rerollLabel = "⟳ 换一批"
