package bapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// roundTripFunc lets a test answer one endpoint without binding a listener.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestRecommendMapsFeedItems: the rcmd feed nests owner/stat and uses pic for
// the cover; the page index must reach the request or "load more" repeats page
// one forever.
func TestRecommendMapsFeedItems(t *testing.T) {
	c := New(t.TempDir())
	c.mixin = strings.Repeat("0123456789abcdef", 4)
	c.mixAt = time.Now()
	c.apiBase = "https://api.fake"
	c.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/x/web-interface/wbi/index/top/feed/rcmd" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("ps") != "2" || q.Get("fresh_idx") != "3" || q.Get("w_rid") == "" {
			t.Fatalf("query = %s", r.URL.RawQuery)
		}
		body := `{"code":0,"data":{"item":[
			{"bvid":"BV1xx","cid":7,"title":"A <em>x</em>","pic":"p","duration":61,
			 "pubdate":1700000000,"owner":{"name":"up"},"stat":{"view":10,"like":2}},
			{"bvid":"","title":"skip"}]}}`
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})
	got, err := c.Recommend(context.Background(), 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d items, want 1 (empty bvid skipped)", len(got))
	}
	v := got[0]
	if v.ID != "BV1xx" || v.Cid != 7 || v.Title != "A x" || v.Owner != "up" ||
		v.Duration != 61 || v.Views != 10 || v.Likes != 2 || v.PubDate != 1700000000 {
		t.Fatalf("item = %+v", v)
	}
}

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

// TestPreferredQNUsesTheSession: a visitor may only ask for 480P, while a
// personal session raises the request to 1080P. The provider may still
// downgrade, which is why the stream reports the height it delivered.
func TestPreferredQNUsesTheSession(t *testing.T) {
	visitor := New(t.TempDir())
	if got := visitor.PreferredQN(); got != QN480P {
		t.Fatalf("visitor qn = %d, want %d", got, QN480P)
	}
	user := New(t.TempDir())
	if err := user.SetCookie("SESSDATA=personal-session-value; bili_jct=x"); err != nil {
		t.Fatal(err)
	}
	if got := user.PreferredQN(); got != QN1080P {
		t.Fatalf("logged-in qn = %d, want %d", got, QN1080P)
	}
	if !user.HasSession() || visitor.HasSession() {
		t.Fatalf("session detection disagrees with PreferredQN")
	}
}
