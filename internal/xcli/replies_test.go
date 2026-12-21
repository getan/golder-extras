package xcli

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDecodeRepliesFiltersRootDeduplicatesAndFallsBackURL(t *testing.T) {
	raw := json.RawMessage(`[
		{"id":"111","author":"一只桌子","handle":"D_uoduo","text":"“只有”","url":"https://x.com/D_uoduo/status/111","time_text":"2h"},
		{"id":"root","author":"Root","handle":"XPulsel","text":"root post","url":"https://x.com/XPulsel/status/root"},
		{"id":"111","author":"Duplicate","handle":"dup","text":"duplicate","url":"https://x.com/dup/status/111","time_text":"2h"},
		{"id":"222","author":"X Pulse","handle":"XPulsel","text":"😂","url":"","time_text":"1h"},
		{"id":"ad","author":"Interactive Brokers","handle":"IBKR","text":"Learn more","url":"https://x.com/IBKR/status/ad","time_text":""}
	]`)
	got, err := decodeReplies(raw, "root", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d replies, want 2: %+v", len(got), got)
	}
	first := got[0]
	if first.ID != "111" || first.Author != "一只桌子" || first.Handle != "D_uoduo" ||
		first.Text != "“只有”" || first.TimeText != "2h" || first.URL != "https://x.com/D_uoduo/status/111" {
		t.Fatalf("first reply = %+v", first)
	}
	second := got[1]
	if second.ID != "222" || second.URL != "https://x.com/i/web/status/222" {
		t.Fatalf("fallback URL reply = %+v", second)
	}
}

func TestDecodeRepliesRespectsLimit(t *testing.T) {
	raw := json.RawMessage(`[
		{"id":"1","author":"A","text":"one","url":"https://x.com/a/status/1","time_text":"1h"},
		{"id":"2","author":"B","text":"two","url":"https://x.com/b/status/2","time_text":"1h"}
	]`)
	got, err := decodeReplies(raw, "root", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "1" {
		t.Fatalf("limit result = %+v", got)
	}
}

func TestDecodeRepliesEmptyAndInvalid(t *testing.T) {
	got, err := decodeReplies(json.RawMessage(`[]`), "root", 20)
	if err != nil || len(got) != 0 || got == nil {
		t.Fatalf("empty result = %#v, err %v", got, err)
	}
	if _, err := decodeReplies(json.RawMessage(`not-json`), "root", 20); err == nil {
		t.Fatal("invalid JSON must return an error")
	}
}

func TestRepliesTargetIDsForOwnAndOtherPosts(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"https://x.com/getanhappy/status/2134876721161937081", "2134876721161937081"},
		{"https://x.com/getanhappy/status/2134876721161937081?s=20", "2134876721161937081"},
		{"https://x.com/MaximLevoshin/status/2134111191274328459", "2134111191274328459"},
		{"https://twitter.com/someone/status/123456", "123456"},
		{"2134876721161937081", "2134876721161937081"},
	}
	for _, tc := range cases {
		got, err := replyTargetID(tc.raw)
		if err != nil || got != tc.want {
			t.Fatalf("replyTargetID(%q) = %q, %v; want %q", tc.raw, got, err, tc.want)
		}
	}
	for _, raw := range []string{"", "https://example.com/x/status/1", "https://x.com/user", "https://x.com/user/status/not-a-number"} {
		if got, err := replyTargetID(raw); err == nil || strings.TrimSpace(got) != "" {
			t.Fatalf("replyTargetID(%q) = %q, %v; want error", raw, got, err)
		}
	}
}
