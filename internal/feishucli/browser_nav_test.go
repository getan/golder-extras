package feishucli

import (
	"strings"
	"testing"
)

// The reported Feishu login URL lives on accounts.feishu.cn and carries the
// percent-encoded redirect_uri (...%2Fnext%2Fmessenger%2F...). It must never
// be mistaken for the messenger page nor navigated away from while the person
// is logging in (the old ensureMessenger logic refreshed it every 2 seconds).
const reportedLoginURL = "https://accounts.feishu.cn/accounts/page/login?app_id=1&idp_direct=3&no_trap=1&redirect_uri=https%3A%2F%2Fexample.feishu.cn%2Fnext%2Fmessenger%2F&force_use_feishu_login=1"

func TestIsFeishuLoginPage(t *testing.T) {
	cases := []struct {
		href string
		want bool
	}{
		{reportedLoginURL, true},
		{"https://example.feishu.cn/login", true},
		{"https://example.feishu.cn/login?redirect_uri=https%3A%2F%2Fexample.feishu.cn%2Fnext%2Fmessenger%2F", true},
		{"https://passport.feishu.cn/passport/login", true},
		{"https://accounts.feishu.cn/page/login", true},
		{"https://example.feishu.cn/next/messenger/", false},
		{"https://example.feishu.cn/next/calendar/", false},
		{"about:blank", false},
		{"", false},
	}
	for _, tt := range cases {
		if got := isFeishuLoginPage(tt.href); got != tt.want {
			t.Errorf("isFeishuLoginPage(%q) = %v, want %v", tt.href, got, tt.want)
		}
	}
}

// ensureMessenger must not navigate away from the reported login URL: the
// pure navigation decision it is built on must return false for it.
func TestEnsureMessengerSkipsLoginPage(t *testing.T) {
	if messengerNavigationNeeded(reportedLoginURL) {
		t.Fatal("a Feishu login page must not be navigated away from")
	}
	if messengerNavigationNeeded("https://example.feishu.cn/next/messenger/") {
		t.Fatal("an already-open messenger page must not be navigated")
	}
	if !messengerNavigationNeeded("about:blank") {
		t.Fatal("about:blank should be navigated to the messenger")
	}
	if !messengerNavigationNeeded("https://example.feishu.cn/next/calendar/") {
		t.Fatal("an unrelated page should be navigated to the messenger")
	}
}

// LoggedIn returns false on a login page (it checks isFeishuLoginPage before
// evaluating the page, and the in-page readiness check also rejects login
// URLs).
func TestLoggedInFalseOnLoginPage(t *testing.T) {
	if !isFeishuLoginPage(reportedLoginURL) {
		t.Fatal("LoggedIn must treat the reported login URL as not logged in")
	}
	for _, want := range []string{"/login", "/accounts/", "/passport", "/messenger"} {
		if !strings.Contains(messengerReadyJS, want) {
			t.Errorf("messengerReadyJS is missing the %q guard", want)
		}
	}
}

func TestReusablePageTarget(t *testing.T) {
	infos := []cdpTargetInfo{
		{TargetID: "ui", Type: "browser_ui", URL: "chrome://webui-toolbar.top-chrome/"},
		{TargetID: "feishu", Type: "page", URL: "https://example.feishu.cn/next/messenger/"},
		{TargetID: "blank", Type: "page", URL: "about:blank"},
	}
	if got := reusablePageTarget(infos); got != "feishu" {
		t.Fatalf("reusablePageTarget(feishu+blank) = %q, want feishu", got)
	}
	if got := reusablePageTarget(infos[2:]); got != "blank" {
		t.Fatalf("reusablePageTarget(blank) = %q, want blank", got)
	}
	if got := reusablePageTarget(infos[:1]); got != "" {
		t.Fatalf("reusablePageTarget(no page) = %q, want empty", got)
	}
	if got := reusablePageTarget([]cdpTargetInfo{{TargetID: "idp", Type: "page", URL: "https://accounts.doubao.com/oauth"}}); got != "" {
		t.Fatalf("reusablePageTarget(unrelated page) = %q, want empty", got)
	}
}

func TestNavigatedReadyState(t *testing.T) {
	cases := []struct {
		ready, href string
		want        bool
	}{
		{"interactive", "https://example.feishu.cn/next/messenger/", true},
		{"complete", "https://example.feishu.cn/next/messenger/", true},
		{"loading", "https://example.feishu.cn/next/messenger/", false},
		{"complete", "about:blank", false},
		{"interactive", "chrome://newtab/", false},
		{"interactive", "", false},
	}
	for _, tt := range cases {
		if got := navigated(tt.ready, tt.href); got != tt.want {
			t.Errorf("navigated(%q, %q) = %v, want %v", tt.ready, tt.href, got, tt.want)
		}
	}
}
