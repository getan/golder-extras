// Package xqapi is a thin client over Xueqiu's web API.
//
// Xueqiu has no public developer API: these are the endpoints its own web
// client calls, authenticated by the session cookie a person gets by logging
// in at xueqiu.com. The client therefore stores a cookie, not an API key, and
// reports "login required" instead of inventing a second identity.
package xqapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	userAgent   = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/133.0.0.0 Safari/537.36"
	referer     = "https://xueqiu.com/"
	homeURL     = "https://xueqiu.com/hq"
	minInterval = 300 * time.Millisecond
)

// ErrLoginRequired means the stored cookie has no usable session. Xueqiu uses
// 400016 for this; the client maps it to one sentinel so callers can say
// "paste a fresh cookie" instead of echoing a provider code.
var ErrLoginRequired = errors.New("xueqiu: login required (cookie missing or expired)")

// Client owns one cookie and one HTTP client. Requests are throttled so a
// watchlist refresh does not trip the provider's 503 limiter.
type Client struct {
	dir  string
	http *http.Client

	mu     sync.Mutex
	last   time.Time
	cookie string
	// verified is the last answer to "can a personal endpoint be read", and
	// checkedAt bounds how stale it may be. It is cached because status is
	// polled and the check costs a request.
	verified  bool
	checkedAt time.Time

	// bootMu serializes the homepage visit; bootstrapped records that it ran
	// (or is cleared to force a fresh one after a rotated token).
	bootMu       sync.Mutex
	bootstrapped bool
}

// New returns a client whose cookie lives under dir.
func New(dir string) *Client {
	return &Client{dir: dir, http: newHTTPClient(nil)}
}

func (c *Client) cookiePath() string { return filepath.Join(c.dir, "cookies.json") }

// Load restores the saved cookie. A missing file falls back to an anonymous
// session, which is enough for quotes but not for kline, search or anything
// personal; the UI says so rather than failing.
func (c *Client) Load() error {
	b, err := os.ReadFile(c.cookiePath())
	if err == nil && len(bytes.TrimSpace(b)) > 0 {
		if raw := parseCookieFile(b); raw != "" {
			c.SetCookie(raw)
			return nil
		}
	}
	return c.BootstrapAnonymous(context.Background())
}

// parseCookieFile accepts both the JSON the login command writes and a raw
// "k=v; k=v" line a person may have pasted by hand.
func parseCookieFile(b []byte) string {
	var saved struct {
		Cookie string `json:"cookie"`
	}
	if json.Unmarshal(b, &saved) == nil && strings.TrimSpace(saved.Cookie) != "" {
		return normalizeCookie(saved.Cookie)
	}
	return normalizeCookie(string(b))
}

// CookieFromFile is parseCookieFile for callers outside the package (the CLI
// stores the cookie, the daemon reads it back without decoding JSON twice).
func CookieFromFile(b []byte) string { return parseCookieFile(b) }

func normalizeCookie(raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "Cookie:")
	raw = strings.TrimSpace(raw)
	raw = strings.ReplaceAll(raw, "\n", "; ")
	return strings.TrimSpace(raw)
}

// SetCookie installs a cookie string in memory.
func (c *Client) SetCookie(raw string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cookie = normalizeCookie(raw)
}

// Save writes the cookie 0600.
func (c *Client) Save() error {
	c.mu.Lock()
	raw := c.cookie
	c.mu.Unlock()
	if raw == "" {
		return fmt.Errorf("no cookie to save")
	}
	b, err := json.Marshal(struct {
		Cookie string `json:"cookie"`
	}{Cookie: raw})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(c.cookiePath(), b, 0o600)
}

func (c *Client) cookieHeader() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cookie
}

// HasSession reports whether any session exists (anonymous or personal).
func (c *Client) HasSession() bool { return strings.Contains(c.cookieHeader(), "xq_a_token=") }

// LoggedIn reports the last verified answer. Anonymous sessions also receive a
// `u` cookie, so the cookie string alone cannot tell them apart; only a
// personal-only endpoint can.
func (c *Client) LoggedIn() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.verified
}

// VerifyLogin reads one endpoint that requires a personal session and caches
// the answer. It is the authority behind LoggedIn; callers use it after login
// and after a cookie is replaced.
func (c *Client) VerifyLogin(ctx context.Context) bool {
	c.mu.Lock()
	if time.Since(c.checkedAt) < 2*time.Minute {
		ok := c.verified
		c.mu.Unlock()
		return ok
	}
	c.mu.Unlock()
	_, err := c.WatchGroups(ctx)
	ok := err == nil
	c.mu.Lock()
	c.verified, c.checkedAt = ok, time.Now()
	c.mu.Unlock()
	return ok
}

// BootstrapAnonymous visits the homepage and keeps the cookies it hands out.
// With an existing cookie the visit also refreshes acw_tc and any rotated
// xq_a_token, which the JSON endpoints require: a direct API call with only
// the stored token answers 400016 even when the session is still valid.
func (c *Client) BootstrapAnonymous(ctx context.Context) error {
	c.bootMu.Lock()
	defer c.bootMu.Unlock()
	return c.bootstrapLocked(ctx)
}

// ensureBootstrapped runs the homepage visit once before the first API call.
func (c *Client) ensureBootstrapped(ctx context.Context) error {
	c.bootMu.Lock()
	defer c.bootMu.Unlock()
	c.mu.Lock()
	done := c.bootstrapped
	c.mu.Unlock()
	if done {
		return nil
	}
	return c.bootstrapLocked(ctx)
}

func (c *Client) bootstrapLocked(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, homeURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	if ck := c.cookieHeader(); ck != "" {
		req.Header.Set("Cookie", ck)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("xueqiu: bootstrap: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("xueqiu: bootstrap: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("xueqiu: bootstrap: http %d", resp.StatusCode)
	}
	if b := bytes.TrimSpace(raw); len(b) > 0 && b[0] == '<' {
		if strings.EqualFold(htmlPageTitle(b), "Security Verification") {
			return htmlResponseError(b)
		}
	}
	merged := mergeSetCookies(c.cookieHeader(), resp)
	if !strings.Contains(merged, "xq_a_token=") {
		return fmt.Errorf("xueqiu: bootstrap did not issue xq_a_token")
	}
	c.SetCookie(merged)
	_ = c.Save()
	c.mu.Lock()
	c.bootstrapped = true
	c.mu.Unlock()
	return nil
}

// mergeResponseCookies keeps rotated cookies (xq_a_token, acw_tc) in memory
// and on disk so the next refresh does not fall back to a stale token.
func (c *Client) mergeResponseCookies(resp *http.Response) {
	before := c.cookieHeader()
	merged := mergeSetCookies(before, resp)
	if merged != before {
		c.SetCookie(merged)
		_ = c.Save()
	}
}

func (c *Client) throttle(ctx context.Context) error {
	c.mu.Lock()
	wait := time.Until(c.last.Add(minInterval))
	if wait < 0 {
		wait = 0
	}
	c.last = time.Now().Add(wait)
	c.mu.Unlock()
	if wait == 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(wait):
		return nil
	}
}

// Do performs one request and decodes the JSON answer into out (when non-nil).
// A 503 is retried once: the provider uses it for short rate limits.
func (c *Client) Do(ctx context.Context, method, endpoint string, form url.Values, out any) error {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		lastErr = c.doOnce(ctx, method, endpoint, form, out)
		if lastErr == nil || !errors.Is(lastErr, errRateLimited) {
			return lastErr
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return lastErr
}

// DoText fetches a page and returns its body as text. The post page is the
// only place the full body of a long post is available: the JSON status
// endpoints answer 400016 for it, and the feed ships a summary.
func (c *Client) DoText(ctx context.Context, endpoint string) (string, error) {
	if err := c.ensureBootstrapped(ctx); err != nil {
		return "", err
	}
	if err := c.throttle(ctx); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", referer)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	if ck := c.cookieHeader(); ck != "" {
		req.Header.Set("Cookie", ck)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("xueqiu: %w", err)
	}
	defer resp.Body.Close()
	c.mergeResponseCookies(resp)
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", fmt.Errorf("xueqiu: read: %w", err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return "", ErrLoginRequired
	case http.StatusNotFound:
		return "", fmt.Errorf("xueqiu: post page not found")
	default:
		return "", fmt.Errorf("xueqiu: http %d: %s", resp.StatusCode, snippet(raw))
	}
	return string(raw), nil
}

var errRateLimited = errors.New("xueqiu: rate limited")

// doOnce bootstraps once, then retries a login-required answer once after a
// fresh homepage visit (the token rotates during the day).
func (c *Client) doOnce(ctx context.Context, method, endpoint string, form url.Values, out any) error {
	if err := c.ensureBootstrapped(ctx); err != nil {
		return err
	}
	err := c.doOnceRaw(ctx, method, endpoint, form, out)
	if err == nil || !errors.Is(err, ErrLoginRequired) {
		return err
	}
	c.mu.Lock()
	c.bootstrapped = false
	c.mu.Unlock()
	if berr := c.ensureBootstrapped(ctx); berr != nil {
		return err
	}
	return c.doOnceRaw(ctx, method, endpoint, form, out)
}

func (c *Client) doOnceRaw(ctx context.Context, method, endpoint string, form url.Values, out any) error {
	if err := c.throttle(ctx); err != nil {
		return err
	}
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", referer)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	if ck := c.cookieHeader(); ck != "" {
		req.Header.Set("Cookie", ck)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("xueqiu: %w", err)
	}
	defer resp.Body.Close()
	c.mergeResponseCookies(resp)
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("xueqiu: read: %w", err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrLoginRequired
	case http.StatusServiceUnavailable, http.StatusTooManyRequests:
		return errRateLimited
	default:
		return fmt.Errorf("xueqiu: http %d: %s", resp.StatusCode, snippet(raw))
	}
	if b := bytes.TrimSpace(raw); len(b) > 0 && b[0] == '<' {
		return htmlResponseError(b)
	}
	if err := checkEnvelope(raw); err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("xueqiu: decode: %w", err)
	}
	return nil
}

// htmlResponseError turns an HTML answer (login wall, captcha, risk control)
// into a message that names the page instead of a raw JSON decode failure.
func htmlResponseError(raw []byte) error {
	title := htmlPageTitle(raw)
	if strings.EqualFold(title, "Security Verification") {
		return fmt.Errorf("xueqiu: 雪球要求安全验证（Security Verification）：请在这台机器的浏览器打开 https://xueqiu.com 完成验证，然后执行 golder-xueqiu login 重新登录（或稍后重试）")
	}
	if title != "" {
		return fmt.Errorf("xueqiu: the endpoint answered an HTML page (%q) instead of JSON; the session may have expired or the request was blocked", title)
	}
	return fmt.Errorf("xueqiu: the endpoint answered HTML instead of JSON; the session may have expired or the request was blocked")
}

// htmlPageTitle extracts and unescapes a page's <title>.
func htmlPageTitle(raw []byte) string {
	s := string(raw)
	if i := strings.Index(strings.ToLower(s), "<title"); i >= 0 {
		if j := strings.Index(s[i:], ">"); j >= 0 {
			rest := s[i+j+1:]
			if k := strings.Index(strings.ToLower(rest), "</title>"); k >= 0 {
				return strings.TrimSpace(html.UnescapeString(rest[:k]))
			}
		}
	}
	return ""
}

// checkEnvelope turns the provider's several error shapes into one error.
// Success answers use error_code 0, or code 200 with success=true.
func checkEnvelope(raw []byte) error {
	var env struct {
		ErrorCode        json.RawMessage `json:"error_code"`
		ErrorDescription string          `json:"error_description"`
		Code             json.RawMessage `json:"code"`
		Message          string          `json:"message"`
		Success          *bool           `json:"success"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil // not every endpoint answers JSON; the caller's decode reports it
	}
	if v, ok := num(env.ErrorCode); ok && v != 0 {
		if v == 400016 {
			return ErrLoginRequired
		}
		return fmt.Errorf("xueqiu: %v: %s", v, env.ErrorDescription)
	}
	if v, ok := num(env.Code); ok && v != 0 && v != 200 {
		if v == 400016 {
			return ErrLoginRequired
		}
		return fmt.Errorf("xueqiu: %v: %s", v, env.Message)
	}
	if env.Success != nil && !*env.Success && env.Message != "" {
		return fmt.Errorf("xueqiu: %s", env.Message)
	}
	return nil
}

func num(raw json.RawMessage) (float64, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return f, true
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		return v, err == nil
	}
	return 0, false
}

func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

// FlexFloat accepts a JSON number or a numeric string. Xueqiu's cube endpoints
// return numbers as strings ("0.8994"), and some fields come back as "—".
type FlexFloat float64

// UnmarshalJSON implements json.Unmarshaler.
func (f *FlexFloat) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "" || s == "null" || s == "-" {
		*f = 0
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		*f = 0
		return nil
	}
	*f = FlexFloat(v)
	return nil
}

// Float returns the value as a plain float64.
func (f FlexFloat) Float() float64 { return float64(f) }
