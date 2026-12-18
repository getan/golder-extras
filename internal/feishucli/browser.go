package feishucli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	chromeStartTimeout = 20 * time.Second
	// messengerURLFile stores the private tenant URL inside the state
	// directory; the tenant subdomain is never hard-coded in this repository.
	messengerURLFile = "messenger_url"
)

// ErrLoginRequired means the browser profile has no Feishu web session.
var ErrLoginRequired = errors.New("not logged in to Feishu web: run `golder-feishu login` and finish in the browser window")

// MessengerURL returns the configured Feishu web messenger URL. Tenant
// subdomains are private, so the URL is never hard-coded: it comes from
// GOLDER_FEISHU_URL or from the state directory's messenger_url file written
// by `golder-feishu login -url ...`.
func MessengerURL(state State) string {
	if v := strings.TrimSpace(os.Getenv("GOLDER_FEISHU_URL")); v != "" {
		return v
	}
	if state.Dir != "" {
		if b, err := os.ReadFile(filepath.Join(state.Dir, messengerURLFile)); err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	return ""
}

// ValidMessengerURL reports whether raw is an https Feishu messenger URL.
func ValidMessengerURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host != "feishu.cn" && !strings.HasSuffix(host, ".feishu.cn") {
		return false
	}
	return strings.Contains(strings.ToLower(u.Path), "/messenger")
}

// SaveMessengerURL stores the tenant messenger URL in the state directory.
func SaveMessengerURL(state State, raw string) error {
	raw = strings.TrimSpace(raw)
	if !ValidMessengerURL(raw) {
		return fmt.Errorf("invalid messenger URL %q: want https://<tenant>.feishu.cn/next/messenger/", raw)
	}
	return os.WriteFile(filepath.Join(state.Dir, messengerURLFile), []byte(raw+"\n"), 0o600)
}

func requireMessengerURL(state State) (string, error) {
	if u := MessengerURL(state); u != "" {
		return u, nil
	}
	return "", fmt.Errorf("no messenger URL configured: run `golder-feishu login -url https://<tenant>.feishu.cn/next/messenger/` or set GOLDER_FEISHU_URL")
}

// Browser owns one Chrome process and one page target. Normal daemon use runs
// Chrome headless in the background; the explicit interactive-login fallback
// can start a headed window. It drives the real Feishu web messenger over CDP
// so the SPA's own session and protocol do the work; no private API is
// reimplemented here.
type Browser struct {
	state   State
	profile string
	chrome  string
	logf    func(string, ...any)

	headless          bool
	userAgentOverride string
	uaMetadata        *userAgentMetadata
	uaMetaTried       bool

	cmd   *exec.Cmd
	owned bool
	ws    *cdpConn

	targetID  string
	sessionID string

	evalMu sync.Mutex

	feedMu     sync.Mutex
	feedGen    string
	feedCancel context.CancelFunc

	chatCacheMu      sync.Mutex
	chatCache        []Chat
	chatCacheLoaded  bool
	chatCacheSavedAt time.Time
	chatWarm         bool
}

// NewBrowser reuses a Chrome left on the profile port, or starts a new headless
// Chrome with its own persistent profile. The daemon uses headless Chrome for
// background work; interactive login fallback uses NewBrowserHeaded.
func NewBrowser(ctx context.Context, state State, logf func(string, ...any)) (*Browser, error) {
	return newBrowser(ctx, state, logf, true)
}

// NewBrowserHeaded starts or reuses a visible Chrome window for explicit
// interactive login when a workspace browser pane is not available.
func NewBrowserHeaded(ctx context.Context, state State, logf func(string, ...any)) (*Browser, error) {
	return newBrowser(ctx, state, logf, false)
}

func newBrowser(ctx context.Context, state State, logf func(string, ...any), headless bool) (*Browser, error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	chrome, err := findChrome()
	if err != nil {
		return nil, err
	}
	profile := filepath.Join(state.Dir, "chrome-profile")
	if err := os.MkdirAll(profile, 0o700); err != nil {
		return nil, fmt.Errorf("create Chrome profile: %w", err)
	}
	b := &Browser{state: state, profile: profile, chrome: chrome, logf: logf, headless: headless}
	if ok, _ := b.reuse(ctx); ok {
		b.readIdentity(ctx)
		logf("browser: reused %s Chrome on %s", browserModeLabel(b.headless), profile)
		return b, nil
	}
	if err := b.launch(ctx, headless); err != nil {
		return nil, err
	}
	b.readIdentity(ctx)
	logf("browser: started %s (%s) with %s", chrome, browserModeLabel(headless), profile)
	return b, nil
}

func browserModeLabel(headless bool) string {
	if headless {
		return "headless"
	}
	return "headed"
}

func (b *Browser) Profile() string { return b.profile }

func (b *Browser) reuse(ctx context.Context) (bool, error) {
	port, path, err := readDevToolsPort(b.profile)
	if err != nil {
		return false, err
	}
	dctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ws, err := dialCDP(dctx, fmt.Sprintf("ws://127.0.0.1:%d%s", port, path))
	if err != nil {
		return false, err
	}
	b.ws, b.owned = ws, false
	return true, nil
}

// readIdentity caches the browser's native identity so headless Chrome presents
// the same User-Agent as regular desktop Chrome. This mirrors kitty-browse's
// narrow stealth behavior: replace only Chromium's HeadlessChrome/ token while
// keeping the real version and platform.
func (b *Browser) readIdentity(ctx context.Context) {
	if b.ws == nil {
		return
	}
	ictx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var ver struct {
		UserAgent string `json:"userAgent"`
	}
	if err := b.ws.call(ictx, "", "Browser.getVersion", nil, &ver); err != nil || ver.UserAgent == "" {
		return
	}
	if !b.owned {
		b.headless = strings.Contains(ver.UserAgent, "HeadlessChrome/")
	}
	if ua := pureUserAgent(ver.UserAgent); ua != ver.UserAgent {
		b.userAgentOverride = ua
	}
}

func pureUserAgent(userAgent string) string {
	return strings.ReplaceAll(userAgent, "HeadlessChrome/", "Chrome/")
}

func (b *Browser) launch(ctx context.Context, headless bool) error {
	logFile, err := os.OpenFile(b.state.Log, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open Chrome log: %w", err)
	}
	defer logFile.Close()

	cmd := exec.Command(b.chrome, chromeLaunchArgs(b.profile, headless)...)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.Stdin = nil
	clearDevToolsPort(b.profile)
	resetChromeSession(b.profile)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start Chrome: %w", err)
	}
	b.cmd, b.owned = cmd, true
	b.headless = headless

	var port int
	var path string
	deadline := time.Now().Add(chromeStartTimeout)
	for time.Now().Before(deadline) {
		port, path, err = readDevToolsPort(b.profile)
		if err == nil {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil {
		b.killChrome()
		return fmt.Errorf("Chrome did not expose CDP: %w (see %s)", err, b.state.Log)
	}
	dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ws, err := dialCDP(dctx, fmt.Sprintf("ws://127.0.0.1:%d%s", port, path))
	if err != nil {
		b.killChrome()
		return fmt.Errorf("connect to Chrome CDP: %w", err)
	}
	b.ws = ws
	return nil
}

func chromeLaunchArgs(profile string, headless bool) []string {
	args := []string{
		"--remote-debugging-port=0",
		"--user-data-dir=" + profile,
		"--no-first-run",
		"--no-default-browser-check",
		"--hide-crash-restore-bubble",
		"--disable-blink-features=AutomationControlled",
		"--remote-allow-origins=*",
		"--window-size=1280,900",
	}
	if headless {
		args = append(args, "--headless=new")
	}
	return append(args, "about:blank")
}

func (b *Browser) killChrome() {
	if b.cmd == nil || b.cmd.Process == nil {
		return
	}
	_ = b.cmd.Process.Kill()
	_ = b.cmd.Wait()
	b.cmd = nil
	clearDevToolsPort(b.profile)
}

func findChrome() (string, error) {
	var candidates []string
	if custom := strings.TrimSpace(os.Getenv("GOLDER_FEISHU_CHROME")); custom != "" {
		candidates = append(candidates, custom)
	}
	candidates = append(candidates,
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
		"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
		"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		"google-chrome",
		"google-chrome-stable",
		"chromium",
		"chromium-browser",
		"brave-browser",
		"brave",
		"microsoft-edge",
	)
	for _, candidate := range candidates {
		if strings.ContainsRune(candidate, os.PathSeparator) {
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate, nil
			}
			continue
		}
		if path, err := exec.LookPath(candidate); err == nil {
			return path, nil
		}
	}
	return "", errors.New("Google Chrome or Chromium not found (install one or set GOLDER_FEISHU_CHROME)")
}

func readDevToolsPort(profile string) (int, string, error) {
	b, err := os.ReadFile(filepath.Join(profile, "DevToolsActivePort"))
	if err != nil {
		return 0, "", err
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) < 2 {
		return 0, "", errors.New("malformed DevToolsActivePort")
	}
	port, err := strconv.Atoi(strings.TrimSpace(lines[0]))
	if err != nil || port <= 0 {
		return 0, "", fmt.Errorf("invalid DevTools port %q", lines[0])
	}
	path := strings.TrimSpace(lines[1])
	if !strings.HasPrefix(path, "/") {
		return 0, "", errors.New("invalid DevTools websocket path")
	}
	return port, path, nil
}

// clearDevToolsPort removes a leftover DevToolsActivePort file so a new Chrome
// launch never connects to a stale port from a previous process.
func clearDevToolsPort(profile string) {
	_ = os.Remove(filepath.Join(profile, "DevToolsActivePort"))
}

// resetChromeSession deletes Chrome's saved session state and clears the
// crashed-exit flags before a launch. After an unclean exit Chrome restores
// old tabs whose target metadata has the old URL (for example the messenger
// page) while the actual document is an unloaded about:blank; reusing such a
// target makes navigation time out.
func resetChromeSession(profile string) {
	defaultDir := filepath.Join(profile, "Default")
	_ = os.RemoveAll(filepath.Join(defaultDir, "Sessions"))
	for _, name := range []string{"Current Session", "Current Tabs", "Last Session", "Last Tabs"} {
		_ = os.Remove(filepath.Join(defaultDir, name))
	}
	prefsPath := filepath.Join(defaultDir, "Preferences")
	raw, err := os.ReadFile(prefsPath)
	if err != nil {
		return
	}
	var prefs map[string]any
	if err := json.Unmarshal(raw, &prefs); err != nil {
		return
	}
	prof, ok := prefs["profile"].(map[string]any)
	if !ok {
		prof = map[string]any{}
	}
	prof["exit_type"] = "Normal"
	prof["exited_cleanly"] = true
	prefs["profile"] = prof
	out, err := json.Marshal(prefs)
	if err != nil {
		return
	}
	_ = os.WriteFile(prefsPath, out, 0o600)
}

type cdpTargetInfo struct {
	TargetID string `json:"targetId"`
	Type     string `json:"type"`
	URL      string `json:"url"`
}

// reusablePageTarget picks an existing page target to reuse instead of
// opening another tab. Chrome launched with about:blank already owns a page;
// creating a second target leaves an extra blank tab that can stay in front
// while the controlled tab is hidden.
func reusablePageTarget(infos []cdpTargetInfo) string {
	blank := ""
	for _, ti := range infos {
		if ti.Type != "page" || ti.TargetID == "" {
			continue
		}
		u := strings.ToLower(ti.URL)
		if strings.Contains(u, "feishu.cn") || strings.Contains(u, "feishu.net") || strings.Contains(u, "larksuite.com") {
			return ti.TargetID
		}
		if blank == "" && (u == "about:blank" || strings.HasPrefix(u, "chrome://newtab")) {
			blank = ti.TargetID
		}
	}
	return blank
}

func (b *Browser) existingPageTarget(ctx context.Context) string {
	var listed struct {
		TargetInfos []cdpTargetInfo `json:"targetInfos"`
	}
	if err := b.ws.call(ctx, "", "Target.getTargets", nil, &listed); err != nil {
		return ""
	}
	return reusablePageTarget(listed.TargetInfos)
}

// activatePage brings the controlled tab and its window to the front. It is
// reserved for explicit interactive login (QR code / password); routine chat
// reading and sending runs in the background and must not wake the browser.
// Headless browsers have no window to activate.
func (b *Browser) activatePage(ctx context.Context) {
	if b.headless || b.ws == nil || b.sessionID == "" {
		return
	}
	_ = b.ws.call(ctx, "", "Target.activateTarget", map[string]any{"targetId": b.targetID}, nil)
	_ = b.ws.call(ctx, b.sessionID, "Page.bringToFront", nil, nil)
}

func (b *Browser) ensurePage(ctx context.Context) error {
	if b.ws == nil {
		return errors.New("browser is not running")
	}
	if b.sessionID != "" {
		if _, err := b.ws.send(ctx, "Runtime.evaluate",
			map[string]any{"expression": "1", "returnByValue": true}, b.sessionID); err == nil {
			return nil
		} else if isConnectionError(err) {
			return err
		}
		b.sessionID, b.targetID = "", ""
	}
	targetID := b.existingPageTarget(ctx)
	if targetID == "" {
		var created struct {
			TargetID string `json:"targetId"`
		}
		if err := b.ws.call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank"}, &created); err != nil {
			return fmt.Errorf("create page: %w", err)
		}
		targetID = created.TargetID
	}
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := b.ws.call(ctx, "", "Target.attachToTarget",
		map[string]any{"targetId": targetID, "flatten": true}, &attached); err != nil {
		return fmt.Errorf("attach page: %w", err)
	}
	b.targetID, b.sessionID = targetID, attached.SessionID
	for _, method := range []string{"Page.enable", "Runtime.enable", "Network.enable"} {
		if err := b.ws.call(ctx, b.sessionID, method, nil, nil); err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}
	}
	b.applyIdentity(ctx)
	return nil
}

const readUserAgentMetadataJS = `(async () => {
  const data = navigator.userAgentData;
  if (!data || typeof data.getHighEntropyValues !== 'function') return null;
  try {
    const value = await data.getHighEntropyValues([
      'architecture', 'bitness', 'formFactors', 'fullVersionList',
      'model', 'platformVersion', 'wow64'
    ]);
    return {
      brands: value.brands,
      fullVersionList: value.fullVersionList,
      platform: value.platform,
      platformVersion: value.platformVersion,
      architecture: value.architecture,
      model: value.model,
      mobile: value.mobile,
      bitness: value.bitness,
      wow64: value.wow64,
      formFactors: value.formFactors
    };
  } catch (_) {
    return null;
  }
})()`

type userAgentBrand struct {
	Brand   string `json:"brand"`
	Version string `json:"version"`
}

type userAgentMetadata struct {
	Brands          []userAgentBrand `json:"brands"`
	FullVersionList []userAgentBrand `json:"fullVersionList,omitempty"`
	Platform        string           `json:"platform"`
	PlatformVersion string           `json:"platformVersion,omitempty"`
	Architecture    string           `json:"architecture,omitempty"`
	Model           string           `json:"model,omitempty"`
	Mobile          bool             `json:"mobile"`
	Bitness         string           `json:"bitness,omitempty"`
	Wow64           bool             `json:"wow64,omitempty"`
	FormFactors     []string         `json:"formFactors,omitempty"`
}

// applyIdentity removes only Chromium's headless UA token from the attached
// target. It is best-effort so absent Client Hints support never breaks page
// automation.
func (b *Browser) applyIdentity(ctx context.Context) {
	if b.userAgentOverride == "" {
		return
	}
	params := map[string]any{"userAgent": b.userAgentOverride}
	if !b.uaMetaTried {
		b.uaMetaTried = true
		raw, err := b.eval(ctx, readUserAgentMetadataJS)
		if err == nil && len(raw) > 0 && string(raw) != "null" {
			var meta userAgentMetadata
			if json.Unmarshal(raw, &meta) == nil && len(meta.Brands) > 0 && meta.Platform != "" {
				meta.Brands = cleanUserAgentBrands(meta.Brands)
				meta.FullVersionList = cleanUserAgentBrands(meta.FullVersionList)
				b.uaMetadata = &meta
			}
		}
	}
	if b.uaMetadata != nil {
		params["userAgentMetadata"] = b.uaMetadata
	}
	if err := b.ws.call(ctx, b.sessionID, "Emulation.setUserAgentOverride", params, nil); err != nil {
		b.logf("browser: set user agent override: %v", err)
	}
}

func cleanUserAgentBrands(in []userAgentBrand) []userAgentBrand {
	out := make([]userAgentBrand, 0, len(in))
	seen := make(map[userAgentBrand]bool, len(in))
	for _, brand := range in {
		if brand.Brand == "HeadlessChrome" {
			brand.Brand = "Chromium"
		}
		if brand.Brand == "" || seen[brand] {
			continue
		}
		seen[brand] = true
		out = append(out, brand)
	}
	return out
}

func (b *Browser) navigate(ctx context.Context, target string) error {
	if err := b.ensurePage(ctx); err != nil {
		return err
	}
	if err := b.ws.call(ctx, b.sessionID, "Page.navigate", map[string]any{"url": target}, nil); err != nil {
		return fmt.Errorf("navigate %s: %w", target, err)
	}
	time.Sleep(100 * time.Millisecond)
	deadline := time.Now().Add(15 * time.Second)
	for {
		raw, err := b.eval(ctx, `document.readyState + '|' + location.href`)
		if err == nil {
			var out string
			if json.Unmarshal(raw, &out) == nil {
				ready, href, ok := strings.Cut(out, "|")
				if ok && navigated(ready, href) {
					return nil
				}
			}
		}
		if !time.Now().Before(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return fmt.Errorf("page did not finish loading: %s", target)
}

// navigated reports whether an evaluated "readyState|href" value means the new
// document committed to an http(s) URL. The messenger SPA can stay
// "interactive" indefinitely while long-lived resources load, so interactive
// is accepted once the document is no longer the previous about:blank page.
func navigated(ready, href string) bool {
	return (ready == "interactive" || ready == "complete") && strings.HasPrefix(href, "http")
}

// eval runs one JavaScript expression in the page and returns the JSON value.
func (b *Browser) eval(ctx context.Context, expr string) (json.RawMessage, error) {
	b.evalMu.Lock()
	defer b.evalMu.Unlock()
	if b.sessionID == "" {
		if err := b.ensurePage(ctx); err != nil {
			return nil, err
		}
	}
	raw, err := b.ws.send(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
		"awaitPromise":  true,
	}, b.sessionID)
	if err != nil {
		return nil, err
	}
	var out struct {
		Result struct {
			Value     json.RawMessage `json:"value"`
			Exception *struct {
				Text        string `json:"text"`
				Description string `json:"description"`
			} `json:"exceptionDetails"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	if out.Result.Exception != nil {
		msg := out.Result.Exception.Description
		if msg == "" {
			msg = out.Result.Exception.Text
		}
		return nil, fmt.Errorf("page script failed: %s", msg)
	}
	return out.Result.Value, nil
}

// waitForJS polls expr until it evaluates to "true" or timeout elapses.
func (b *Browser) waitForJS(ctx context.Context, expr string, timeout time.Duration) (bool, error) {
	deadline := time.Now().Add(timeout)
	for {
		raw, err := b.eval(ctx, expr)
		if err != nil {
			return false, err
		}
		if strings.TrimSpace(string(raw)) == `"true"` {
			return true, nil
		}
		if !time.Now().Before(deadline) {
			return false, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(domPollInterval):
		}
	}
}

func (b *Browser) currentHref(ctx context.Context) string {
	raw, err := b.eval(ctx, `location.href`)
	if err != nil {
		return ""
	}
	var href string
	_ = json.Unmarshal(raw, &href)
	return href
}

// isFeishuLoginPage reports whether href is a Feishu authentication page
// (accounts/passport host or login/passport path). Navigation must never
// interrupt such a page: a status poll while the person is logging in would
// otherwise send the tab back to the messenger URL, which redirects to the
// login page again and makes the page refresh every two seconds.
func isFeishuLoginPage(href string) bool {
	u, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "accounts.feishu.cn" || host == "passport.feishu.cn" ||
		strings.HasSuffix(host, ".accounts.feishu.cn") {
		return true
	}
	p := strings.ToLower(u.Path)
	return strings.HasPrefix(p, "/login") ||
		strings.HasPrefix(p, "/passport") ||
		strings.HasPrefix(p, "/accounts/")
}

// messengerNavigationNeeded reports whether the page should be sent to the
// messenger URL before reading chats or messages. Login pages and pages
// already on the messenger path are left alone. Only the URL path is checked,
// so a login URL carrying a percent-encoded redirect_uri (for example
// redirect_uri=...%2Fnext%2Fmessenger%2F...) is not mistaken for the messenger.
func messengerNavigationNeeded(href string) bool {
	if isFeishuLoginPage(href) {
		return false
	}
	if u, err := url.Parse(strings.TrimSpace(href)); err == nil {
		if strings.Contains(strings.ToLower(u.Path), "/messenger") {
			return false
		}
	}
	return true
}

// ensureMessenger puts the page on the messenger URL when it is elsewhere. It
// never navigates away from a Feishu login page, so an in-progress login is
// not interrupted.
func (b *Browser) ensureMessenger(ctx context.Context) error {
	if err := b.ensurePage(ctx); err != nil {
		return err
	}
	if !messengerNavigationNeeded(b.currentHref(ctx)) {
		return nil
	}
	target, err := requireMessengerURL(b.state)
	if err != nil {
		return err
	}
	return b.navigate(ctx, target)
}

// LoggedIn reports whether the page is on a loaded messenger view rather than
// the login or passport page. It is a read-only DOM check: it never navigates,
// so polling status during login cannot refresh the login page.
func (b *Browser) LoggedIn(ctx context.Context) (bool, error) {
	if err := b.ensurePage(ctx); err != nil {
		return false, err
	}
	return PaneLoggedIn(ctx, b.eval)
}

// paneLoginStateJS reads both the current URL and the messenger readiness
// check in one page round-trip. It mirrors Browser.LoggedIn for browser pane
// sessions driven through the kitty-browse control socket.
const paneLoginStateJS = `({href: location.href, ready: ` + messengerReadyJS + `})`

// PaneLoggedIn reports whether a browser pane's active tab is on a loaded
// messenger view rather than the login or passport page. evalPane evaluates
// JavaScript in the pane tab (for example (*browserpane.Session).Eval).
func PaneLoggedIn(ctx context.Context, evalPane func(context.Context, string) (json.RawMessage, error)) (bool, error) {
	raw, err := evalPane(ctx, paneLoginStateJS)
	if err != nil {
		return false, err
	}
	var state struct {
		Href  string          `json:"href"`
		Ready json.RawMessage `json:"ready"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		return false, fmt.Errorf("decode browser pane login state: %w", err)
	}
	if isFeishuLoginPage(state.Href) {
		return false, nil
	}
	return paneReadyFlag(state.Ready), nil
}

func paneReadyFlag(raw json.RawMessage) bool {
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return b
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.EqualFold(strings.TrimSpace(s), "true")
	}
	return false
}

// Login opens the configured messenger page in the owned browser window.
// Feishu redirects to its login page when there is no session and loads the
// messenger directly when the profile still has a valid session cookie.
func (b *Browser) Login(ctx context.Context) error {
	target, err := requireMessengerURL(b.state)
	if err != nil {
		return err
	}
	if err := b.navigate(ctx, target); err != nil {
		return err
	}
	b.activatePage(ctx)
	return nil
}

// ImportCookies copies cookies exported from an interactive browser pane into
// this browser's profile, then navigates to the messenger page so the SPA
// reloads with the imported session.
func (b *Browser) ImportCookies(ctx context.Context, cookies []BrowserCookie) error {
	if len(cookies) == 0 {
		return errors.New("no cookies to import")
	}
	target, err := requireMessengerURL(b.state)
	if err != nil {
		return err
	}
	params := make([]map[string]any, 0, len(cookies))
	for _, c := range cookies {
		name := strings.TrimSpace(c.Name)
		domain := strings.TrimSpace(c.Domain)
		if name == "" || domain == "" {
			continue
		}
		path := strings.TrimSpace(c.Path)
		if path == "" {
			path = "/"
		}
		cookie := map[string]any{
			"name":     name,
			"value":    c.Value,
			"domain":   domain,
			"path":     path,
			"secure":   c.Secure,
			"httpOnly": c.HTTPOnly,
		}
		if c.SameSite != "" {
			cookie["sameSite"] = c.SameSite
		}
		if !c.Session && c.Expires > 0 {
			cookie["expires"] = c.Expires
		}
		params = append(params, cookie)
	}
	if len(params) == 0 {
		return errors.New("no valid cookies to import")
	}
	if err := b.ensurePage(ctx); err != nil {
		return err
	}
	if err := b.ws.call(ctx, b.sessionID, "Network.setCookies",
		map[string]any{"cookies": params}, nil); err != nil {
		return fmt.Errorf("set imported cookies: %w", err)
	}
	if err := b.navigate(ctx, target); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if b.logf != nil {
			b.logf("feishu: post-import navigation did not settle: %v", err)
		}
	}
	return nil
}

// Open navigates the tab to another Feishu page.
func (b *Browser) Open(ctx context.Context, target string) error {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "https" ||
		!(strings.HasSuffix(u.Host, ".feishu.cn") || u.Host == "feishu.cn") {
		return fmt.Errorf("refusing to open non-Feishu URL %q", target)
	}
	return b.navigate(ctx, target)
}

// Close stops the Chrome this process started. A reused browser is left alone.
func (b *Browser) Close() error {
	b.feedMu.Lock()
	if b.feedCancel != nil {
		b.feedCancel()
		b.feedCancel = nil
	}
	b.feedGen = ""
	b.feedMu.Unlock()
	if b.ws != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = b.ws.send(ctx, "Browser.close", nil, "")
		cancel()
		b.ws.close()
		b.ws = nil
	}
	if !b.owned || b.cmd == nil || b.cmd.Process == nil {
		return nil
	}
	cmd := b.cmd
	b.cmd = nil
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
	clearDevToolsPort(b.profile)
	return nil
}

// --- minimal CDP over websocket ---

const cdpWriteTimeout = 5 * time.Second

var errCDPConnectionClosed = errors.New("CDP connection closed")

func wrapCDPConnectionError(err error) error {
	if err == nil {
		return errCDPConnectionClosed
	}
	if errors.Is(err, errCDPConnectionClosed) {
		return err
	}
	return fmt.Errorf("%w: %w", errCDPConnectionClosed, err)
}

func cdpWriteError(err error) error {
	if err == nil {
		return nil
	}
	if strings.Contains(err.Error(), "failed to write msg") {
		return err
	}
	return fmt.Errorf("failed to write msg: %w", err)
}

type cdpConn struct {
	conn     *websocket.Conn
	writeSem chan struct{}

	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan cdpReply
	closed  chan struct{}
	err     error
	once    sync.Once
}

type cdpReply struct {
	result json.RawMessage
	err    error
}

type cdpProtocolError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func dialCDP(ctx context.Context, target string) (*cdpConn, error) {
	conn, _, err := websocket.Dial(ctx, target, nil)
	if err != nil {
		return nil, err
	}
	return newCDPConn(conn), nil
}

func newCDPConn(conn *websocket.Conn) *cdpConn {
	conn.SetReadLimit(64 << 20)
	c := &cdpConn{
		conn:     conn,
		writeSem: make(chan struct{}, 1),
		pending:  make(map[int64]chan cdpReply),
		closed:   make(chan struct{}),
	}
	go c.readLoop()
	return c
}

func (c *cdpConn) readLoop() {
	for {
		_, data, err := c.conn.Read(context.Background())
		if err != nil {
			c.shutdown(err)
			return
		}
		var msg struct {
			ID     int64             `json:"id"`
			Result json.RawMessage   `json:"result"`
			Error  *cdpProtocolError `json:"error"`
		}
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		if msg.ID != 0 {
			c.mu.Lock()
			ch := c.pending[msg.ID]
			delete(c.pending, msg.ID)
			c.mu.Unlock()
			if ch != nil {
				if msg.Error != nil {
					ch <- cdpReply{err: fmt.Errorf("CDP: %s", msg.Error.Message)}
				} else {
					ch <- cdpReply{result: msg.Result}
				}
			}
		}
	}
}

func (c *cdpConn) shutdown(err error) {
	c.once.Do(func() {
		err = wrapCDPConnectionError(err)
		c.mu.Lock()
		c.err = err
		pending := c.pending
		c.pending = make(map[int64]chan cdpReply)
		c.mu.Unlock()
		close(c.closed)
		for _, ch := range pending {
			select {
			case ch <- cdpReply{err: err}:
			default:
			}
		}
		if c.conn != nil {
			_ = c.conn.CloseNow()
		}
	})
}

func (c *cdpConn) drop(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *cdpConn) acquireWrite(ctx context.Context) error {
	select {
	case c.writeSem <- struct{}{}:
		return nil
	default:
	}
	select {
	case c.writeSem <- struct{}{}:
		return nil
	case <-c.closed:
		c.mu.Lock()
		err := c.err
		c.mu.Unlock()
		if err != nil {
			return err
		}
		return errCDPConnectionClosed
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *cdpConn) releaseWrite() {
	<-c.writeSem
}

func (c *cdpConn) send(ctx context.Context, method string, params any, sessionID string) (json.RawMessage, error) {
	c.mu.Lock()
	if c.writeSem == nil {
		c.writeSem = make(chan struct{}, 1)
	}
	if c.err != nil {
		err := c.err
		c.mu.Unlock()
		return nil, err
	}
	c.nextID++
	id := c.nextID
	ch := make(chan cdpReply, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	if err := ctx.Err(); err != nil {
		c.drop(id)
		return nil, err
	}
	msg := struct {
		ID        int64  `json:"id"`
		Method    string `json:"method"`
		Params    any    `json:"params,omitempty"`
		SessionID string `json:"sessionId,omitempty"`
	}{ID: id, Method: method, Params: params, SessionID: sessionID}
	b, err := json.Marshal(msg)
	if err != nil {
		c.drop(id)
		return nil, err
	}
	writeCtx, cancel := context.WithTimeout(ctx, cdpWriteTimeout)
	defer cancel()
	if err := c.acquireWrite(writeCtx); err != nil {
		c.drop(id)
		if errors.Is(err, errCDPConnectionClosed) {
			return nil, err
		}
		writeErr := fmt.Errorf("failed to write msg: failed to acquire lock: %w", err)
		c.shutdown(writeErr)
		return nil, wrapCDPConnectionError(writeErr)
	}
	writeErr := c.conn.Write(writeCtx, websocket.MessageText, b)
	c.releaseWrite()
	if writeErr != nil {
		c.drop(id)
		writeErr = cdpWriteError(writeErr)
		c.shutdown(writeErr)
		return nil, wrapCDPConnectionError(writeErr)
	}
	select {
	case <-ctx.Done():
		c.drop(id)
		return nil, ctx.Err()
	case <-c.closed:
		c.mu.Lock()
		err := c.err
		c.mu.Unlock()
		return nil, err
	case reply := <-ch:
		return reply.result, reply.err
	}
}

func (c *cdpConn) call(ctx context.Context, sessionID, method string, params, out any) error {
	raw, err := c.send(ctx, method, params, sessionID)
	if err != nil {
		return err
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func (c *cdpConn) close() {
	c.shutdown(errCDPConnectionClosed)
}
