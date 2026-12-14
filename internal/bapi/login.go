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
		q.c.passportURL+"/x/passport-login/web/qrcode/generate", nil)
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
	endpoint := q.c.passportURL + "/x/passport-login/web/qrcode/poll?qrcode_key=" + url.QueryEscape(key)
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
		// The poll answer carries the cross-domain login URL, and that URL's
		// query is the session: Bilibili hands SESSDATA back as parameters, not
		// only as Set-Cookie. Adopt them directly — the jar cannot be trusted
		// here, because the guest handshake planted its own SESSDATA on
		// .bilibili.com and cookiejar's per-host storage made the two
		// indistinguishable by name.
		adopted := false
		if w.Data.URL != "" {
			if sess, err := sessionFromLoginURL(w.Data.URL); err == nil {
				q.c.adopt(sess)
				adopted = true
			}
			// Also visit it: some confirmations only arrive as Set-Cookie.
			if _, err := q.c.raw(ctx, http.MethodGet, w.Data.URL, nil); err != nil && !adopted {
				return 0, fmt.Errorf("bilibili: finishing login: %w", err)
			}
		}
		if !adopted {
			// No session in the URL. The confirmation may still have set it as
			// a cookie on the passport host; read that host first, because a
			// name-based walk of the whole jar prefers the web host's guest
			// SESSDATA and would reinstall the wrong session.
			if got := q.c.jarAt(q.c.passportURL); len(got) > 0 {
				q.c.adopt(got)
				adopted = true
			}
		}
		if !adopted {
			q.c.reseedAllHosts()
		}
		// Persist immediately, before nav is consulted. The phone has confirmed
		// and the jar now holds a real session; a slow or disagreeing nav must
		// not throw it away, because the next `up` (or a restarted daemon) reads
		// this file. This is the fix for "login succeeded, up is still a
		// visitor": the session used to live only in the login process's
		// memory and vanished when it exited.
		if err := q.c.Save(); err != nil {
			return 0, fmt.Errorf("bilibili: save the confirmed session: %w", err)
		}
		// A guest SESSDATA is not a login, so confirm with nav when it answers
		// in time. nav lags the phone by a moment; wait for it in bounded steps
		// instead of writing off a session that nav accepts a second later.
		acct, diag, known := q.c.waitForNav(ctx)
		if acct.LoggedIn {
			q.c.SetAccount(acct)
			return QRConfirmed, nil
		}
		if known {
			// nav answered and said "not signed in": a guest cookie survived.
			return 0, fmt.Errorf("bilibili: the scan was confirmed but nav still sees a visitor (%s); "+
				"the session file is saved — try `golder-bilibili login` again", diag)
		}
		// nav could not be read: that is not a verdict on the session.
		return 0, fmt.Errorf("bilibili: the scan was confirmed and the session is saved, but nav could not be "+
			"read (%s); run `golder-bilibili up` and it will use the saved session", diag)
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

// navGrace is how long a freshly confirmed scan is given to appear in nav.
// The phone's confirmation reaches the session store before the API's nav view
// catches up, so a single immediate read is too early.
const navGrace = 8 * time.Second

// waitForNav asks nav who the session is, re-reading for up to navGrace. It
// returns the last reading and a description of it, so the caller can report
// exactly what nav said instead of contradicting it.
func (c *Client) waitForNav(ctx context.Context) (Account, string, bool) {
	deadline := time.Now().Add(navGrace)
	var last Account
	diag := "nav did not answer"
	known := false
	wait := 500 * time.Millisecond
	for {
		last, diag, known = c.ReadNav(ctx)
		if last.LoggedIn || time.Now().After(deadline) {
			return last, diag, known
		}
		select {
		case <-ctx.Done():
			return last, diag, known
		case <-time.After(wait):
			// Back off: eight seconds of half-second reads hammered nav 16
			// times right after a login, which is when risk control is most
			// likely to answer with something that is not JSON.
			if wait < 2*time.Second {
				wait *= 2
			}
		}
	}
}

// ReadNav asks nav who the session is. The third result says whether the answer
// was usable: false means the request failed or the body was not JSON, which is
// NOT the same as "not signed in". Conflating the two made a transient failure
// look like a permanent visitor and left the daemon stuck in it.
func (c *Client) ReadNav(ctx context.Context) (Account, string, bool) {
	raw, err := c.raw(ctx, http.MethodGet, c.apiBase+"/x/web-interface/nav", nil)
	if err != nil {
		return Account{}, "nav request failed: " + err.Error(), false
	}
	var w struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			IsLogin bool   `json:"isLogin"`
			Mid     int64  `json:"mid"`
			Uname   string `json:"uname"`
			// nav sends level_info as an object, not a number:
			// {"current_level":5,"current_min":0,...}. Declaring it as an int
			// made json.Unmarshal fail on every signed-in answer, and the error
			// was then reported as "nav answer was not JSON" — which is how a
			// perfectly valid session kept reading as a visitor.
			Level struct {
				CurrentLevel int `json:"current_level"`
			} `json:"level_info"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &w); err != nil {
		return Account{}, "nav answer did not decode: " + err.Error(), false
	}
	diag := fmt.Sprintf("code %d, %q, isLogin=%v", w.Code, strings.TrimSpace(w.Message), w.Data.IsLogin)
	if !w.Data.IsLogin {
		return Account{}, diag, true
	}
	return Account{LoggedIn: true, UserID: w.Data.Mid, Name: w.Data.Uname,
		Level: w.Data.Level.CurrentLevel}, diag, true
}

// VerifyLogin asks nav who the session belongs to. Failure is not an error:
// a visitor session is a normal state.
func (c *Client) VerifyLogin(ctx context.Context) Account {
	a, _, _ := c.ReadNav(ctx)
	return a
}

// sessionFromLoginURL pulls the session out of the crossDomain login URL.
//
// Bilibili answers the confirmation with a URL like
//
//	https://passport.biligame.com/x/passport-login/web/crossDomain?\
//	    DedeUserID=...&DedeUserID__ckMd5=...&Expires=...&SESSDATA=...&bili_jct=...&sid=...
//
// These are the session values themselves, URL-encoded. Taking them here is
// more reliable than scraping the jar: the guest handshake already put a
// SESSDATA on .bilibili.com, and cookiejar stores one cookie per host, so a
// per-name walk of the jar cannot tell the guest value from the real one.
func sessionFromLoginURL(raw string) ([]*http.Cookie, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("bilibili: parse login url: %w", err)
	}
	q := u.Query()
	// Only the query is a session. A URL without SESSDATA is a plain redirect
	// (Set-Cookie carries the session in that case) and is not an error here.
	names := []string{"SESSDATA", "bili_jct", "DedeUserID", "DedeUserID__ckMd5", "sid"}
	var out []*http.Cookie
	for _, name := range names {
		v := q.Get(name)
		if v == "" {
			continue
		}
		if name == "Expires" {
			continue
		}
		out = append(out, &http.Cookie{Name: name, Value: v, Path: "/"})
	}
	for _, name := range []string{"SESSDATA"} {
		if q.Get(name) == "" && len(out) == 0 {
			return nil, fmt.Errorf("bilibili: the login url carries no session")
		}
	}
	return out, nil
}

// adopt installs a session taken from the login URL on every host this client
// uses. The cookies are host-neutral by construction, so cookiejar accepts them
// for each domain.
func (c *Client) adopt(cs []*http.Cookie) {
	if len(cs) == 0 {
		return
	}
	// Expire same-named cookies on every host first. The guest handshake can
	// leave its own SESSDATA on .bilibili.com; cookiejar keeps both, and a
	// per-name walk (CookieString, used for the daemon handoff) would otherwise
	// keep whichever it met first — the guest value — and undo the login.
	c.expireNames(cs)
	c.seed(hostNeutral(cs))
	c.mu.Lock()
	c.loaded = true
	c.user = Account{}
	c.mu.Unlock()
}

// expireNames removes every jar copy of the named cookies by setting them to
// empty values in the past, which cookiejar honours as deletion.
func (c *Client) expireNames(cs []*http.Cookie) {
	now := time.Now()
	for _, host := range c.hosts() {
		u, err := url.Parse(host)
		if err != nil {
			continue
		}
		// Two deletions per name: a host-only cookie and a domain cookie.
		// cookiejar matches deletions on name+domain+path, so an expired
		// host-only cookie does not remove the guest SESSDATA that the home
		// page set for .bilibili.com.
		expired := make([]*http.Cookie, 0, len(cs)*2)
		for _, ck := range cs {
			expired = append(expired, &http.Cookie{
				Name: ck.Name, Value: "", Path: "/", MaxAge: -1,
				Expires: now.Add(-time.Hour),
			})
			expired = append(expired, &http.Cookie{
				Name: ck.Name, Value: "", Path: "/", Domain: ".bilibili.com",
				MaxAge: -1, Expires: now.Add(-time.Hour),
			})
		}
		c.http.Jar.SetCookies(u, expired)
	}
}
