package bcli

import (
	"context"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/getan/golder-extras/internal/bapi"
)

// TestFirstListDoesNotPanic is the regression for the crash `up` hit.
//
// The model was built as a bare &TUI{} literal, so items stayed nil. The first
// listMsg indexed items[0] on an empty slice and panicked before the first
// frame was drawn — which looked like "up is broken" while the line UI worked
// (it never touches items).
func TestFirstListDoesNotPanic(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.Update(listMsg{view: viewPopular, got: []bapi.Video{{ID: "BV1"}}})
	if len(m.items[viewPopular]) != 1 {
		t.Fatalf("popular rows = %d, want 1", len(m.items[viewPopular]))
	}
}

// TestListOnUnknownViewIsIgnored: a view beyond viewCount must be dropped, not
// used as an index.
func TestListOnUnknownViewIsIgnored(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.Update(listMsg{view: viewCount + 3, got: []bapi.Video{{ID: "BV1"}}})
	if m.msg == "" && len(m.items[viewPopular]) != 0 {
		t.Fatal("unknown view wrote rows")
	}
}

// TestTabSearchEnterDoesNotPanic drives the sequence a person actually typed:
// tab into 搜索, enter with an empty query (no command), then tab again.
func TestTabSearchEnterDoesNotPanic(t *testing.T) {
	m := newTUI(context.Background(), State{})
	for _, k := range []tea.KeyMsg{
		{Type: tea.KeyTab},
		{Type: tea.KeyEnter},
		{Type: tea.KeyTab},
	} {
		m.Update(k)
	}
}

// TestBareModelStillSurvivesAList: even if a future caller builds the struct
// directly, setItems must grow the slice rather than panic.
func TestBareModelStillSurvivesAList(t *testing.T) {
	m := &TUI{}
	m.Update(listMsg{view: viewSearch, got: []bapi.Video{{ID: "BV2"}}})
	if len(m.items[viewSearch]) != 1 {
		t.Fatalf("search rows = %d, want 1", len(m.items[viewSearch]))
	}
}
