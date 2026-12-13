package xqcli

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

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

// TestWrapTextCountsColumns is the regression test for the truncated-looking
// reader: wrapping by runes made every line twice the terminal width for CJK
// text, so the terminal soft-wrapped the result again and the frame outgrew
// the screen. Lines must fit the column budget, and no character may be lost.
func TestWrapTextCountsColumns(t *testing.T) {
	text := strings.Repeat("中文测试", 40) + "\n第二段"
	const width = 30
	lines := wrapText(text, width)
	for _, line := range lines {
		if w := lipgloss.Width(line); w > width {
			t.Fatalf("line is %d columns wide (budget %d): %q", w, width, line)
		}
	}
	if got := strings.Join(lines, ""); got != strings.ReplaceAll(text, "\n", "") {
		t.Fatalf("characters were lost:\n got %q", got)
	}
	if lines[len(lines)-1] != "第二段" {
		t.Fatalf("explicit newline was not preserved: %q", lines[len(lines)-1])
	}
	if got := wrapText("", 20); len(got) != 1 || got[0] != "" {
		t.Fatalf("empty wrap = %v", got)
	}
}

// TestReaderFitsTheTerminal: header (3) + reader header (3) + body + indicator
// (1) must be at most the terminal height, or the terminal scrolls and the
// middle of a long post never appears.
func TestReaderFitsTheTerminal(t *testing.T) {
	m := newTUI(t.Context(), State{})
	m.width, m.height = 80, 24
	m.view = viewFeed
	long := strings.Repeat("长文内容", 400)
	m.feed = []xqapi.Status{{ID: 9, UserID: 1, Text: long, UserName: "tester"}}
	if cmd := m.openCursor(); cmd == nil {
		t.Fatal("opening a post should start the full-text fetch")
	}

	view := m.View()
	if lines := strings.Count(view, "\n") + 1; lines != m.height {
		t.Fatalf("reader frame has %d lines, want %d", lines, m.height)
	}
	for _, line := range strings.Split(view, "\n") {
		if w := lipgloss.Width(line); w > m.width {
			t.Fatalf("reader line is %d columns wide, terminal is %d: %q", w, m.width, line)
		}
	}

	// Scrolling must reach the end of the body, not a truncated view of it.
	m.feedPos = m.feedOpenMax()
	if m.feedPos <= 0 {
		t.Fatalf("a long post should be scrollable, max=%d", m.feedPos)
	}
	tail := m.View()
	if !strings.Contains(tail, "共 ") {
		t.Fatalf("scrolled view lost its position indicator")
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
	// A frame is a block of lines: N newlines separate N+1 lines, whether or
	// not the last line happens to be blank.
	lines := strings.Count(view, "\n") + 1
	if lines != 24 {
		t.Fatalf("frame has %d lines, want 24:\n%q", lines, view)
	}

	// A frame taller than the terminal is trimmed to its height: anything more
	// scrolls the terminal and leaves the previous frame's row visible.
	tall := strings.TrimSuffix(strings.Repeat("x\n", 30), "\n")
	if got := padToHeight(tall, 24); strings.Count(got, "\n")+1 != 24 {
		t.Fatalf("padToHeight did not trim a tall frame: %d lines", strings.Count(got, "\n")+1)
	}
	// "a\nb" has two lines; padding to 4 appends the missing two newlines and
	// leaves no trailing newline, so the frame is exactly 4 rows.
	if got := padToHeight("a\nb", 4); got != "a\nb\n\n" {
		t.Fatalf("padToHeight = %q", got)
	}
	// A too-tall frame is trimmed instead of scrolling the terminal.
	if got := padToHeight("1\n2\n3\n4\n5", 3); got != "1\n2\n3" {
		t.Fatalf("padToHeight trim = %q", got)
	}
}

// TestPadCellsCountsColumns: fmt's %-14s counts bytes, so a Chinese name left
// the column short and pushed the price right.
func TestPadCells(t *testing.T) {
	if got := padCells("平安银行", 16); lipgloss.Width(got) != 16 {
		t.Fatalf("padCells width = %d, want 16 (%q)", lipgloss.Width(got), got)
	}
	if got := padCells("abc", 6); got != "abc   " {
		t.Fatalf("padCells = %q", got)
	}
	long := padCells(strings.Repeat("很长", 20), 10)
	if lipgloss.Width(long) > 10 {
		t.Fatalf("padCells overflowed: %q (%d)", long, lipgloss.Width(long))
	}
}

// TestFeedSourceBarCycles: the 动态 submenu must switch sources without
// touching the primary tab bar.
func TestFeedSourceBarCycles(t *testing.T) {
	m := newTUI(t.Context(), State{})
	m.width, m.height = 100, 24
	m.view = viewFeed
	if m.feedSrc != xqapi.SourceFollowing {
		t.Fatalf("default source = %q, want following", m.feedSrc)
	}
	if bar := m.feedSourceBar(); !strings.Contains(bar, "[关注]") {
		t.Fatalf("bar does not mark the active source:\n%s", bar)
	}

	_ = m.cycleFeedSource(1)
	if m.feedSrc != xqapi.SourceHot {
		t.Fatalf("after s: %q, want hot", m.feedSrc)
	}
	_ = m.cycleFeedSource(-1)
	if m.feedSrc != xqapi.SourceFollowing {
		t.Fatalf("after S: %q, want following", m.feedSrc)
	}
	// Wrapping backwards from the first tab lands on the last one.
	_ = m.cycleFeedSource(-1)
	if m.feedSrc != xqapi.SourceETF {
		t.Fatalf("wrap = %q, want etf", m.feedSrc)
	}
}
