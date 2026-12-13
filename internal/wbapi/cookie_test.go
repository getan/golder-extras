package wbapi

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
)

// headerTransport records the Cookie header the client would send.
type headerTransport struct{ cookie string }

func (h *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	h.cookie = req.Header.Get("Cookie")
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(`{"ok":1}`)),
		Header:     make(http.Header),
	}, nil
}

// TestVerifiedCommaCookieReachesHeader: a verified personal session is sent
// verbatim. Weibo's SUB contains commas, and the jar would quote (or drop) it,
// so the request would lose the session even though the scan had succeeded.
func TestVerifiedCommaCookieReachesHeader(t *testing.T) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	tr := &headerTransport{}
	c := &Client{http: &http.Client{Jar: jar, Transport: tr}}

	const raw = "SUBP=visitor; SUB=abc,def,ghi; XSRF-TOKEN=tok"
	c.SetCookie(raw)
	c.SetAccount(Account{LoggedIn: true, UserID: "1", Name: "me"})
	if _, err := c.raw(context.Background(), http.MethodGet, webBase+"/ajax/profile/info", nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tr.cookie, "SUB=abc,def,ghi") {
		t.Fatalf("cookie header lost the comma value: %q", tr.cookie)
	}
}

// TestUnverifiedCookieFallsBackToJar: an unverified session must not be forced
// onto the wire. Forcing a rejected passport SUB makes even the visitor feed
// come back empty; falling back to the jar keeps the working visitor cookies.
func TestUnverifiedCookieFallsBackToJar(t *testing.T) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	tr := &headerTransport{}
	c := &Client{http: &http.Client{Jar: jar, Transport: tr}}
	c.SetCookie("SUBP=visitor; SUB=abc,def,ghi; XSRF-TOKEN=tok")

	if _, err := c.raw(context.Background(), http.MethodGet, webBase+"/ajax/profile/info", nil); err != nil {
		t.Fatal(err)
	}
	// The jar is expected to quote the comma value; what must not happen is the
	// exact browser form being forced onto the wire for an unverified session.
	if strings.Contains(tr.cookie, "SUB=abc,def,ghi") {
		t.Fatalf("unverified SUB was sent verbatim: %q", tr.cookie)
	}
	if !strings.Contains(tr.cookie, "SUBP=visitor") {
		t.Fatalf("visitor cookies were lost: %q", tr.cookie)
	}
}

// TestLoadKeepsSavedHeader: a verified session must be replayed verbatim rather
// than re-serialised through the jar.
func TestLoadKeepsSavedHeader(t *testing.T) {
	dir := t.TempDir()
	jar, _ := cookiejar.New(nil)
	tr := &headerTransport{}
	c := &Client{dir: dir, http: &http.Client{Jar: jar, Transport: tr}}
	c.SetCookie("SUBP=v; SUB=a,b; XSRF-TOKEN=t")
	c.SetAccount(Account{LoggedIn: true, UserID: "1", Name: "me"})
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}

	jar2, _ := cookiejar.New(nil)
	tr2 := &headerTransport{}
	c2 := &Client{dir: dir, http: &http.Client{Jar: jar2, Transport: tr2}}
	if err := c2.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := c2.raw(context.Background(), http.MethodGet, webBase+"/ajax/profile/info", nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tr2.cookie, "SUB=a,b") {
		t.Fatalf("reloaded session lost the comma value: %q", tr2.cookie)
	}
}
