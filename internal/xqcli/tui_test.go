package xqcli

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/getan/golder-extras/internal/xqapi"
)

// TestFeedAppendDedupesByID pins the property infinite scroll depends on:
// overlapping pages must not repeat a row, and an empty page ends the feed
// instead of leaving it in a "load more" loop.
func TestFeedAppendDedupesByID(t *testing.T) {
	m := newTUI(t.Context(), State{})
	m.width = 80

	first := tea.Model(m)
	first, _ = m.Update(xqFeedPageMsg{page: xqapi.FeedPage{
		Statuses:  []xqapi.Status{{ID: 1, Text: "a"}, {ID: 2, Text: "b"}},
		NextMaxID: 2,
	}})
	m = first.(*TUI)
	if len(m.feed) != 2 || m.feedNext != 2 || m.feedDone {
		t.Fatalf("first page: feed=%d next=%d done=%v", len(m.feed), m.feedNext, m.feedDone)
	}

	second := tea.Model(m)
	second, _ = m.Update(xqFeedPageMsg{append: true, page: xqapi.FeedPage{
		Statuses:  []xqapi.Status{{ID: 2, Text: "b"}, {ID: 3, Text: "c"}},
		NextMaxID: 0,
	}})
	m = second.(*TUI)
	if len(m.feed) != 3 {
		t.Fatalf("overlap was not deduped: %d rows", len(m.feed))
	}
	if !m.feedDone {
		t.Fatal("a zero cursor must end the feed")
	}
}

// TestFeedOpenShowsFullText: the list truncates, the reader must not.
func TestFeedOpenShowsFullText(t *testing.T) {
	m := newTUI(t.Context(), State{})
	m.width, m.height = 40, 24
	long := strings.Repeat("长文内容", 60)
	m.feed = []xqapi.Status{{ID: 9, Text: long, UserName: "tester"}}
	m.view = viewFeed

	// Opening now kicks off a full-text fetch: the feed row is a provider
	// summary, so the reader shows it immediately and replaces it when the
	// page arrives. The reader must still render the entry's own text.
	if cmd := m.openCursor(); cmd == nil {
		t.Fatal("opening a post should start the full-text fetch")
	}
	if m.feedOpen == nil || m.feedOpen.Text != long {
		t.Fatal("enter did not open the full post")
	}
	view := m.View()
	if strings.Contains(view, clip(oneLine(long), 60)) && !strings.Contains(view, "共") {
		t.Fatalf("reader still shows the truncated list line:\n%s", view)
	}
	if !strings.Contains(view, "行") {
		t.Fatalf("reader has no scroll indicator:\n%s", view)
	}
}

// TestTrendChartNeedsTwoBars: one point is not a trend, and the chart must not
// divide by a zero span.
func TestTrendChartNeedsTwoBars(t *testing.T) {
	if got := trendChart(nil, 40, 8); !strings.Contains(got, "暂无走势") {
		t.Fatalf("empty chart = %q", got)
	}
	bars := []xqapi.Candle{{Close: 10}, {Close: 12}, {Close: 9}}
	got := trendChart(bars, 24, 6)
	if !strings.Contains(got, "10.00") || !strings.Contains(got, "12.00") {
		t.Fatalf("chart lost its range labels:\n%s", got)
	}
	if strings.Count(got, "\n") < 6 {
		t.Fatalf("chart is shorter than its height:\n%s", got)
	}
}

func TestWrapRunes(t *testing.T) {
	if got := wrapRunes("", 10); len(got) != 1 || got[0] != "" {
		t.Fatalf("empty wrap = %v", got)
	}
	got := wrapRunes("abcdef", 4)
	if strings.Join(got, "|") != "abcd|ef" {
		t.Fatalf("wrap = %v", got)
	}
}
