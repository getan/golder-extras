// Package bapi is the Bilibili web-API client: one cookie jar, WBI-signed
// requests, and the handful of endpoints a terminal viewer needs.
package bapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	userAgent   = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36"
	apiBase     = "https://api.bilibili.com"
	webBase     = "https://www.bilibili.com"
	passportURL = "https://passport.bilibili.com"
	vcBaseURL   = "https://api.vc.bilibili.com"
	minInterval = 350 * time.Millisecond

	// biliAppKey/biliAppSec are the published web credentials the site itself
	// ships in its bundle. They are not a secret of any person's account.
	biliAppKey = "4409e2ce8ffd12b8"
	biliAppSec = "59b43e04ad6965f34319062b478f83dd"
)

// PlaybackHeaders are the browser-shaped headers Bilibili's CDN requires for
// the signed DASH streams returned by PlayURL. The API client already sends
// them; mpv must send them too or the CDN answers 403 before audio-add runs.
func PlaybackHeaders() map[string]string {
	return map[string]string{
		"User-Agent": userAgent,
		"Referer":    webBase + "/",
	}
}

// ErrLoginRequired means the endpoint needs a personal session.
var ErrLoginRequired = errors.New("bilibili: sign-in required")

// Client owns one cookie jar. A visitor session (buvid3 etc.) is enough for
// popular/search/playurl at 480P; SESSDATA raises the quality ceiling.
type Client struct {
	dir  string
	http *http.Client

	// Endpoints are fields so a test can point one client at a local server.
	// Production always gets the constants: New is the only constructor callers
	// use, and nothing outside this package can reach these fields.
	apiBase     string
	webBase     string
	passportURL string
	vcBase      string

	mu     sync.Mutex
	last   time.Time
	user   Account
	loaded bool
	// fileSeen is the cookies.json modification time already loaded, so a
	// login that happens after this process started can be picked up.
	fileSeen time.Time
	// wbi keys are cached for the process; they rotate daily.
	mixin string
	mixAt time.Time
}

// Account is what the stored cookies say about the signed-in person.
type Account struct {
	LoggedIn bool   `json:"logged_in"`
	UserID   int64  `json:"user_id,omitempty"`
	Name     string `json:"name,omitempty"`
	Level    int    `json:"level,omitempty"`
}

// New returns a client whose session lives under dir.
func New(dir string) *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{
		dir:         dir,
		http:        &http.Client{Timeout: 25 * time.Second, Jar: jar},
		apiBase:     apiBase,
		webBase:     webBase,
		passportURL: passportURL,
		vcBase:      vcBaseURL,
	}
}

func (c *Client) cookiePath() string { return filepath.Join(c.dir, "cookies.json") }

// Load restores a saved jar. Missing means "visitor", not an error.
func (c *Client) Load(ctx context.Context) error {
	// Report a session file that exists but cannot be used. Silence here made
	// "logged in, yet every command says visitor" undiagnosable: the process
	// fell back to the visitor handshake and looked like a normal guest.
	path := c.cookiePath()
	info, statErr := os.Stat(path)
	if statErr != nil && !os.IsNotExist(statErr) {
		// Permission denied is not "no session": reporting it as a visitor
		// hides a real problem behind a normal-looking state.
		return fmt.Errorf("stat session %s: %w", path, statErr)
	}
	if statErr == nil {
		c.mu.Lock()
		c.fileSeen = info.ModTime()
		c.mu.Unlock()
		b, rerr := os.ReadFile(path)
		switch {
		case rerr != nil:
			return fmt.Errorf("read session %s: %w", path, rerr)
		case len(b) == 0:
			// A truncated file is not a session; keep going as a visitor, but
			// say so through the returned error's caller.
		default:
			var saved []*http.Cookie
			if jerr := json.Unmarshal(b, &saved); jerr != nil {
				return fmt.Errorf("parse session %s: %w", path, jerr)
			}
			if len(saved) > 0 {
				c.seed(saved)
				c.loaded = true
				return nil
			}
		}
	}
	if err := c.BootstrapVisitor(ctx); err != nil {
		return err
	}
	c.loaded = true
	return nil
}

// ReloadIfChanged picks up a session written after this process started.
//
// `login` runs in its own process and saves cookies.json; a daemon that only
// read the file at startup kept serving the visitor session it had loaded
// before the scan, so `up` showed a visitor even though the login succeeded.
// The modification time is the signal, and a missing file is not a change.
func (c *Client) ReloadIfChanged(ctx context.Context) (bool, error) {
	info, err := os.Stat(c.cookiePath())
	if err != nil {
		return false, nil
	}
	c.mu.Lock()
	seen := c.fileSeen
	c.mu.Unlock()
	if !seen.IsZero() && !info.ModTime().After(seen) {
		return false, nil
	}
	b, err := os.ReadFile(c.cookiePath())
	if err != nil {
		return false, nil
	}
	var saved []*http.Cookie
	if err := json.Unmarshal(b, &saved); err != nil || len(saved) == 0 {
		return false, nil
	}
	c.seed(saved)
	c.mu.Lock()
	c.fileSeen = info.ModTime()
	c.user = Account{}
	c.loaded = true
	c.mu.Unlock()
	return true, nil
}

func (c *Client) seed(saved []*http.Cookie) {
	for _, host := range c.hosts() {
		u, err := url.Parse(host)
		if err != nil {
			continue
		}
		c.http.Jar.SetCookies(u, hostNeutral(saved))
	}
}

// hosts lists every origin that shares the session cookie jar.
func (c *Client) hosts() []string {
	vc := c.vcBase
	if vc == "" {
		vc = vcBaseURL
	}
	return []string{c.webBase, c.apiBase, c.passportURL, "https://m.bilibili.com", vc}
}

// jarAt returns the cookies the jar would send to one origin.
func (c *Client) jarAt(origin string) []*http.Cookie {
	u, err := url.Parse(origin)
	if err != nil {
		return nil
	}
	return c.http.Jar.Cookies(u)
}

// hostNeutral strips the scope a cookie was collected with. cookiejar silently
// drops a cookie whose Domain does not match the URL it is being set for, so
// replanting a passport-scoped SESSDATA onto api.bilibili.com used to do
// nothing — the jar then sent no session, nav answered "not logged in", and a
// fresh scan looked worthless. Saving is unaffected: Save reads through
// CookieString, which already walks every host.
func hostNeutral(saved []*http.Cookie) []*http.Cookie {
	out := make([]*http.Cookie, 0, len(saved))
	for _, ck := range saved {
		cp := *ck
		cp.Domain = ""
		cp.Expires = time.Time{}
		cp.RawExpires = ""
		out = append(out, &cp)
	}
	return out
}

// reseedAllHosts copies whatever the jar has collected onto every host this
// client uses. A login flow leaves the session cookies scoped to
// passport.bilibili.com, while the API answers from api.bilibili.com; without
// this the fresh session looks like a visitor to every later call.
func (c *Client) reseedAllHosts() { c.seed(c.jarCookies()) }

// SetCookie installs a pasted "k=v; k=v" header.
func (c *Client) SetCookie(raw string) error {
	var cs []*http.Cookie
	for _, part := range strings.Split(raw, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok || k == "" {
			continue
		}
		cs = append(cs, &http.Cookie{Name: k, Value: v, Path: "/"})
	}
	if len(cs) == 0 {
		return fmt.Errorf("bilibili: no cookies in that string")
	}
	c.seed(cs)
	c.mu.Lock()
	c.loaded = true
	c.user = Account{}
	c.mu.Unlock()
	return nil
}

// Save writes the jar 0600; an empty jar is not written.
func (c *Client) Save() error {
	cs := c.jarCookies()
	if len(cs) == 0 {
		return nil
	}
	b, err := json.Marshal(cs)
	if err != nil {
		return err
	}
	if err := os.WriteFile(c.cookiePath(), b, 0o600); err != nil {
		return err
	}
	return os.Chmod(c.cookiePath(), 0o600)
}

func (c *Client) jarCookies() []*http.Cookie {
	seen := map[string]*http.Cookie{}
	for _, host := range c.hosts() {
		u, err := url.Parse(host)
		if err != nil {
			continue
		}
		for _, ck := range c.http.Jar.Cookies(u) {
			if _, dup := seen[ck.Name]; !dup {
				seen[ck.Name] = ck
			}
		}
	}
	out := make([]*http.Cookie, 0, len(seen))
	for _, ck := range seen {
		out = append(out, ck)
	}
	return out
}

// CookieString renders the jar as one header value.
func (c *Client) CookieString() string {
	cs := c.jarCookies()
	parts := make([]string, 0, len(cs))
	for _, ck := range cs {
		parts = append(parts, ck.Name+"="+ck.Value)
	}
	return strings.Join(parts, "; ")
}

func (c *Client) HasSession() bool {
	for _, ck := range c.jarCookies() {
		if ck.Name == "SESSDATA" && ck.Value != "" {
			return true
		}
	}
	return false
}

// CSRFToken returns bili_jct, required by Bilibili's write endpoints.
func (c *Client) CSRFToken() string {
	for _, ck := range c.jarCookies() {
		if ck.Name == "bili_jct" && ck.Value != "" {
			return ck.Value
		}
	}
	return ""
}

// Account reports the cached identity (no network).
func (c *Client) Account() Account {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.user
}

// SetAccount records a verified identity.
func (c *Client) SetAccount(a Account) {
	c.mu.Lock()
	c.user = a
	c.mu.Unlock()
}

// raw performs one request with the browser-shaped headers the API expects.
func (c *Client) raw(ctx context.Context, method, endpoint string, form url.Values) ([]byte, error) {
	if err := c.throttle(ctx); err != nil {
		return nil, err
	}
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", c.webBase+"/")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	// No Origin header: the signed search endpoint answers -101 "账号未登录"
	// when it is present, which the same signature without it does not. A
	// browser sends Origin only on cross-origin writes, not on these GETs.
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized:
		return nil, ErrLoginRequired
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable:
		return nil, fmt.Errorf("bilibili: rate limited (HTTP %d)", resp.StatusCode)
	default:
		return nil, fmt.Errorf("bilibili: HTTP %d", resp.StatusCode)
	}
	return raw, nil
}

// Do performs one JSON request and enforces the provider's code field.
func (c *Client) Do(ctx context.Context, method, endpoint string, form url.Values, out any) error {
	raw, err := c.raw(ctx, method, endpoint, form)
	if err != nil {
		return err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return fmt.Errorf("bilibili: empty response")
	}
	if trimmed[0] == '<' {
		return fmt.Errorf("bilibili: the endpoint answered HTML (risk control); retry later")
	}
	var env struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return fmt.Errorf("bilibili: decode envelope: %w", err)
	}
	switch env.Code {
	case 0:
	// -101 means "not signed in", which is the normal state for a visitor and
	// for the nav endpoint that issues the WBI keys. The body is still useful
	// (nav carries wbi_img and isLogin=false), so the caller decodes it and
	// decides; treating it as fatal made every signed call fail for a visitor.
	case -101:
	case -352:
		return fmt.Errorf("bilibili: risk control (-352); the session or network looks automated")
	case -412:
		return fmt.Errorf("bilibili: rate limited (-412); wait a minute")
	default:
		msg := strings.TrimSpace(env.Message)
		if msg == "" {
			msg = "(no message)"
		}
		return fmt.Errorf("bilibili: server returned %d: %s", env.Code, msg)
	}
	if err := json.Unmarshal(trimmed, out); err != nil {
		return fmt.Errorf("bilibili: decode response: %w", err)
	}
	return nil
}

func (c *Client) throttle(ctx context.Context) error {
	c.mu.Lock()
	wait := minInterval - time.Since(c.last)
	c.mu.Unlock()
	if wait > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
	c.mu.Lock()
	c.last = time.Now()
	c.mu.Unlock()
	return nil
}

// unmarshalEnvelope decodes a response that must already carry code 0. It is
// the raw-body variant used where Do's url.Values shape does not fit (the WBI
// key fetch reads nav, whose parameters are fixed).
func unmarshalEnvelope(raw []byte, out any) error {
	trimmed := bytes.TrimSpace(raw)
	var env struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return fmt.Errorf("bilibili: decode envelope: %w", err)
	}
	if env.Code != 0 {
		return fmt.Errorf("bilibili: server returned %d: %s", env.Code, strings.TrimSpace(env.Message))
	}
	if err := json.Unmarshal(trimmed, out); err != nil {
		return fmt.Errorf("bilibili: decode response: %w", err)
	}
	return nil
}

// BootstrapVisitor performs the handshake that gives an anonymous session a
// buvid3: finger/spi mints b_3/b_4, and the home page also sets buvid3. Both
// are tried because either alone has been enough to change risk behaviour on
// the playurl endpoint.
func (c *Client) BootstrapVisitor(ctx context.Context) error {
	raw, err := c.raw(ctx, http.MethodGet, c.apiBase+"/x/frontend/finger/spi", nil)
	if err == nil {
		var w struct {
			Data struct {
				B3 string `json:"b_3"`
				B4 string `json:"b_4"`
			} `json:"data"`
		}
		if unmarshalEnvelope(raw, &w) == nil {
			var cs []*http.Cookie
			if w.Data.B3 != "" {
				cs = append(cs, &http.Cookie{Name: "buvid3", Value: w.Data.B3, Path: "/", Domain: ".bilibili.com"})
			}
			if w.Data.B4 != "" {
				cs = append(cs, &http.Cookie{Name: "buvid4", Value: w.Data.B4, Path: "/", Domain: ".bilibili.com"})
			}
			if len(cs) > 0 {
				if u, uerr := url.Parse(c.webBase); uerr == nil {
					c.http.Jar.SetCookies(u, cs)
				}
			}
		}
	}
	// Warm the home page: it sets buvid3/bfe_id and the __dfp fingerprint that
	// later signed calls are checked against.
	_, _ = c.raw(ctx, http.MethodGet, c.webBase+"/", nil)
	if !c.HasVisitor() {
		return fmt.Errorf("bilibili: visitor handshake set no cookies")
	}
	return nil
}

// HasVisitor reports whether a visitor cookie is present.
func (c *Client) HasVisitor() bool {
	for _, ck := range c.jarCookies() {
		if ck.Name == "buvid3" && ck.Value != "" {
			return true
		}
	}
	return false
}
