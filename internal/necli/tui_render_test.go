package necli

import (
	"strings"
	"testing"

	"github.com/getan/golder-extras/internal/api"
	"github.com/getan/golder-extras/internal/player"
)

// TestViewShowsLyrics pins the render path: given lines and a position, the
// three-line panel must appear in the frame.
func TestViewShowsLyrics(t *testing.T) {
	m := newTUI(nil, State{})
	m.width, m.height = 80, 30
	m.status.Position = 5
	m.lyricsFor = 1
	m.lyrics = []api.LyricLine{
		{Time: 0, Text: "first"},
		{Time: 4, Text: "second"},
		{Time: 8, Text: "third"},
	}
	view := m.View()
	for _, want := range []string{"first", "second", "third"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view is missing lyric %q:\n%s", want, view)
		}
	}
}

// TestControlLabelsFollowState pins the transport bar's spelling against the
// player state. The bug this guards was a state store that kept "stopped"
// after a replace-play, so the bar said "▶ 播放" while audio was playing.
func TestControlLabelsFollowState(t *testing.T) {
	m := newTUI(nil, State{})
	for _, tc := range []struct {
		state player.State
		want  string
	}{
		{player.StatePlaying, "⏸ 暂停"},
		{player.StatePaused, "▶ 继续"},
		{player.StateStopped, "▶ 播放"},
		{player.StateIdle, "▶ 播放"},
	} {
		m.status.State = tc.state
		if _, play, _, _ := m.controlLabels(); play != tc.want {
			t.Fatalf("state %v: button = %q, want %q", tc.state, play, tc.want)
		}
	}
	// The header leads with the app name, so the frame names its program.
	m.width, m.height = 80, 30
	if view := m.View(); !strings.HasPrefix(view, "云音乐") {
		t.Fatalf("first line does not lead with the app name:\n%s", view)
	}
}

// TestViewMarksPlayingRow checks the marker follows the player's track id, not
// the cursor or the queue index: the reported confusion was a cursor that
// looked like a playback marker but never moved.
func TestViewMarksPlayingRow(t *testing.T) {
	m := newTUI(nil, State{})
	m.width, m.height = 80, 24
	m.liked = []api.Song{
		{ID: 1, Name: "first", Artists: []string{"a"}},
		{ID: 2, Name: "second", Artists: []string{"b"}},
	}
	m.status.Track = player.Track{ID: 2, Name: "second"}
	m.view = viewLiked
	view := m.View()
	if !strings.Contains(view, "♪ second") {
		t.Fatalf("playing row is not marked:\n%s", view)
	}
	if strings.Contains(view, "♪ first") {
		t.Fatalf("non-playing row was marked:\n%s", view)
	}
	m.status.Track = player.Track{ID: 1, Name: "first"}
	if !strings.Contains(m.View(), "♪ first") {
		t.Fatalf("marker did not move with the player:\n%s", m.View())
	}
}

// The playing row must be more than a small glyph: bold and coloured so it
// stands out from the dim artist column and the plain rows.
func TestPlayingStyleIsBoldAndColoured(t *testing.T) {
	if !playingStyle.GetBold() {
		t.Fatal("playing row style is not bold")
	}
	if playingStyle.GetForeground() == nil {
		t.Fatal("playing row style has no foreground colour")
	}
}
