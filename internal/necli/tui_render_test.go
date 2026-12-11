package necli

import (
	"strings"
	"testing"

	"github.com/getan/golder-extras/internal/api"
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
