package bapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// QRState is one step of Bilibili's scan-login state machine.
type QRState int

const (
	QRWaiting   QRState = iota // 86101 not scanned
	QRScanned                  // 86090 scanned, not confirmed
	QRConfirmed                // 0 confirmed; the cookie jar now holds SESSDATA
	QRExpired                  // 86038 code timed out
)

func (s QRState) String() string {
	switch s {
	case QRWaiting:
		return "等待扫码"
	case QRScanned:
		return "已扫码，请在手机端确认"
	case QRConfirmed:
		return "已确认，正在建立会话"
	case QRExpired:
		return "二维码已过期"
	}
	return fmt.Sprintf("未知状态 %d", int(s))
}

// QRLogin drives passport's scan-login flow.
type QRLogin struct {
	c *Client
}

// NewQRLogin starts a scan flow on the client's jar: the confirmation sets
// SESSDATA on the same jar the rest of the client uses.
func (c *Client) NewQRLogin() *QRLogin { return &QRLogin{c: c} }

// Generate returns the qrcode key and the URL the code should encode.
func (q *QRLogin) Generate(ctx context.Context) (key, payload string, err error) {
	raw, err := q.c.raw(ctx, http.MethodGet,
		passportURL+"/x/passport-login/web/qrcode/generate", nil)
	if err != nil {
		return "", "", fmt.Errorf("bilibili: qr generate: %w", err)
	}
	var w struct {
		Code int `json:"code"`
		Data struct {
			Key string `json:"qrcode_key"`
			URL string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &w); err != nil {
		return "", "", fmt.Errorf("bilibili: decode qr generate: %w", err)
	}
	if w.Code != 0 || w.Data.Key == "" {
		return "", "", fmt.Errorf("bilibili: qr generate refused (code %d)", w.Code)
	}
	return w.Data.Key, w.Data.URL, nil
}

// Poll checks the code once. A confirmation is only reported as QRConfirmed
// when the jar actually holds SESSDATA: the poll can answer code 0 with the
// session delivered on a redirect the jar has not followed yet.
func (q *QRLogin) Poll(ctx context.Context, key string) (QRState, error) {
	endpoint := passportURL + "/x/passport-login/web/qrcode/poll?qrcode_key=" + url.QueryEscape(key)
	raw, err := q.c.raw(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, fmt.Errorf("bilibili: qr poll: %w", err)
	}
	var w struct {
		Code int `json:"code"`
		Data struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			URL     string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &w); err != nil {
		return 0, fmt.Errorf("bilibili: decode qr poll: %w", err)
	}
	if w.Code != 0 {
		return 0, fmt.Errorf("bilibili: qr poll refused (code %d)", w.Code)
	}
	switch w.Data.Code {
	case 0:
		// Visit the cross-domain URL unconditionally. It is what swaps the
		// visitor cookie for the personal one, and the poll answer only carries
		// it on the first confirmation. Gating this on !HasSession() was the
		// login bug: the visitor bootstrap leaves a SESSDATA in the jar (a
		// guest session), so HasSession() was already true and the URL was
		// never visited. The daemon then received the guest cookie and nav
		// refused it with "the cookie was not accepted".
		if w.Data.URL != "" {
			if _, err := q.c.raw(ctx, http.MethodGet, w.Data.URL, nil); err != nil {
				return 0, fmt.Errorf("bilibili: finishing login: %w", err)
			}
		}
		// passport scopes the session cookies to its own host; nav is answered
		// by api.bilibili.com, which cannot see them. Replant what the jar
		// collected onto every host this client talks to, exactly as seeding a
		// pasted cookie does, before asking nav who we are.
		q.c.reseedAllHosts()
		// A guest SESSDATA is not a login. Ask nav who the session is; only a
		// real account counts as confirmed. Allow a moment for the account
		// binding to settle instead of failing on the first read.
		var acct Account
		for i := 0; i < 3; i++ {
			acct = q.c.VerifyLogin(ctx)
			if acct.LoggedIn {
				break
			}
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-time.After(400 * time.Millisecond):
			}
		}
		if !acct.LoggedIn {
			if !q.c.HasSession() {
				return 0, fmt.Errorf("bilibili: the scan was confirmed but no cookie was issued; try again")
			}
			return 0, fmt.Errorf("bilibili: the scan was confirmed but the session is still a visitor; " +
				"confirm on the phone, then retry login")
		}
		return QRConfirmed, nil
	case 86101:
		return QRWaiting, nil
	case 86090:
		return QRScanned, nil
	case 86038:
		return QRExpired, nil
	default:
		msg := strings.TrimSpace(w.Data.Message)
		return 0, fmt.Errorf("bilibili: unexpected qr status %d: %s", w.Data.Code, msg)
	}
}

// LoginFromCookie accepts a browser cookie header and verifies it against nav.
func (c *Client) LoginFromCookie(ctx context.Context, raw string) (Account, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Account{}, fmt.Errorf("bilibili: cookie is empty")
	}
	if !strings.Contains(raw, "SESSDATA=") {
		return Account{}, fmt.Errorf("bilibili: the cookie must contain SESSDATA")
	}
	if err := c.SetCookie(raw); err != nil {
		return Account{}, err
	}
	a := c.VerifyLogin(ctx)
	if !a.LoggedIn {
		return Account{}, fmt.Errorf("bilibili: the cookie was not accepted")
	}
	if err := c.Save(); err != nil {
		return a, err
	}
	return a, nil
}

// VerifyLogin asks nav who the session belongs to. Failure is not an error:
// a visitor session is a normal state.
func (c *Client) VerifyLogin(ctx context.Context) Account {
	raw, err := c.raw(ctx, http.MethodGet, apiBase+"/x/web-interface/nav", nil)
	if err != nil {
		return Account{}
	}
	var w struct {
		Data struct {
			IsLogin bool   `json:"isLogin"`
			Mid     int64  `json:"mid"`
			Uname   string `json:"uname"`
			Level   int    `json:"level_info"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &w); err != nil || !w.Data.IsLogin {
		return Account{}
	}
	return Account{LoggedIn: true, UserID: w.Data.Mid, Name: w.Data.Uname,
		Level: w.Data.Level}
}
