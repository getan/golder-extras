package xcli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestXHeadlessChromeLaunchArgs(t *testing.T) {
	headless := chromeLaunchArgs("/tmp/x-profile", true)
	if len(headless) == 0 || headless[len(headless)-1] != "about:blank" {
		t.Fatalf("headless args must end with about:blank: %v", headless)
	}
	if !containsArg(headless, "--headless=new") {
		t.Fatalf("headless args missing --headless=new: %v", headless)
	}
	for _, want := range []string{"--user-data-dir=/tmp/x-profile", "--window-size=1280,900", "--remote-debugging-port=0"} {
		if !containsArg(headless, want) {
			t.Errorf("headless args missing %q: %v", want, headless)
		}
	}
	headed := chromeLaunchArgs("/tmp/x-profile", false)
	if containsArg(headed, "--headless=new") {
		t.Fatalf("headed args must not enable headless mode: %v", headed)
	}
}

func containsArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func TestXBrowserCookieParams(t *testing.T) {
	params := browserCookieParams([]BrowserCookie{
		{Name: "auth_token", Value: "v1", Domain: ".x.com", Path: "", Expires: 1700000000, HTTPOnly: true, Secure: true, SameSite: "Lax"},
		{Name: "temp", Value: "v2", Domain: "x.com", Path: "/", Secure: true, Session: true},
		{Name: "", Value: "skip"},
		{Name: "nodomain", Value: "skip"},
	})
	if len(params) != 2 {
		t.Fatalf("params = %#v", params)
	}
	first := params[0]
	if first["name"] != "auth_token" || first["value"] != "v1" || first["domain"] != ".x.com" ||
		first["path"] != "/" || first["httpOnly"] != true || first["secure"] != true ||
		first["sameSite"] != "Lax" || first["expires"] != float64(1700000000) {
		t.Fatalf("first cookie = %#v", first)
	}
	second := params[1]
	if _, ok := second["expires"]; ok {
		t.Fatalf("session cookie must not carry expires: %#v", second)
	}
}

func TestXCleanUserAgentBrands(t *testing.T) {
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

func TestXServiceImportCookiesRejectsEmptyWithoutBrowser(t *testing.T) {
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
