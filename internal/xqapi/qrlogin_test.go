package xqapi

import "testing"

func TestQRStateString(t *testing.T) {
	for state, want := range map[QRState]string{
		QRWaiting:   "等待扫码",
		QRScanned:   "已扫码，请在手机端确认",
		QRLoggedIn:  "登录成功",
		QRExpired:   "二维码已过期，请重新运行 login",
		QRState(99): "未知状态 99",
	} {
		if got := state.String(); got != want {
			t.Errorf("QRState(%d).String() = %q, want %q", state, got, want)
		}
	}
}

// TestQRCodeExtraction pins the shape the server actually returns:
// https://xueqiu.com/third_party_app_scan_code?src=0&code=…
func TestQRCodeExtraction(t *testing.T) {
	q, err := NewQRLogin()
	if err != nil {
		t.Fatal(err)
	}
	code, err := q.Code("https://xueqiu.com/third_party_app_scan_code?src=0&code=abc123")
	if err != nil || code != "abc123" {
		t.Fatalf("Code = %q, %v", code, err)
	}
	if _, err := q.Code("https://xueqiu.com/third_party_app_scan_code?src=0"); err == nil {
		t.Fatal("a scan URL without a code should fail")
	}
}

func TestNormalizeCookieForScan(t *testing.T) {
	got := normalizeCookie(" Cookie: xq_a_token=abc; u=1\n")
	if got != "xq_a_token=abc; u=1" {
		t.Fatalf("normalizeCookie = %q", got)
	}
}
