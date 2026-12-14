package bapi

import (
	"net/http"
	"net/url"
	"testing"
)

// TestSessionFromLoginURLAcceptsTheRealShape: this is the URL Bilibili returns
// when the phone confirms; every session value is a query parameter, not a
// Set-Cookie. The values are URL-encoded and must come back decoded exactly.
func TestSessionFromLoginURLAcceptsTheRealShape(t *testing.T) {
	raw := "https://passport.biligame.com/x/passport-login/web/crossDomain?" +
		"DedeUserID=123456&DedeUserID__ckMd5=abcdef123456&Expires=1750000000&" +
		"SESSDATA=abc%2C1750000000%2Csecret%2A91&bili_jct=csrf-token&sid=sessionid"
	cs, err := sessionFromLoginURL(raw)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, ck := range cs {
		got[ck.Name] = ck.Value
	}
	want := map[string]string{
		"SESSDATA":          "abc,1750000000,secret*91",
		"bili_jct":          "csrf-token",
		"DedeUserID":        "123456",
		"DedeUserID__ckMd5": "abcdef123456",
		"sid":               "sessionid",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

// TestSessionFromLoginURLRejectsRedirects: a URL without session values is a
// plain redirect (the session arrives via Set-Cookie), and must not be adopted
// as an empty session.
func TestSessionFromLoginURLRejectsRedirects(t *testing.T) {
	if _, err := sessionFromLoginURL("https://www.bilibili.com/"); err == nil {
		t.Fatal("a sessionless URL must be rejected")
	}
}

// TestAdoptedSessionReachesAPI is the end-to-end shape of the failed login:
// the URL's session is applied, api.bilibili.com sees SESSDATA, and a guest
// SESSDATA already sitting on .bilibili.com cannot shadow it.
func TestAdoptedSessionReachesAPI(t *testing.T) {
	c := New(t.TempDir())
	guest, _ := url.Parse(webBase)
	c.http.Jar.SetCookies(guest, []*http.Cookie{{Name: "SESSDATA", Value: "guest", Path: "/", Domain: ".bilibili.com"}})
	raw := "https://passport.biligame.com/x/passport-login/web/crossDomain?SESSDATA=personal&bili_jct=j"
	cs, err := sessionFromLoginURL(raw)
	if err != nil {
		t.Fatal(err)
	}
	c.adopt(cs)
	api, _ := url.Parse(apiBase)
	found := ""
	for _, ck := range c.http.Jar.Cookies(api) {
		if ck.Name == "SESSDATA" {
			found = ck.Value
		}
	}
	if found != "personal" {
		t.Fatalf("api host sees SESSDATA=%q, want the adopted personal session", found)
	}
	if !c.HasSession() {
		t.Fatal("HasSession must be true after adopting")
	}
}

// TestAdoptShadowsTheGuestCopy: after adopting, the string handed to the
// daemon must carry the personal SESSDATA even though a guest copy exists on
// .bilibili.com.
func TestAdoptShadowsTheGuestCopy(t *testing.T) {
	c := New(t.TempDir())
	guest, _ := url.Parse(webBase)
	c.http.Jar.SetCookies(guest, []*http.Cookie{{Name: "SESSDATA", Value: "guest", Path: "/", Domain: ".bilibili.com"}})
	cs, err := sessionFromLoginURL("https://passport.biligame.com/x/passport-login/web/crossDomain?SESSDATA=personal")
	if err != nil {
		t.Fatal(err)
	}
	c.adopt(cs)
	if got := c.CookieString(); got != "SESSDATA=personal" {
		t.Fatalf("CookieString = %q, want only the personal session", got)
	}
}
