package bapi

import (
	"net/http"
	"net/url"
	"testing"
)

// TestReseedReplantsHostScopedCookies is the regression for the login that
// looked successful and then reported a visitor. passport.bilibili.com scopes
// its session cookies to its own host; cookiejar silently ignores a cookie
// whose Domain does not cover the URL it is set for. Replanting therefore has
// to strip the original scope, or api.bilibili.com — which answers nav — never
// sees SESSDATA.
func TestReseedReplantsHostScopedCookies(t *testing.T) {
	c := New(t.TempDir())
	passport, err := url.Parse(passportURL)
	if err != nil {
		t.Fatal(err)
	}
	c.http.Jar.SetCookies(passport, []*http.Cookie{{
		Name: "SESSDATA", Value: "real-session", Path: "/",
		Domain: "passport.bilibili.com",
	}})
	api, err := url.Parse(apiBase)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.http.Jar.Cookies(api); len(got) != 0 {
		t.Fatalf("precondition: api host should not see a passport-scoped cookie yet, got %v", got)
	}
	c.reseedAllHosts()
	var seen bool
	for _, ck := range c.http.Jar.Cookies(api) {
		if ck.Name == "SESSDATA" && ck.Value == "real-session" {
			seen = true
		}
	}
	if !seen {
		t.Fatal("after reseeding, api host still cannot see SESSDATA; nav would report a visitor")
	}
}

// TestHostNeutralKeepsValues: stripping scope must not touch the credential.
func TestHostNeutralKeepsValues(t *testing.T) {
	in := []*http.Cookie{{Name: "SESSDATA", Value: "v", Domain: "passport.bilibili.com", Path: "/"}}
	out := hostNeutral(in)
	if len(out) != 1 || out[0].Name != "SESSDATA" || out[0].Value != "v" {
		t.Fatalf("value lost: %+v", out)
	}
	if out[0].Domain != "" {
		t.Fatalf("domain not stripped: %q", out[0].Domain)
	}
	if in[0].Domain != "passport.bilibili.com" {
		t.Fatal("hostNeutral mutated its input")
	}
}
