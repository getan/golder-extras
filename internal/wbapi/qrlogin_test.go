package wbapi

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
)

// fakeTransport answers the two login URLs without a listening socket, which
// keeps the test usable inside a sandbox. http.Client still applies the cookie
// jar around the transport, so Set-Cookie behaves exactly as in production.
type fakeTransport struct {
	checkBody   string
	followed    bool
	signinSeen  bool
	imageCSRF   string
	altFollowed bool
	altValue    string
	wbssoSeen   bool
}

func (f *fakeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	header := make(http.Header)
	body := ""
	switch {
	case req.URL.Path == "/sso/signin":
		f.signinSeen = true
		header.Add("Set-Cookie", "X-CSRF-TOKEN=csrf123; Path=/")
		body = "<html>signin</html>"
	case req.URL.Path == "/sso/v2/qrcode/image":
		f.imageCSRF = req.Header.Get("x-csrf-token")
		header.Set("Content-Type", "application/json")
		body = `{"retcode":20000000,"data":{"qrid":"qrid-1"}}`
	case strings.HasPrefix(req.URL.Path, "/sso/v2/qrcode/check"):
		header.Set("Content-Type", "application/json")
		body = f.checkBody
	case req.URL.Path == "/sso/callback":
		f.followed = true
		header.Add("Set-Cookie", "SUB=personal; Domain=weibo.com; Path=/")
		body = "ok"
	case req.URL.Path == "/sso/login.php":
		f.altFollowed = true
		f.altValue = req.URL.Query().Get("alt")
		header.Set("Content-Type", "application/json")
		body = `{"result":true,"arrURL":["https://passport.weibo.com/wbsso/login?ticket=abc"]}`
	case req.URL.Path == "/wbsso/login":
		f.wbssoSeen = true
		header.Add("Set-Cookie", "SUB=wbsso-session; Domain=weibo.com; Path=/")
		body = "ok"
	default:
		return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: header}, nil
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     header,
	}, nil
}

func newTestLogin(f *fakeTransport) (*QRLogin, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	return &QRLogin{
		http: &http.Client{Jar: jar, Transport: f},
		// Cookie() only reads the real Weibo hosts, so the fake transport must
		// see that host too; it intercepts by path, not by network.
		base: passportURL,
	}, nil
}

// TestPollFollowsConfirmationURL is the regression test for the first login
// bug: the check endpoint says "confirmed", but the personal SUB cookie only
// arrives when the returned URL is visited. The broken version reported
// "登录成功" and then had no session.
func TestPollFollowsConfirmationURL(t *testing.T) {
	f := &fakeTransport{checkBody: `{"retcode":20000000,"data":{"url":"https://passport.weibo.com/sso/callback"}}`}
	q, err := newTestLogin(f)
	if err != nil {
		t.Fatal(err)
	}
	st, err := q.Poll(context.Background(), "qrid")
	if err != nil {
		t.Fatal(err)
	}
	if st != QRConfirmed {
		t.Fatalf("state = %v, want confirmed", st)
	}
	if !f.followed {
		t.Fatal("the confirmation URL was not visited, so SUB never lands")
	}
	if !strings.Contains(q.Cookie(), "SUB=personal") {
		t.Fatalf("cookie = %q", q.Cookie())
	}
}

// TestPollKeepsWaitingAfterScan: 50114003 is "扫描成功", not "signed in"; the
// page keeps polling for the session.
func TestPollKeepsWaitingAfterScan(t *testing.T) {
	f := &fakeTransport{checkBody: `{"retcode":50114003,"msg":"扫描成功"}`}
	q, err := newTestLogin(f)
	if err != nil {
		t.Fatal(err)
	}
	st, err := q.Poll(context.Background(), "qrid")
	if err != nil {
		t.Fatal(err)
	}
	if st != QRScanned {
		t.Fatalf("state = %v, want scanned", st)
	}
	if f.followed {
		t.Fatal("a scan must not finish the login")
	}
}

// Confirmation can hand back an alt ticket instead of (or besides) url; the
// Sina SSO exchange is what plants the weibo.com session cookie.
func TestPollExchangesAltForSession(t *testing.T) {
	f := &fakeTransport{checkBody: `{"retcode":20000000,"data":{"alt":"ALT-123"}}`}
	q, err := newTestLogin(f)
	if err != nil {
		t.Fatal(err)
	}
	st, err := q.Poll(context.Background(), "qrid")
	if err != nil {
		t.Fatal(err)
	}
	if st != QRConfirmed {
		t.Fatalf("state = %v, want confirmed", st)
	}
	if !f.altFollowed || f.altValue != "ALT-123" {
		t.Fatalf("alt exchange not followed: followed=%v alt=%q", f.altFollowed, f.altValue)
	}
	if !f.wbssoSeen {
		t.Fatal("the cross-domain URL from the SSO exchange was not visited")
	}
	if !strings.Contains(q.Cookie(), "SUB=wbsso-session") {
		t.Fatalf("cookie = %q", q.Cookie())
	}
}

// Generate must visit /sso/signin for X-CSRF-TOKEN and echo it on the QR call.
func TestGenerateSendsCSRFToken(t *testing.T) {
	f := &fakeTransport{}
	q, err := newTestLogin(f)
	if err != nil {
		t.Fatal(err)
	}
	qrid, _, err := q.Generate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if qrid != "qrid-1" {
		t.Fatalf("qrid = %q", qrid)
	}
	if !f.signinSeen || f.imageCSRF != "csrf123" {
		t.Fatalf("signinSeen=%v csrf=%q", f.signinSeen, f.imageCSRF)
	}
}

func TestCrossDomainURLs(t *testing.T) {
	body := []byte(`{"arrURL":["https:\/\/passport.weibo.com\/wbsso\/login?ticket=1\u0026x=2","https://evil.example/x"]}`)
	urls := crossDomainURLs(body)
	if len(urls) != 1 || urls[0] != "https://passport.weibo.com/wbsso/login?ticket=1&x=2" {
		t.Fatalf("urls = %v", urls)
	}
}

func TestCookieOnlySendsWeiboComDomain(t *testing.T) {
	jar, _ := cookiejar.New(nil)
	q := &QRLogin{http: &http.Client{Jar: jar}}
	web, _ := url.Parse("https://weibo.com")
	pass, _ := url.Parse("https://passport.weibo.com")
	jar.SetCookies(web, []*http.Cookie{{Name: "SUB", Value: "web", Path: "/"}})
	jar.SetCookies(pass, []*http.Cookie{{Name: "SUB", Value: "passport", Path: "/"}, {Name: "ONPASSPORT", Value: "1", Path: "/"}})
	got := q.Cookie()
	if !strings.Contains(got, "SUB=web") || strings.Contains(got, "SUB=passport") || strings.Contains(got, "ONPASSPORT") {
		t.Fatalf("cookie = %q", got)
	}
}
