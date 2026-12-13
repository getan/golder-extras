package xqapi

import "testing"

// TestParseFeedSource accepts both the English ids an agent sends and the
// Chinese labels the web page shows.
func TestParseFeedSource(t *testing.T) {
	for in, want := range map[string]FeedSource{
		"following": SourceFollowing,
		"hot":       SourceHot,
		"live":      SourceLive,
		"etf":       SourceETF,
		"关注":        SourceFollowing,
		"热门":        SourceHot,
		"7x24":      SourceLive,
		"资讯":        SourceNews,
		"达人":        SourceInvestor,
		"":          SourceHot,
	} {
		got, err := ParseFeedSource(in)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if got != want {
			t.Fatalf("%q = %q, want %q", in, got, want)
		}
	}
	if _, err := ParseFeedSource("nope"); err == nil {
		t.Fatal("an unknown source should fail")
	}
}

// TestFeedSourceLabels: the submenu shows exactly these, in this order.
func TestFeedSourceLabels(t *testing.T) {
	want := []string{"关注", "热门", "7x24", "资讯", "视频", "基金", "达人", "ETF"}
	if len(FeedSources) != len(want) {
		t.Fatalf("%d sources, want %d", len(FeedSources), len(want))
	}
	for i, s := range FeedSources {
		if s.Label() != want[i] {
			t.Fatalf("source %d = %q, want %q", i, s.Label(), want[i])
		}
	}
	if !SourceFollowing.NeedsLogin() || SourceHot.NeedsLogin() {
		t.Fatal("only 关注 should require login")
	}
}
