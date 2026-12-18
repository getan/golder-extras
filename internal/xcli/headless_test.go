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

func TestXChromeLaunchArgsProxy(t *testing.T) {
	args := chromeLaunchArgsWithProxy("/tmp/x-profile", true, "http://127.0.0.1:7897")
	if !containsArg(args, "--proxy-server=http://127.0.0.1:7897") {
		t.Fatalf("proxy args missing --proxy-server: %v", args)
	}
	if !containsArg(args, "--headless=new") {
		t.Fatalf("proxy args missing --headless=new: %v", args)
	}
	plain := chromeLaunchArgsWithProxy("/tmp/x-profile", false, "")
	for _, arg := range plain {
		if strings.HasPrefix(arg, "--proxy-server=") {
			t.Fatalf("empty proxy must not add --proxy-server: %v", plain)
		}
	}
}

func TestXChromeProxyPrefersExplicitAndGOLDERProxy(t *testing.T) {
	t.Setenv("GOLDER_X_PROXY", "http://127.0.0.1:9999")
	t.Setenv("GOLDER_PROXY", "http://127.0.0.1:7897")
	if got := ChromeProxy(); got != "http://127.0.0.1:9999" {
		t.Fatalf("ChromeProxy = %q, want GOLDER_X_PROXY override", got)
	}
	t.Setenv("GOLDER_X_PROXY", "")
	if got := ChromeProxy(); got != "http://127.0.0.1:7897" {
		t.Fatalf("ChromeProxy = %q, want GOLDER_PROXY fallback", got)
	}
}

func TestXNavigatedAcceptsInteractiveAndComplete(t *testing.T) {
	cases := []struct {
		ready, href string
		want        bool
	}{
		{"interactive", "https://x.com/login", true},
		{"complete", "https://x.com/home", true},
		{"loading", "https://x.com/login", false},
		{"complete", "about:blank", false},
		{"complete", "", false},
	}
	for _, tt := range cases {
		if got := navigated(tt.ready, tt.href); got != tt.want {
			t.Errorf("navigated(%q, %q) = %v, want %v", tt.ready, tt.href, got, tt.want)
		}
	}
}

func TestXChromePrivacyArgsDisableNonProxiedWebRTC(t *testing.T) {
	const want = "--force-webrtc-ip-handling-policy=disable_non_proxied_udp"
	args := chromeLaunchArgsWithProxy("/tmp/x-profile", false, "")
	if !containsArg(args, want) {
		t.Fatalf("chrome args missing WebRTC non-proxied UDP policy: %v", args)
	}
	if !containsArg(ChromePrivacyArgs(), want) {
		t.Fatalf("ChromePrivacyArgs = %v, missing %s", ChromePrivacyArgs(), want)
	}
}

func TestXChromeCandidatesPreferBrave(t *testing.T) {
	defaults := xChromeDefaults()
	if len(defaults) == 0 || defaults[0] != "/Applications/Brave Browser.app/Contents/MacOS/Brave Browser" {
		t.Fatalf("X chrome defaults must start with Brave: %v", defaults)
	}
	braveIdx, chromiumIdx := -1, -1
	for i, candidate := range defaults {
		if strings.Contains(candidate, "Brave Browser") && braveIdx < 0 {
			braveIdx = i
		}
		if strings.Contains(candidate, "Chromium.app") || candidate == "chromium" {
			if chromiumIdx < 0 {
				chromiumIdx = i
			}
		}
	}
	if braveIdx < 0 || chromiumIdx < 0 || braveIdx > chromiumIdx {
		t.Fatalf("Brave must be preferred over Chromium: brave index=%d chromium index=%d", braveIdx, chromiumIdx)
	}
	t.Setenv("GOLDER_X_CHROME", "/custom/chrome")
	candidates := xChromeCandidates()
	if len(candidates) == 0 || candidates[0] != "/custom/chrome" {
		t.Fatalf("GOLDER_X_CHROME override must stay first: %v", candidates)
	}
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
