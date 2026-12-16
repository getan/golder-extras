// Package wbapi is a thin client over Weibo's web API.
//
// Weibo has an official open platform, but it needs developer verification and
// app review, and its reads are capped at 100 per authorised user per day.
// This package instead uses the endpoints weibo.com itself calls, with the
// visitor session the site hands out: that is enough for the public 热门/推荐
// feeds and needs no application at all. A personal QR login is supported for
// the endpoints that require a real session.
package wbapi

import (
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
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	userAgent   = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36"
	webBase     = "https://weibo.com"
	passportURL = "https://passport.weibo.com"
	minInterval = 400 * time.Millisecond
)

// ErrLoginRequired means the personal endpoint saw no signed-in session.
var ErrLoginRequired = errors.New("weibo: sign-in required")

// Client owns one cookie jar and one HTTP client. The jar matters: the visitor
// handshake sets SUBP on the passport host, and the API host only accepts the
// request when that cookie travels with it.
type Client struct {
	dir  string
	http *http.Client

	mu     sync.Mutex
	last   time.Time
	user   Account
	loaded bool
	// rawCookie is the "k=v; k=v" header sent verbatim. Weibo's SUB contains
	// commas, and the jar serialises such a value quoted (SUB="a,b"), which is
	// not the wire form the browser sends. A verified session is replayed
	// exactly; an unverified one is left to the jar so it cannot displace the
	// working visitor cookies.
	rawCookie string
}

// Account is what the stored session says about the signed-in person.
type Account struct {
	LoggedIn bool   `json:"logged_in"`
	UserID   string `json:"user_id,omitempty"`
	Name     string `json:"name,omitempty"`
}

// New returns a client whose session lives under dir.
func New(dir string) *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{dir: dir, http: &http.Client{Timeout: 25 * time.Second, Jar: jar}}
}

func (c *Client) cookiePath() string { return filepath.Join(c.dir, "cookies.json") }

// Load restores a saved session, or bootstraps a visitor one. A visitor
// session is anonymous: the feeds work, the personal endpoints do not.
func (c *Client) Load(ctx context.Context) error {
	if b, err := os.ReadFile(c.cookiePath()); err == nil {
		var saved struct {
			Cookie string  `json:"cookie"`
			User   Account `json:"user"`
		}
		if json.Unmarshal(b, &saved) == nil && saved.Cookie != "" {
			c.seed(saved.Cookie)
			// Keep the saved header verbatim: re-serialising it through the jar
			// drops SUB, whose value contains commas.
			c.setRaw(saved.Cookie)
			c.user = saved.User
			c.loaded = true
			return nil
		}
	}
	if err := c.BootstrapVisitor(ctx); err != nil {
		return err
	}
	c.loaded = true
	return nil
}

// SetCookie replaces the session with a pasted cookie string.
func (c *Client) SetCookie(raw string) {
	c.seed(raw)
	c.mu.Lock()
	c.loaded = true
	c.user = Account{}
	c.rawCookie = strings.TrimSpace(raw)
	c.mu.Unlock()
}

// seed installs "k=v; k=v" into the jar for both Weibo hosts.
func (c *Client) seed(raw string) {
	for _, host := range []string{webBase, passportURL, "https://passport.weibo.cn"} {
		u, err := url.Parse(host)
		if err != nil {
			continue
		}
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
		c.http.Jar.SetCookies(u, cs)
	}
}

// setRaw records a header string produced by the handshake or the jar.
func (c *Client) setRaw(raw string) {
	c.mu.Lock()
	c.rawCookie = strings.TrimSpace(raw)
	c.mu.Unlock()
}

func (c *Client) cookieHeader() string {
	c.mu.Lock()
	raw := c.rawCookie
	verified := c.user.LoggedIn
	c.mu.Unlock()
	// Only a verified personal session may be replayed verbatim. An unverified
	// one (the QR flow can hand back a passport SUB that weibo.com rejects)
	// must not be forced onto the wire: doing so makes even the visitor feed
	// come back empty. Without an explicit header the jar serialises instead,
	// which drops the comma-bearing SUB and leaves the working visitor cookies.
	if verified && raw != "" {
		return raw
	}
	return ""
}

// verifyCookie is the header to try when checking a session: the raw browser
// form whenever one exists, verified or not. The jar would serialise
// SUB=a,b,c as SUB="a,b,c", which weibo.com does not recognise as a session.
func (c *Client) verifyCookie() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rawCookie
}

// RawCookie returns the header currently pinned for verbatim replay.
func (c *Client) RawCookie() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rawCookie
}

// CookieString is the jar's current cookies in one header value.
func (c *Client) CookieString() string {
	seen := map[string]string{}
	for _, host := range []string{webBase, passportURL, "https://login.sina.com.cn"} {
		u, err := url.Parse(host)
		if err != nil {
			continue
		}
		for _, ck := range c.http.Jar.Cookies(u) {
			seen[ck.Name] = ck.Value
		}
	}
	parts := make([]string, 0, len(seen))
	for k, v := range seen {
		parts = append(parts, k+"="+v)
	}
	return strings.Join(parts, "; ")
}

// Save writes the session 0600, together with any known account.
func (c *Client) Save() error {
	c.mu.Lock()
	user := c.user
	c.mu.Unlock()
	// Persist the exact header that is actually being sent; a jar round-trip
	// would lose any cookie whose value contains a comma.
	ck := c.cookieHeader()
	if ck == "" {
		// Unverified: keep the full jar so a later successful verification (or
		// the visitor handshake) still has everything it needs.
		ck = c.CookieString()
	}
	b, err := json.Marshal(struct {
		Cookie    string  `json:"cookie"`
		User      Account `json:"user"`
		UpdatedAt string  `json:"updated_at"`
	}{Cookie: ck, User: user, UpdatedAt: time.Now().Format(time.RFC3339)})
	if err != nil {
		return err
	}
	return os.WriteFile(c.cookiePath(), b, 0o600)
}

// Account reports what the client believes about the session.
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

// ResetVisitor discards the current cookies and performs a fresh visitor
// handshake. A rejected personal SUB is worse than no session at all: weibo.com
// treats the request as a broken login and even the visitor feed comes back
// empty, so recovery means starting over.
func (c *Client) ResetVisitor(ctx context.Context) error {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.http.Jar = jar
	c.rawCookie = ""
	c.user = Account{}
	c.loaded = false
	c.mu.Unlock()
	if err := c.BootstrapVisitor(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	c.loaded = true
	c.mu.Unlock()
	return c.Save()
}

// BootstrapVisitor is the handshake weibo.com performs before showing an
// anonymous visitor any feed: genvisitor mints a tid, incarnate trades it for
// the SUBP cookie. Without it the ajax endpoints answer 302/403.
func (c *Client) BootstrapVisitor(ctx context.Context) error {
	form := url.Values{"cb": {"gen_callback"}, "fp": {"{}"}}
	body, err := c.raw(ctx, http.MethodPost, passportURL+"/visitor/genvisitor", form)
	if err != nil {
		return fmt.Errorf("weibo: visitor token: %w", err)
	}
	tid := jsonpField(string(body), "tid")
	if tid == "" {
		return fmt.Errorf("weibo: visitor token missing tid")
	}
	inc := passportURL + "/visitor/visitor?a=incarnate&w=2&c=095&gc=&cb=cross_domain&from=weibo" +
		"&_rand=" + strconv.FormatInt(time.Now().Unix(), 10) + "&t=" + url.QueryEscape(tid)
	if _, err := c.raw(ctx, http.MethodGet, inc, nil); err != nil {
		return fmt.Errorf("weibo: visitor incarnate: %w", err)
	}
	// Warm weibo.com so its XSRF-TOKEN cookie is present for later POSTs.
	_, _ = c.raw(ctx, http.MethodGet, webBase+"/", nil)
	jar := c.CookieString()
	if jar == "" {
		return fmt.Errorf("weibo: visitor handshake set no cookies")
	}
	// Freeze the handshake result as the header. Rotating it through the jar on
	// every request is what dropped values containing commas.
	c.setRaw(jar)
	return nil
}

// jsonpField pulls the first "name":"value" out of a JSONP snippet.
func jsonpField(s, name string) string {
	key := `"` + name + `":"`
	i := strings.Index(s, key)
	if i < 0 {
		return ""
	}
	rest := s[i+len(key):]
	j := strings.IndexByte(rest, '"')
	if j < 0 {
		return ""
	}
	return rest[:j]
}

// Do performs one JSON request and enforces the provider's ok flag.
func (c *Client) Do(ctx context.Context, method, endpoint string, form url.Values, out any) error {
	body, err := c.raw(ctx, method, endpoint, form)
	if err != nil {
		return err
	}
	trimmed := strings.TrimSpace(string(body))
	if strings.HasPrefix(trimmed, "<") {
		return fmt.Errorf("weibo: the feed answered HTML (visitor rejected); retry or sign in")
	}
	var env struct {
		OK    *int   `json:"ok"`
		Msg   string `json:"msg"`
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &env) == nil {
		if env.Error != "" {
			return fmt.Errorf("weibo: %s", env.Error)
		}
		if env.OK != nil && *env.OK == 0 {
			if env.Msg != "" {
				return fmt.Errorf("weibo: %s", env.Msg)
			}
			return fmt.Errorf("weibo: request refused")
		}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("weibo: decode: %w", err)
	}
	return nil
}

// raw is the shared request path: throttle, browser headers, cookie jar, and
// a size cap. It does not follow redirects to the visitor wall, because that
// turns a JSON call into an HTML page with status 200.
func (c *Client) raw(ctx context.Context, method, endpoint string, form url.Values) ([]byte, error) {
	return c.rawWithCookie(ctx, method, endpoint, form, c.cookieHeader())
}

// rawWithCookie sends an explicit Cookie header when one is given and bypasses
// the jar in that case: the jar would append its own (quoted) copy of cookies
// whose values contain commas, and that copy can win on the server.
func (c *Client) rawWithCookie(ctx context.Context, method, endpoint string, form url.Values, cookie string) ([]byte, error) {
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
	req.Header.Set("Referer", webBase+"/")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	hc := c.http
	if cookie != "" {
		cp := *c.http
		cp.Jar = nil
		hc = &cp
	}
	resp, err := hc.Do(req)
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
		return nil, fmt.Errorf("weibo: rate limited")
	default:
		return nil, fmt.Errorf("weibo: http %d", resp.StatusCode)
	}
	return raw, nil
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
