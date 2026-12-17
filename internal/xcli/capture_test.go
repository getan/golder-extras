package xcli

import (
	"context"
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
