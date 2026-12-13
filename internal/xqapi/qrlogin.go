package xqapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

// QRState is one step of the scan-login state machine Xueqiu's page uses.
type QRState int

const (
	QRWaiting   QRState = 0 // page shown, nothing scanned yet
	QRScanned   QRState = 1 // the phone opened the code
	QRConfirmed QRState = 2 // the phone pressed 确认登录
	QRCancelled QRState = 3 // the person dismissed it
	QRExpired   QRState = 4 // the code timed out
	QRLoggedIn  QRState = 5 // session issued; the cookie jar now holds it
)

// String names a state for the terminal. Unknown values are printed as
// numbers, because a new server-side state should not crash a login.
func (s QRState) String() string {
	switch s {
	case QRWaiting:
		return "等待扫码"
	case QRScanned:
		return "已扫码，请在手机端确认"
	case QRConfirmed:
		return "已确认"
	case QRCancelled:
		return "已在手机端取消"
	case QRExpired:
		return "二维码已过期，请重新运行 login"
	case QRLoggedIn:
		return "登录成功"
	}
	return fmt.Sprintf("未知状态 %d", int(s))
}

// QRLogin is the terminal equivalent of the page's 二维码登录 tab.
//
// Two details are easy to miss and both were found by probing:
//   - the endpoint answers 400 unless a device_id cookie is present, even
//     though the page never asks for one explicitly;
//   - the session arrives as Set-Cookie on the *poll* response, so the cookie
//     jar must be the same one used for generation.
type QRLogin struct {
	http *http.Client
	base string
}

// NewQRLogin returns a login flow with an isolated cookie jar.
func NewQRLogin() (*QRLogin, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	device, err := randomID()
	if err != nil {
		return nil, err
	}
	base, _ := url.Parse("https://www.xueqiu.com")
	jar.SetCookies(base, []*http.Cookie{{Name: "device_id", Value: device, Path: "/"}})
	return &QRLogin{
		http: &http.Client{Timeout: 20 * time.Second, Jar: jar},
		base: "https://www.xueqiu.com",
	}, nil
}

// randomID is 32 hex characters, the shape the page's device_id has.
func randomID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", b), nil
}

// Generate asks for a login code. The returned URL is what the QR renders.
func (q *QRLogin) Generate(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.base+"/snowman/provider/generate-qr-code", nil)
	if err != nil {
		return "", err
	}
	q.common(req)
	var out struct {
		Success bool `json:"success"`
		Data    struct {
			QRCode string `json:"qr_code"`
		} `json:"data"`
	}
	if err := q.do(req, &out); err != nil {
		return "", err
	}
	if !out.Success || out.Data.QRCode == "" {
		return "", fmt.Errorf("xueqiu: the login page refused to issue a code")
	}
	return out.Data.QRCode, nil
}

// Poll checks the code once. A non-zero state means the code is spent.
func (q *QRLogin) Poll(ctx context.Context, code string) (QRState, error) {
	u := q.base + "/snowman/provider/query-qr-code-state?code=" + url.QueryEscape(code)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	q.common(req)
	var out struct {
		Success bool `json:"success"`
		Data    struct {
			Status int `json:"status"`
		} `json:"data"`
	}
	if err := q.do(req, &out); err != nil {
		return 0, err
	}
	return QRState(out.Data.Status), nil
}

// Cookie returns the session cookie the jar collected, in the "k=v; k=v" form
// the rest of the client stores. It is only meaningful after QRLoggedIn.
func (q *QRLogin) Cookie() string {
	u, _ := url.Parse(q.base)
	var parts []string
	for _, c := range q.http.Jar.Cookies(u) {
		parts = append(parts, c.Name+"="+c.Value)
	}
	return strings.Join(parts, "; ")
}

// Code extracts the code parameter from the scan URL, which is what the poll
// endpoint takes.
func (q *QRLogin) Code(scanURL string) (string, error) {
	u, err := url.Parse(scanURL)
	if err != nil {
		return "", err
	}
	code := u.Query().Get("code")
	if code == "" {
		return "", fmt.Errorf("xueqiu: the scan URL has no code")
	}
	return code, nil
}

func (q *QRLogin) common(req *http.Request) {
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", q.base+"/u/login/")
	req.Header.Set("Origin", q.base)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
}

func (q *QRLogin) do(req *http.Request, out any) error {
	resp, err := q.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("xueqiu: login endpoint answered HTTP %d", resp.StatusCode)
	}
	// The endpoint wraps errors in {"success":false,"message":…}.
	var probe struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &probe)
	if !probe.Success && probe.Message != "" {
		return fmt.Errorf("xueqiu: %s", probe.Message)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	return dec.Decode(out)
}
