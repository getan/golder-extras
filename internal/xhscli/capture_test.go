package xhscli

import (
	"context"
	"encoding/json"
	"testing"
)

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

func TestPreflightEventsAreIgnored(t *testing.T) {
	if !isPreflightEvent(json.RawMessage(`{"type":"Preflight","response":{"url":"https://edith.xiaohongshu.com/api/sns/web/v1/homefeed"}}`)) {
		t.Fatal("CORS preflight must be ignored")
	}
	if isPreflightEvent(json.RawMessage(`{"type":"XHR","response":{"url":"https://edith.xiaohongshu.com/api/sns/web/v1/homefeed"}}`)) {
		t.Fatal("real XHR must not be treated as preflight")
	}
}

func TestCaptureWaitsForLoadingFinished(t *testing.T) {
	collector := &noteCollector{notes: make(map[string]Note), limit: 2}
	calls := 0
	capture := &timelineCapture{
		collector: collector,
		pending:   make(map[string]struct{}),
		fetchBody: func(ctx context.Context, requestID string) (json.RawMessage, error) {
			calls++
			if requestID != "post-1" {
				t.Fatalf("unexpected request id %q", requestID)
			}
			payload, _ := json.Marshal(struct {
				Body string `json:"body"`
			}{Body: feedFixture})
			return payload, nil
		},
	}
	match := func(url string) bool { return url == "https://edith.xiaohongshu.com/api/sns/web/v1/homefeed" }
	capture.handleEvent(context.Background(), cdpEvent{
		SessionID: "s1",
		Method:    "Network.responseReceived",
		Params:    json.RawMessage(`{"requestId":"post-1","type":"XHR","response":{"url":"https://edith.xiaohongshu.com/api/sns/web/v1/homefeed","status":200}}`),
	}, "s1", match)
	if calls != 0 {
		t.Fatalf("body fetched before loadingFinished (calls=%d)", calls)
	}
	capture.handleEvent(context.Background(), cdpEvent{
		SessionID: "s1",
		Method:    "Network.loadingFinished",
		Params:    json.RawMessage(`{"requestId":"post-1"}`),
	}, "s1", match)
	if calls != 1 || collector.count() != 2 {
		t.Fatalf("after loadingFinished: calls=%d notes=%d", calls, collector.count())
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
