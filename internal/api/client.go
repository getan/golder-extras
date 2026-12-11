package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-musicfox/netease-music/util"
)

// Client is the thin layer over the upstream library. It owns the cookie jar,
// because that jar is the login: the library reads it for every signed request,
// so persisting it is how a login survives a restart.
type Client struct {
	stateDir string
}

// New returns a client whose cookie jar is persisted under stateDir.
func New(stateDir string) *Client {
	return &Client{stateDir: stateDir}
}

// cookiePath is where the jar is stored, beside the provider's other state.
func (c *Client) cookiePath() string { return filepath.Join(c.stateDir, "cookies.json") }

// Load restores a saved jar. A missing file is not an error: it means "not
// logged in", which the caller reports as such. A file that exists but cannot
// be read (permissions, I/O) is an error: silently treating it as "no login"
// sends the person to a QR scan when the real problem is a chmod.
func (c *Client) Load() error {
	b, err := os.ReadFile(c.cookiePath())
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("read cookie jar: %w", err)
		}
		return nil
	}
	var saved []*http.Cookie
	if err := json.Unmarshal(b, &saved); err != nil {
		return fmt.Errorf("read cookie jar: %w", err)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return fmt.Errorf("cookie jar: %w", err)
	}
	jar.SetCookies(providerURL(), saved)
	util.SetGlobalCookieJar(jar)
	return nil
}

// Save writes the live jar 0600. A jar that holds no cookies is not written:
// an empty login should not look like a stored one.
func (c *Client) Save() error {
	jar := util.GetGlobalCookieJar()
	if jar == nil {
		return nil
	}
	cookies := jar.Cookies(providerURL())
	if len(cookies) == 0 {
		return nil
	}
	b, err := json.Marshal(cookies)
	if err != nil {
		return err
	}
	path := c.cookiePath()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

// HasCookies reports whether a login was restored or made.
func (c *Client) HasCookies() bool {
	jar := util.GetGlobalCookieJar()
	if jar == nil {
		return false
	}
	return len(jar.Cookies(providerURL())) > 0
}

// providerURL is the origin every NetEase request is signed for. Cookies are
// scoped to it, which is why one jar is enough for the whole session.
func providerURL() *url.URL {
	u, _ := url.Parse("https://music.163.com")
	return u
}

// check turns the library's (code, body) pair into either parsed JSON or an
// error carrying the server's own message. Every method goes through it, so a
// provider error is never mistaken for a parse failure.
func check(code float64, body []byte, what string, out any) error {
	if code != 200 {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return fmt.Errorf("%s: server returned %v: %s", what, code, msg)
	}
	if len(body) == 0 {
		return fmt.Errorf("%s: empty response", what)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%s: decode response: %w", what, err)
	}
	return nil
}
