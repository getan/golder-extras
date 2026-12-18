package feishucli

import (
	"strings"
	"testing"
)

func TestChromeLaunchArgs(t *testing.T) {
	headless := chromeLaunchArgs("/tmp/profile", true)
	if len(headless) == 0 || headless[len(headless)-1] != "about:blank" {
		t.Fatalf("headless args must end with about:blank: %v", headless)
	}
	if !containsArg(headless, "--headless=new") {
		t.Fatalf("headless args missing --headless=new: %v", headless)
	}
	for _, want := range []string{"--user-data-dir=/tmp/profile", "--window-size=1280,900", "--remote-debugging-port=0"} {
		if !containsArg(headless, want) {
			t.Errorf("headless args missing %q: %v", want, headless)
		}
	}

	headed := chromeLaunchArgs("/tmp/profile", false)
	if len(headed) == 0 || headed[len(headed)-1] != "about:blank" {
		t.Fatalf("headed args must end with about:blank: %v", headed)
	}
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

func TestPureUserAgentAndBrands(t *testing.T) {
	native := "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 " +
		"(KHTML, like Gecko) HeadlessChrome/150.0.0.0 Safari/537.36"
	ua := pureUserAgent(native)
	if strings.Contains(ua, "HeadlessChrome") || !strings.Contains(ua, "Chrome/150.0.0.0") {
		t.Fatalf("pureUserAgent(%q) = %q", native, ua)
	}
	if got := pureUserAgent("Mozilla/5.0 Chrome/150.0.0.0"); got != "Mozilla/5.0 Chrome/150.0.0.0" {
		t.Fatalf("pureUserAgent changed a normal UA: %q", got)
	}

	brands := cleanUserAgentBrands([]userAgentBrand{
		{Brand: "HeadlessChrome", Version: "150"},
		{Brand: "Chromium", Version: "150"},
		{Brand: "Not A Brand", Version: "24"},
		{Brand: "", Version: "1"},
	})
	if len(brands) != 2 || brands[0].Brand != "Chromium" || brands[1].Brand != "Not A Brand" {
		t.Fatalf("cleanUserAgentBrands = %+v", brands)
	}
}
