package xcli

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func TestIsTimelineResponse(t *testing.T) {
	yes := []string{
		"https://x.com/i/api/graphql/abc/HomeTimeline?variables=...",
		"https://x.com/i/api/graphql/def/HomeLatestTimeline?variables=...",
	}
	for _, u := range yes {
		if !isTimelineResponse(u) {
			t.Errorf("isTimelineResponse(%q) = false, want true", u)
		}
	}
	no := []string{
		"https://x.com/i/api/graphql/abc/UserByScreenName",
		"https://x.com/i/api/graphql/def/ExploreTimeline",
		"https://example.com/HomeTimeline",
	}
	for _, u := range no {
		if isTimelineResponse(u) {
			t.Errorf("isTimelineResponse(%q) = true, want false", u)
		}
	}
}

func TestTimelineCollectorDedupesAndCaps(t *testing.T) {
	c := &timelineCollector{posts: make(map[string]Post), limit: 3}
	c.add([]Post{{ID: "1"}, {ID: "2"}, {ID: "1"}})
	c.add([]Post{{ID: "3"}, {ID: "4"}})
	got := c.list()
	if len(got) != 3 {
		t.Fatalf("got %d posts, want 3: %+v", len(got), got)
	}
	if got[0].ID != "1" || got[1].ID != "2" || got[2].ID != "3" {
		t.Fatalf("order = %+v", got)
	}
}

func TestTimelineCaptureWaitsForLoadingFinished(t *testing.T) {
	collector := &timelineCollector{posts: make(map[string]Post), limit: 10}
	finished := false
	fetches := 0
	capture := &timelineCapture{
		collector: collector,
		pending:   make(map[string]struct{}),
		fetchBody: func(ctx context.Context, requestID string) (json.RawMessage, error) {
			fetches++
			if requestID != "req-1" {
				return nil, errors.New("unexpected request id " + requestID)
			}
			if !finished {
				return nil, errors.New("CDP: No data found for resource with given identifier")
			}
			raw, err := json.Marshal(map[string]any{"body": timelineFixture})
			return json.RawMessage(raw), err
		},
	}
	ctx := context.Background()
	response := json.RawMessage(`{"requestId":"req-1","response":{"url":"https://x.com/i/api/graphql/abc/HomeTimeline?variables=x","status":200}}`)

	// Events from another session are ignored.
	capture.handleEvent(ctx, cdpEvent{Method: "Network.responseReceived", SessionID: "other", Params: response}, "session-1")
	if len(capture.pending) != 0 || fetches != 0 {
		t.Fatalf("other session mutated capture: pending=%d fetches=%d", len(capture.pending), fetches)
	}

	capture.handleEvent(ctx, cdpEvent{Method: "Network.responseReceived", SessionID: "session-1", Params: response}, "session-1")
	if fetches != 0 {
		t.Fatalf("body fetched before loadingFinished: fetches=%d", fetches)
	}
	if len(capture.pending) != 1 {
		t.Fatalf("pending = %d, want 1", len(capture.pending))
	}

	finished = true
	finish := json.RawMessage(`{"requestId":"req-1"}`)
	capture.handleEvent(ctx, cdpEvent{Method: "Network.loadingFinished", SessionID: "session-1", Params: finish}, "session-1")
	if fetches != 1 {
		t.Fatalf("fetches after loadingFinished = %d, want 1", fetches)
	}
	if got := collector.list(); len(got) != 2 {
		t.Fatalf("captured posts = %+v, want 2", got)
	}
	// Duplicate loadingFinished must not fetch again.
	capture.handleEvent(ctx, cdpEvent{Method: "Network.loadingFinished", SessionID: "session-1", Params: finish}, "session-1")
	if fetches != 1 {
		t.Fatalf("duplicate finish fetched again: %d", fetches)
	}
}

func TestTimelineCaptureRetriesTransientNoData(t *testing.T) {
	collector := &timelineCollector{posts: make(map[string]Post), limit: 10}
	calls := 0
	capture := &timelineCapture{
		collector: collector,
		pending:   make(map[string]struct{}),
		fetchBody: func(ctx context.Context, requestID string) (json.RawMessage, error) {
			calls++
			if calls == 1 {
				return nil, errors.New("CDP: No data found for resource with given identifier")
			}
			raw, err := json.Marshal(map[string]any{"body": timelineFixture})
			return json.RawMessage(raw), err
		},
	}
	ctx := context.Background()
	response := json.RawMessage(`{"requestId":"req-2","response":{"url":"https://x.com/i/api/graphql/def/HomeLatestTimeline","status":200}}`)
	capture.handleEvent(ctx, cdpEvent{Method: "Network.responseReceived", SessionID: "s", Params: response}, "s")
	capture.handleEvent(ctx, cdpEvent{Method: "Network.loadingFinished", SessionID: "s", Params: json.RawMessage(`{"requestId":"req-2"}`)}, "s")
	if calls != 2 {
		t.Fatalf("fetch calls = %d, want 2 (retry after no-data)", calls)
	}
	if got := collector.list(); len(got) != 2 {
		t.Fatalf("captured posts = %+v, want 2", got)
	}
}

func TestTimelineLoadingFailedDropsPendingRequest(t *testing.T) {
	collector := &timelineCollector{posts: make(map[string]Post), limit: 10}
	fetches := 0
	capture := &timelineCapture{
		collector: collector,
		pending:   make(map[string]struct{}),
		fetchBody: func(ctx context.Context, requestID string) (json.RawMessage, error) {
			fetches++
			return nil, errors.New("must not fetch failed request")
		},
	}
	ctx := context.Background()
	response := json.RawMessage(`{"requestId":"req-3","response":{"url":"https://x.com/i/api/graphql/abc/HomeTimeline","status":200}}`)
	capture.handleEvent(ctx, cdpEvent{Method: "Network.responseReceived", SessionID: "s", Params: response}, "s")
	capture.handleEvent(ctx, cdpEvent{Method: "Network.loadingFailed", SessionID: "s", Params: json.RawMessage(`{"requestId":"req-3"}`)}, "s")
	capture.handleEvent(ctx, cdpEvent{Method: "Network.loadingFinished", SessionID: "s", Params: json.RawMessage(`{"requestId":"req-3"}`)}, "s")
	if fetches != 0 {
		t.Fatalf("failed request fetched %d times", fetches)
	}
}

func TestTimelineResponseRequestRecordsHTTPStatusError(t *testing.T) {
	collector := &timelineCollector{posts: make(map[string]Post), limit: 10}
	_, ok := timelineResponseRequest(json.RawMessage(`{"requestId":"req-4","response":{"url":"https://x.com/i/api/graphql/abc/HomeTimeline","status":429}}`), collector)
	if ok {
		t.Fatal("HTTP 429 timeline response must not be queued")
	}
	if collector.err == nil || collector.err.Error() != "timeline request returned HTTP 429" {
		t.Fatalf("collector error = %v, want HTTP 429 error", collector.err)
	}
}

func TestServiceStatusWithoutBrowser(t *testing.T) {
	dir := t.TempDir()
	svc := NewService(State{Dir: dir}, nil)
	st := svc.Status(context.Background())
	if st.Browser || st.LoggedIn {
		t.Fatalf("status without browser = %+v", st)
	}
	if st.Profile != filepath.Join(dir, "chrome-profile") {
		t.Fatalf("profile = %q", st.Profile)
	}
	if st.Message == "" {
		t.Fatal("status must explain how to log in")
	}
}
