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

// TestCubeListRendersEveryRow is a regression test: the tab used to call the
// detail renderer unconditionally, which returned an empty string for the list
// view, so 组合 showed nothing until a cube was opened (and then only one).
func TestCubeListRendersEveryRow(t *testing.T) {
	m := newTUI(t.Context(), State{})
	m.width, m.height = 100, 30
	m.view = viewCube
	m.hotCubes = []xqapi.HotCube{
		{Symbol: "ZH1", Name: "甲", MonthlyGain: 1.5, TotalGain: 10, Followers: 3},
		{Symbol: "ZH2", Name: "乙", MonthlyGain: 2.5, TotalGain: 20, Followers: 4},
		{Symbol: "ZH3", Name: "丙", MonthlyGain: 3.5, TotalGain: 30, Followers: 5},
	}
	view := m.View()
	for _, want := range []string{"ZH1", "ZH2", "ZH3"} {
		if !strings.Contains(view, want) {
			t.Fatalf("cube list omitted %s:\n%s", want, view)
		}
	}

	// Opening one switches to the detail, which must not contain the other rows.
	m.cube = &xqapi.Cube{Symbol: "ZH2", Name: "乙", NetValue: 1.2}
	detail := m.View()
	if strings.Contains(detail, "ZH1") || !strings.Contains(detail, "ZH2") {
		t.Fatalf("detail rendering is wrong:\n%s", detail)
	}
}

// TestFramesArePaddedToTerminalHeight is a regression test for the stale row
// under 搜索: Bubble Tea repaints only the cells a frame covers, so a short
// frame after a tall one left the old row visible at the bottom.
func TestFramesArePaddedToTerminalHeight(t *testing.T) {
	m := newTUI(t.Context(), State{})
	m.width, m.height = 100, 24
	m.view = viewSearch

	view := m.View()
	lines := strings.Count(view, "\n")
	if !strings.HasSuffix(view, "\n") {
		lines++
	}
	if lines != 24 {
		t.Fatalf("frame has %d lines, want 24:\n%q", lines, view)
	}

	// A frame already taller than the terminal is left alone.
	tall := strings.Repeat("x\n", 30)
	if got := padToHeight(tall, 24); got != tall {
		t.Fatalf("padToHeight truncated a tall frame")
	}
	// "a\nb" has two lines; padding to 4 appends the missing two newlines.
	if got := padToHeight("a\nb", 4); got != "a\nb\n\n\n" {
		t.Fatalf("padToHeight = %q", got)
	}
}
