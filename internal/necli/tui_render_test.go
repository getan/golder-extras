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
