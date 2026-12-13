package wbapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

// QRState is one step of Weibo's scan-login state machine.
type QRState int

const (
	QRWaiting   QRState = iota // not scanned yet
	QRScanned                  // scanned, waiting for the phone to confirm
	QRConfirmed                // confirmed; the jar now holds SUB
	QRExpired                  // code timed out
	QRCancelled                // dismissed on the phone
)

func (s QRState) String() string {
	switch s {
	case QRWaiting:
		return "等待扫码"
	case QRScanned:
		return "已扫码，请在手机端确认"
	case QRConfirmed:
		// The phone-side confirmation is done, but the session is only real
		// once weibo.com accepts it; the caller verifies before saying more.
		return "已确认，正在换取会话"
	case QRExpired:
		return "二维码已过期，请重新运行 login"
	case QRCancelled:
		return "已在手机端取消"
	}
	return fmt.Sprintf("未知状态 %d", int(s))
}

// QRLogin drives weibo.com's 扫码登录. The qrid the image endpoint returns is
// the whole payload: the code itself encodes a passport.weibo.cn URL with that
// qrid, which is what the terminal renders. The check endpoint uses the same
// cookie jar, because the confirmed session lands there as Set-Cookie.
type QRLogin struct {
	http *http.Client
	// base is the passport host; tests point it at a local server.
	base string
}

// NewQRLogin returns a scan flow with its own jar.
func NewQRLogin() (*QRLogin, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	return &QRLogin{http: &http.Client{Timeout: 20 * time.Second, Jar: jar}, base: passportURL}, nil
}

// Generate asks for a code and returns the qrid plus the payload to render.
func (q *QRLogin) Generate(ctx context.Context) (qrid, payload string, err error) {
	endpoint := passportURL + "/sso/v2/qrcode/image?entry=miniblog&size=180"
	body, err := q.get(ctx, http.MethodGet, endpoint, "https://passport.weibo.com/sso/signin")
	if err != nil {
		return "", "", err
	}
	var w struct {
		Retcode int `json:"retcode"`
		Data    struct {
			QRID string `json:"qrid"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &w); err != nil {
		return "", "", fmt.Errorf("weibo: decode qr image: %w", err)
	}
	if w.Retcode != 20000000 || w.Data.QRID == "" {
		return "", "", fmt.Errorf("weibo: the login page refused to issue a code (retcode %d)", w.Retcode)
	}
	// The QR image encodes this URL; deriving it from the qrid avoids decoding
	// the PNG and is exactly what the phone opens.
	payload = "https://passport.weibo.cn/signin/qrcode/scan?qr=" +
		url.QueryEscape(w.Data.QRID) + "&sinainternalbrowser=topnav&showmenu=0"
	return w.Data.QRID, payload, nil
}

// Poll checks the code once. On QRSignedIn it follows the URL the server
// returns, which is what actually plants the personal SUB cookie: the check
// endpoint only reports that the phone confirmed. Skipping the follow leaves
// a "successful" login with no session, which is exactly what the first
// implementation did.
func (q *QRLogin) Poll(ctx context.Context, qrid string) (QRState, error) {
	qy := url.Values{
		"entry": {"miniblog"}, "source": {""}, "url": {""},
		"qrid": {qrid}, "disp": {""}, "rid": {"getriderror"}, "ver": {"20250101"},
	}
	endpoint := q.base + "/sso/v2/qrcode/check?" + qy.Encode()
	body, err := q.get(ctx, http.MethodGet, endpoint, q.base+"/sso/signin")
	if err != nil {
		return 0, err
	}
	var w struct {
		Retcode int    `json:"retcode"`
		Msg     string `json:"msg"`
		Data    struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &w); err != nil {
		return 0, fmt.Errorf("weibo: decode qr check: %w", err)
	}
	switch w.Retcode {
	case 20000000:
		if w.Data.URL != "" {
			if _, err := q.get(ctx, http.MethodGet, w.Data.URL, q.base+"/sso/signin"); err != nil {
				return 0, fmt.Errorf("weibo: finishing login: %w", err)
			}
		}
		return QRConfirmed, nil
	case 50114001:
		return QRWaiting, nil
	case 50114002:
		return QRScanned, nil
	case 50114003:
		// The page renders this as "扫描成功"; the personal cookie arrives with
		// the URL of the next check, so keep polling rather than declaring
		// success here.
		return QRScanned, nil
	case 50114004, 50114015:
		if strings.Contains(w.Msg, "取消") {
			return QRCancelled, nil
		}
		return QRExpired, nil
	}
	return QRExpired, nil
}

// Cookie returns the jar's cookies in "k=v; k=v" form.
func (q *QRLogin) Cookie() string {
	seen := map[string]string{}
	for _, host := range []string{webBase, passportURL, "https://login.sina.com.cn"} {
		u, err := url.Parse(host)
		if err != nil {
			continue
		}
		for _, ck := range q.http.Jar.Cookies(u) {
			seen[ck.Name] = ck.Value
		}
	}
	parts := make([]string, 0, len(seen))
	for k, v := range seen {
		parts = append(parts, k+"="+v)
	}
	return strings.Join(parts, "; ")
}

func (q *QRLogin) get(ctx context.Context, method, endpoint, referer string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", referer)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	resp, err := q.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body := make([]byte, 0, 1<<16)
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		body = append(body, buf[:n]...)
		if err != nil {
			break
		}
		if len(body) > 1<<20 {
			break
		}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("weibo: login endpoint answered HTTP %d", resp.StatusCode)
	}
	return body, nil
}
