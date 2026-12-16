package xqapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMergeSetCookies(t *testing.T) {
	resp := &http.Response{Header: http.Header{
		"Set-Cookie": {"b=3; Path=/", "acw_tc=waf; Path=/"},
	}}
	got := mergeSetCookies("a=1; b=2", resp)
	if got != "a=1; b=3; acw_tc=waf" {
		t.Fatalf("merge = %q", got)
	}
}

// The homepage visit must happen before the first API call and its Set-Cookie
// values must be carried into that call; direct calls with only the stored
// token answer 400016.
func TestBootstrapSyncsCookiesBeforeAPI(t *testing.T) {
	var paths []string
	var apiCookie string
	c := New(t.TempDir())
	c.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/hq" {
			h := make(http.Header)
			h.Add("Set-Cookie", "acw_tc=waf1; Path=/")
			h.Add("Set-Cookie", "xq_a_token=fresh; Path=/")
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     h,
				Body:       io.NopCloser(strings.NewReader("<html><title>雪球</title></html>")),
			}, nil
		}
		apiCookie = r.Header.Get("Cookie")
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"list":[{"symbol":"ZH1","name":"one"}]}`)),
		}, nil
	})}
	c.SetCookie("xq_a_token=old; u=1")
	cubes, err := c.HotCubes(context.Background(), "monthly_gain", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(cubes) != 1 || cubes[0].Symbol != "ZH1" {
		t.Fatalf("cubes = %+v", cubes)
	}
	if len(paths) < 2 || paths[0] != "/hq" {
		t.Fatalf("homepage visit was not first: %v", paths)
	}
	if !strings.Contains(apiCookie, "acw_tc=waf1") || !strings.Contains(apiCookie, "xq_a_token=fresh") {
		t.Fatalf("api cookie = %q", apiCookie)
	}
}
