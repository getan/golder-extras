package bapi

import "testing"

func TestParseClock(t *testing.T) {
	cases := map[string]int{
		"0:05":    5,
		"12:34":   754,
		"1:02:03": 3723,
		"":        0,
		"bad":     0,
		" 3:07 ":  187,
	}
	for in, want := range cases {
		if got := parseClock(in); got != want {
			t.Errorf("parseClock(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	cases := map[int]string{
		5:    "0:05",
		754:  "12:34",
		3723: "1:02:03",
		0:    "0:00",
		-4:   "0:00",
	}
	for in, want := range cases {
		if got := FormatDuration(in); got != want {
			t.Errorf("FormatDuration(%d) = %q, want %q", in, got, want)
		}
	}
}

// TestCleanText: the API embeds <em> highlight tags in search titles and
// entities in descriptions; a terminal must see neither.
func TestCleanText(t *testing.T) {
	in := `《<em class="keyword">原神</em>》角色 &amp; 预告`
	got := CleanText(in)
	if got != "《原神》角色 & 预告" {
		t.Fatalf("CleanText = %q", got)
	}
}

// TestFormatAgoUnparseable: zero is empty, and a future timestamp must not
// produce a negative "ago".
func TestFormatAgo(t *testing.T) {
	if got := FormatAgo(0); got != "" {
		t.Fatalf("zero = %q", got)
	}
	if got := FormatAgo(1); got == "刚刚" || got == "" {
		t.Fatalf("epoch = %q", got)
	}
}
