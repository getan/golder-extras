package xhscli

import "testing"

func TestResponseMatchers(t *testing.T) {
	if !isHomefeedResponse("https://edith.xiaohongshu.com/api/sns/web/v1/homefeed") {
		t.Error("homefeed URL must match")
	}
	if isHomefeedResponse("https://edith.xiaohongshu.com/api/sns/web/v1/search/notes") {
		t.Error("search URL must not match homefeed")
	}
	if !isSearchResponse("https://edith.xiaohongshu.com/api/sns/web/v1/search/notes") {
		t.Error("search notes URL must match")
	}
	if isSearchResponse("https://edith.xiaohongshu.com/api/sns/web/v1/feed") {
		t.Error("feed detail URL must not match search")
	}
}

func TestNoteCollectorDedupesAndCaps(t *testing.T) {
	c := &noteCollector{notes: make(map[string]Note), limit: 3}
	c.add([]Note{{ID: "1"}, {ID: "2"}, {ID: "1"}})
	c.add([]Note{{ID: "3"}, {ID: "4"}})
	got := c.list()
	if len(got) != 3 {
		t.Fatalf("got %d notes, want 3: %+v", len(got), got)
	}
	if got[0].ID != "1" || got[1].ID != "2" || got[2].ID != "3" {
		t.Fatalf("order = %+v", got)
	}
}
