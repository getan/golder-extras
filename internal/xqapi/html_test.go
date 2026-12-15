package xqapi

import (
	"strings"
	"testing"
)

// The WAF's page must name itself and tell the person what to do; the raw
// "invalid character '<'" told them nothing.
func TestHTMLResponseErrorNamesSecurityVerification(t *testing.T) {
	err := htmlResponseError([]byte(
		`<html><head><title>Security Verification</title></head><body></body></html>`))
	for _, want := range []string{"Security Verification", "xueqiu.com", "login"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not mention %q", err, want)
		}
	}
}

func TestHTMLResponseErrorKeepsOtherTitles(t *testing.T) {
	err := htmlResponseError([]byte(`<html><title>登录 - 雪球</title></html>`))
	if !strings.Contains(err.Error(), "登录 - 雪球") {
		t.Fatalf("error %q lost the page title", err)
	}
}
