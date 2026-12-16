package wbapi

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
)

// verifyTransport accepts the profile endpoint only when the Cookie header
// carries the raw, unquoted comma-bearing SUB; a jar-serialised SUB="a,b"
// gets the visitor answer.
type verifyTransport struct{ cookie string }

func (v *verifyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	v.cookie = req.Header.Get("Cookie")
	body := `{"ok":-100,"data":{}}`
	if strings.Contains(v.cookie, "SUB=abc,def,ghi") && !strings.Contains(v.cookie, `SUB="`) {
		body = `{"ok":1,"data":{"user":{"id":42,"idstr":"42","screen_name":"me"}}}`
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

// The QR login hands back a comma-bearing SUB. VerifyLogin must send the raw
// browser form; through the jar it sent SUB="abc,def,ghi" and weibo.com
// answered ok:-100, which is the "仍未登录" the user saw.
func TestVerifyLoginSendsRawCookieHeader(t *testing.T) {
	jar, _ := cookiejar.New(nil)
	tr := &verifyTransport{}
	c := &Client{http: &http.Client{Jar: jar, Transport: tr}}
	c.SetCookie("SUBP=visitor; SUB=abc,def,ghi; XSRF-TOKEN=tok")
	a := c.VerifyLogin(context.Background())
	if !a.LoggedIn || a.Name != "me" || a.UserID != "42" {
		t.Fatalf("account = %+v, cookie sent = %q", a, tr.cookie)
	}
	if strings.Contains(tr.cookie, `SUB="`) {
		t.Fatalf("quoted SUB was sent: %q", tr.cookie)
	}
}
