package bapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// fakeTransport answers the three scan-flow endpoints in-process. httptest
// cannot bind a listener in the build sandbox, and a RoundTripper is closer to
// the behaviour under test anyway: it sees the cookies the jar would really
// send for each host.
type fakeTransport struct {
	// personal is the value nav accepts; issued is what the confirmation hands
	// back. They differ only in the negative test, where the scan issues a
	// guest value that nav must refuse.
	personal string
	issued   string
	// polls counts confirmations seen, so a test can prove Poll ran once.
	polls int
	// guestOnWeb makes the confirmation plant a guest SESSDATA for the web
	// host first, reproducing the shadowing bug.
	guestOnWeb bool
	// sessionInURL controls whether the personal session arrives as query
	// parameters or only as a passport-host Set-Cookie.
	sessionInURL bool
	authHeader   string
	// navGuestReads makes nav report a visitor for the first N reads, the way
	// the API lags a phone confirmation by a moment.
	navGuestReads int
	navReads      int
}

func (f *fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	reply := func(status int, body string, hdr http.Header) *http.Response {
		if hdr == nil {
			hdr = http.Header{}
		}
		hdr.Set("Content-Type", "application/json")
		return &http.Response{
			StatusCode: status, Status: fmt.Sprint(status),
			Header: hdr, Body: io.NopCloser(strings.NewReader(body)), Request: r,
		}
	}
	switch {
	case strings.Contains(r.URL.Path, "/qrcode/poll"):
		f.polls++
		hdr := http.Header{}
		if f.guestOnWeb {
			hdr.Add("Set-Cookie", "SESSDATA=guest; Domain=.bilibili.com; Path=/")
		}
		url := ""
		issued := f.issued
		if issued == "" {
			issued = f.personal
		}
		if f.sessionInURL {
			url = "https://passport.fake/crossDomain?SESSDATA=" + issued + "&bili_jct=csrf&sid=s1&DedeUserID=42"
		}
		// In the cookie-only case the confirmation sets the real session on the
		// passport host, the way a Set-Cookie-only login does.
		if !f.sessionInURL {
			hdr.Add("Set-Cookie", "SESSDATA="+issued+"; Path=/")
		}
		body := fmt.Sprintf(`{"code":0,"data":{"code":0,"message":"","url":%q}}`, url)
		return reply(200, body, hdr), nil
	case strings.Contains(r.URL.Path, "/crossDomain"):
		return reply(200, "ok", nil), nil
	case strings.Contains(r.URL.Path, "/x/web-interface/nav"):
		ck, err := r.Cookie("SESSDATA")
		f.authHeader = r.Header.Get("Cookie")
		f.navReads++
		if f.navReads <= f.navGuestReads {
			return reply(200, `{"code":-101,"message":"账号未登录","data":{"isLogin":false}}`, nil), nil
		}
		if err != nil || ck.Value != f.personal {
			return reply(200, `{"code":-101,"message":"账号未登录","data":{"isLogin":false}}`, nil), nil
		}
		// level_info is an object in the real answer. A bare 6 here is what let
		// the int-typed field pass every test while every live login failed.
		return reply(200, `{"code":0,"data":{"isLogin":true,"mid":42,"uname":"tester",`+
			`"level_info":{"current_level":6}}}`, nil), nil
	default:
		return reply(404, `{}`, nil), nil
	}
}

func clientWithFake(t *testing.T, f *fakeTransport) *Client {
	t.Helper()
	c := New(t.TempDir())
	c.apiBase = "https://api.fake"
	c.webBase = "https://web.fake"
	c.passportURL = "https://passport.fake"
	c.http = &http.Client{Transport: f, Jar: c.http.Jar}
	return c
}

// TestPollAdoptsThePersonalSession is the end-to-end regression for the login
// that answered "the cookie was not accepted": a guest SESSDATA is already on
// the web host, and the confirmation must still leave nav signed in.
func TestPollAdoptsThePersonalSession(t *testing.T) {
	f := &fakeTransport{personal: "personal", guestOnWeb: true, sessionInURL: true}
	c := clientWithFake(t, f)
	st, err := c.NewQRLogin().Poll(context.Background(), "k")
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	if st != QRConfirmed {
		t.Fatalf("state = %v, want confirmed", st)
	}
	if !strings.Contains(f.authHeader, "SESSDATA=personal") || strings.Contains(f.authHeader, "SESSDATA=guest") {
		t.Fatalf("nav saw %q, want the personal session and no guest value", f.authHeader)
	}
	a := c.VerifyLogin(context.Background())
	if !a.LoggedIn || a.Name != "tester" || a.UserID != 42 {
		t.Fatalf("nav = %+v, want the signed-in tester", a)
	}
}

// TestPollAdoptsAPassportOnlyCookie covers the Set-Cookie-only shape: no query
// parameters, the session lives on the passport host. The guest copy on the web
// host must not win.
func TestPollAdoptsAPassportOnlyCookie(t *testing.T) {
	f := &fakeTransport{personal: "personal", guestOnWeb: true, sessionInURL: false}
	c := clientWithFake(t, f)
	st, err := c.NewQRLogin().Poll(context.Background(), "k")
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	if st != QRConfirmed {
		t.Fatalf("state = %v, want confirmed", st)
	}
	if !strings.Contains(f.authHeader, "SESSDATA=personal") || strings.Contains(f.authHeader, "SESSDATA=guest") {
		t.Fatalf("nav saw %q, want the passport-host session and no guest value", f.authHeader)
	}
}

// TestPollRejectsAGuestOnlySession: a confirmation that leaves only the guest
// cookie must fail with nav's own words, not a made-up "no cookie" message.
func TestPollRejectsAGuestOnlySession(t *testing.T) {
	f := &fakeTransport{personal: "personal", issued: "guest", guestOnWeb: true, sessionInURL: false}
	c := clientWithFake(t, f)
	_, err := c.NewQRLogin().Poll(context.Background(), "k")
	if err == nil {
		t.Fatal("expected a visitor-only confirmation to fail")
	}
	if !strings.Contains(err.Error(), "账号未登录") {
		t.Fatalf("error should carry nav's message, got: %v", err)
	}
}

// TestPollWaitsThroughNavLag: the phone confirms before nav's view catches up.
// A session that nav accepts a moment later must still count as confirmed,
// instead of failing the login and losing the cookie.
func TestPollWaitsThroughNavLag(t *testing.T) {
	f := &fakeTransport{personal: "personal", guestOnWeb: true, sessionInURL: true, navGuestReads: 2}
	c := clientWithFake(t, f)
	st, err := c.NewQRLogin().Poll(context.Background(), "k")
	if err != nil {
		t.Fatalf("poll should wait out the lag, got: %v", err)
	}
	if st != QRConfirmed {
		t.Fatalf("state = %v, want confirmed", st)
	}
	if f.navReads < 3 {
		t.Fatalf("nav reads = %d, want the poll to keep asking", f.navReads)
	}
}
