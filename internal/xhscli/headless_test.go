package xhscli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestXhsHeadlessChromeLaunchArgs(t *testing.T) {
	headless := chromeLaunchArgs("/tmp/xhs-profile", true)
	if len(headless) == 0 || headless[len(headless)-1] != "about:blank" {
		t.Fatalf("headless args must end with about:blank: %v", headless)
	}
	if !containsXhsArg(headless, "--headless=new") {
		t.Fatalf("headless args missing --headless=new: %v", headless)
	}
	for _, want := range []string{"--user-data-dir=/tmp/xhs-profile", "--window-size=1280,900", "--remote-debugging-port=0"} {
		if !containsXhsArg(headless, want) {
			t.Errorf("headless args missing %q: %v", want, headless)
		}
	}
	headed := chromeLaunchArgs("/tmp/xhs-profile", false)
	if containsXhsArg(headed, "--headless=new") {
		t.Fatalf("headed args must not enable headless mode: %v", headed)
	}
}

func containsXhsArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func TestXhsBrowserCookieParams(t *testing.T) {
	params := browserCookieParams([]BrowserCookie{
		{Name: "web_session", Value: "v1", Domain: ".xiaohongshu.com", Path: "", Expires: 1700000000, HTTPOnly: true, Secure: true, SameSite: "Lax"},
		{Name: "temp", Value: "v2", Domain: "www.xiaohongshu.com", Path: "/", Secure: true, Session: true},
		{Name: "", Value: "skip"},
		{Name: "nodomain", Value: "skip"},
	})
	if len(params) != 2 {
		t.Fatalf("params = %#v", params)
	}
	first := params[0]
	if first["name"] != "web_session" || first["value"] != "v1" || first["domain"] != ".xiaohongshu.com" ||
		first["path"] != "/" || first["httpOnly"] != true || first["secure"] != true ||
		first["sameSite"] != "Lax" || first["expires"] != float64(1700000000) {
		t.Fatalf("first cookie = %#v", first)
	}
	second := params[1]
	if _, ok := second["expires"]; ok {
		t.Fatalf("session cookie must not carry expires: %#v", second)
	}
}

func TestXhsCleanUserAgentBrands(t *testing.T) {
	brands := cleanUserAgentBrands([]userAgentBrand{
		{Brand: "HeadlessChrome", Version: "130"},
		{Brand: "HeadlessChrome", Version: "130"},
		{Brand: "", Version: "1"},
		{Brand: "Not;A=Brand", Version: "99"},
	})
	if len(brands) != 2 || brands[0].Brand != "Chromium" || brands[1].Brand != "Not;A=Brand" {
		t.Fatalf("brands = %+v", brands)
	}
}

func TestXhsServiceImportCookiesRejectsEmptyWithoutBrowser(t *testing.T) {
	dir := t.TempDir()
	svc := NewService(State{Dir: dir}, nil)
	if _, err := svc.ImportCookies(context.Background(), nil); err == nil ||
		!strings.Contains(err.Error(), "no cookies") {
		t.Fatalf("empty ImportCookies error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "chrome-profile")); err == nil {
		t.Fatal("empty ImportCookies must not create a Chrome profile")
	}
}
