package api

import "testing"

func TestParseLRC(t *testing.T) {
	doc := `[ti:Test]
[ar:Nobody]
[00:01.00]first line
[00:03.50]second line
[00:03.50][00:10.25]chorus
[00:20.125]late line
[00:30.00]
`
	lines := parseLRC(doc)
	want := []LyricLine{
		{1.00, "first line"},
		{3.50, "second line"},
		{3.50, "chorus"},
		{10.25, "chorus"},
		{20.125, "late line"},
	}
	if len(lines) != len(want) {
		t.Fatalf("got %d lines, want %d: %+v", len(lines), len(want), lines)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("line %d = %+v, want %+v", i, lines[i], want[i])
		}
	}
}

func TestLineAt(t *testing.T) {
	lines := []LyricLine{{1, "a"}, {3, "b"}, {5, "c"}}
	tests := []struct {
		pos  float64
		want int
	}{
		{0, -1},
		{1, 0},
		{2.9, 0},
		{3, 1},
		{6, 2},
	}
	for _, tt := range tests {
		if got := lineAt(lines, tt.pos); got != tt.want {
			t.Errorf("lineAt(%v) = %d, want %d", tt.pos, got, tt.want)
		}
	}
}
