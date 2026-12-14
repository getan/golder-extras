package necli

import (
	"testing"

	"github.com/getan/golder-extras/internal/api"
	"github.com/getan/golder-extras/internal/player"

	tea "github.com/charmbracelet/bubbletea"
)

func queueTestTrack(name string, id int64) player.Track {
	return player.Track{ID: id, Name: name, Artist: "tester"}
}

func apiTestSong(n int) []api.Song {
	out := make([]api.Song, n)
	for i := range out {
		out[i] = api.Song{ID: int64(i + 1), Name: "song", Artists: []string{"tester"}}
	}
	return out
}

func TestKeyAction(t *testing.T) {
	tests := []struct {
		msg  tea.KeyMsg
		want Action
	}{
		{tea.KeyMsg{Type: tea.KeyCtrlC}, ActQuit},
		{tea.KeyMsg{Type: tea.KeyEsc}, ActEscape},
		{tea.KeyMsg{Type: tea.KeyTab}, ActTab},
		{tea.KeyMsg{Type: tea.KeyUp}, ActUp},
		{tea.KeyMsg{Type: tea.KeyDown}, ActDown},
		{tea.KeyMsg{Type: tea.KeyPgUp}, ActPageUp},
		{tea.KeyMsg{Type: tea.KeyPgDown}, ActPageDown},
		{tea.KeyMsg{Type: tea.KeyEnter}, ActSubmit},
		{tea.KeyMsg{Type: tea.KeySpace}, ActPause},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")}, ActQuit},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")}, ActDown},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")}, ActUp},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("g")}, ActFirst},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("G")}, ActLast},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")}, ActNext},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")}, ActPrev},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("+")}, ActVolUp},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("-")}, ActVolDown},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")}, ActSearch},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")}, ActHelp},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")}, ActRoamAgain},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("1")}, ActView1},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2")}, ActView2},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")}, ActView3},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("4")}, ActView4},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")}, ActNone},
	}
	for _, tt := range tests {
		if got := keyAction(tt.msg); got != tt.want {
			t.Errorf("keyAction(%q) = %v, want %v", tt.msg.String(), got, tt.want)
		}
	}
}

func TestLayoutHit(t *testing.T) {
	// Use the real layout rather than hand-written columns: the control bar is
	// measured from its rendered labels, and a hand-made layout is exactly how
	// the test and the UI drifted apart before.
	m := newTUI(nil, State{})
	m.width, m.height = 100, 30
	l := m.layout()
	tests := []struct {
		x, y int
		want clickTarget
	}{
		{0, 2, ClickTab},
		{10, 2, ClickTab},
		{30, 2, ClickTab},
		{40, 2, ClickNone},
		{0, 3, ClickSearchBox},
		{0, 4, ClickList},
		{l.prevStart, l.controlRow, ClickPrev},
		{l.prevStart + l.prevWidth - 1, l.controlRow, ClickPrev},
		{l.playStart, l.controlRow, ClickPlayPause},
		{l.playStart + l.playWidth - 1, l.controlRow, ClickPlayPause},
		{l.nextStart, l.controlRow, ClickNext},
		{l.repeatStart, l.controlRow, ClickRepeat},
		{l.volumeStart, l.controlRow, ClickVolumeBar},
		{l.volumeStart + l.volumeWidth - 1, l.controlRow, ClickVolumeBar},
		{l.heartStart, l.controlRow, ClickHeart},
		{l.prevStart + l.prevWidth + 1, l.controlRow, ClickNone},
		// One space past the bar, then the heart, then "− / +". The old +3
		// offset put the heart a cell right of its glyph, so clicks missed.
		{l.volDownStart, l.controlRow, ClickVolDown},
		{l.volUpStart, l.controlRow, ClickVolUp},
		// 换一批 sits after the volume steps and must be clickable end to end.
		{l.rerollStart, l.controlRow, ClickReroll},
		{l.rerollStart + l.rerollWidth - 1, l.controlRow, ClickReroll},
	}
	for _, tt := range tests {
		if got := l.hit(tt.x, tt.y); got != tt.want {
			t.Errorf("hit(%d,%d) = %v, want %v", tt.x, tt.y, got, tt.want)
		}
	}
}

func TestLyricLayoutAndIndex(t *testing.T) {
	m := newTUI(nil, State{})
	m.width, m.height = 80, 30
	m.lyricsFor = 1
	m.lyrics = []api.LyricLine{{Time: 0, Text: "a"}, {Time: 4, Text: "b"}, {Time: 8, Text: "c"}}
	l := m.layout()
	if l.tabsRow != 5 || l.searchRow != 6 || l.listTop != 7 {
		t.Fatalf("rows with lyrics: tabs=%d search=%d list=%d", l.tabsRow, l.searchRow, l.listTop)
	}
	if l.listTop+l.listHeight != l.controlRow {
		t.Fatalf("list ends at %d, control is %d", l.listTop+l.listHeight, l.controlRow)
	}
	// Assert the relationships the bar promises, not fixed columns: the labels
	// are measured from their rendered text, so absolute values move with the
	// words and the repeat mode.
	if !(l.prevStart < l.playStart && l.playStart < l.nextStart &&
		l.nextStart < l.repeatStart && l.repeatStart < l.volumeStart &&
		l.volumeStart < l.heartStart) {
		t.Fatalf("control order broken: prev=%d play=%d next=%d repeat=%d volume=%d heart=%d",
			l.prevStart, l.playStart, l.nextStart, l.repeatStart, l.volumeStart, l.heartStart)
	}
	for _, gap := range []struct{ end, next int }{
		{l.prevStart + l.prevWidth, l.playStart},
		{l.playStart + l.playWidth, l.nextStart},
		{l.nextStart + l.nextWidth, l.repeatStart},
		{l.repeatStart + l.repeatWidth, l.volumeStart},
	} {
		if gap.next-gap.end != 2 {
			t.Fatalf("buttons should have a 2-cell gap, got %d", gap.next-gap.end)
		}
	}
	if got := lyricIndex(m.lyrics, 5); got != 1 {
		t.Fatalf("lyricIndex(5) = %d, want 1", got)
	}
	if got := lyricIndex(m.lyrics, 0.5); got != 0 {
		t.Fatalf("lyricIndex(0.5) = %d, want 0", got)
	}
}

// TestViewSwitchKeepsCursorLocal checks that each tab keeps its own position
// semantics: switching starts at the top rather than carrying a row index that
// may not exist in the next list.
func TestViewSwitchKeepsCursorLocal(t *testing.T) {
	m := newTUI(nil, State{})
	m.liked = apiTestSong(10)
	m.roam = apiTestSong(3)
	m.cursor = 7
	m.setView(viewRoam)
	if m.view != viewRoam || m.cursor != 0 || m.offset != 0 {
		t.Fatalf("after switch: view=%d cursor=%d offset=%d", m.view, m.cursor, m.offset)
	}
	m.move(5)
	if m.cursor != 2 {
		t.Fatalf("cursor should clamp to the roam list length, got %d", m.cursor)
	}
}

func TestListGeometryLeavesRoomForChrome(t *testing.T) {
	m := newTUI(nil, State{})
	m.width, m.height = 80, 30
	l := m.layout()
	if l.listTop+l.listHeight != l.controlRow {
		t.Fatalf("list ends at %d but control bar is at %d", l.listTop+l.listHeight, l.controlRow)
	}
	if l.controlRow+1 != m.height-1 {
		t.Fatalf("control+help end at %d, height is %d", l.controlRow+1, m.height)
	}
}

func TestQueueJumpAndAt(t *testing.T) {
	q := NewQueue()
	if q.Jump(0) != nil || q.At(0) != nil {
		t.Fatal("empty queue should have no entry")
	}
	q.Replace([]player.Track{queueTestTrack("a", 1), queueTestTrack("b", 2)})
	if t2 := q.Jump(1); t2 == nil || t2.ID != 2 {
		t.Fatalf("Jump(1) = %+v", t2)
	}
	if idx, cur := q.Position(); idx != 1 || cur != 2 {
		t.Fatalf("position = %d,%d", idx, cur)
	}
	if q.Jump(5) != nil {
		t.Fatal("out of range jump should be nil")
	}
}
