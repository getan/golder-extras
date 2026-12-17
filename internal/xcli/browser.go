package xcli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	homeURL  = "https://x.com/home"
	loginURL = "https://x.com/login"

	chromeStartTimeout = 20 * time.Second
)

// ErrLoginRequired means the browser profile has no X session yet.
var ErrLoginRequired = errors.New("not logged in to X: run `golder-x login` and finish in the browser window")

// Browser owns one headed Chrome process and one page target. It deliberately
// talks the small part of CDP it needs instead of parsing X's DOM or signing
// GraphQL requests itself.
type Browser struct {
	state   State
	profile string
	chrome  string
	logf    func(string, ...any)

	cmd   *exec.Cmd
	owned bool
	ws    *cdpConn

	targetID  string
	sessionID string
}

// NewBrowser reuses a Chrome left on the profile socket, or starts a new headed
// Chrome with its own persistent profile. It does not navigate anywhere yet.
func NewBrowser(ctx context.Context, state State, logf func(string, ...any)) (*Browser, error) {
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
	b := &Browser{state: state, profile: profile, chrome: chrome, logf: logf}
	if ok, _ := b.reuse(ctx); ok {
		logf("browser: reused Chrome on %s", profile)
		return b, nil
	}
	if err := b.launch(ctx); err != nil {
		return nil, err
	}
	logf("browser: started %s with %s", chrome, profile)
	return b, nil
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

func (b *Browser) launch(ctx context.Context) error {
	logFile, err := os.OpenFile(b.state.Log, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open Chrome log: %w", err)
	}
	defer logFile.Close()

	cmd := exec.Command(b.chrome,
		"--remote-debugging-port=0",
		"--user-data-dir="+b.profile,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-blink-features=AutomationControlled",
		"--remote-allow-origins=*",
		"--window-size=1280,900",
		"about:blank",
	)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.Stdin = nil
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start Chrome: %w", err)
	}
	b.cmd, b.owned = cmd, true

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

func (b *Browser) killChrome() {
	if b.cmd == nil || b.cmd.Process == nil {
		return
	}
	_ = b.cmd.Process.Kill()
	_ = b.cmd.Wait()
	b.cmd = nil
}

func findChrome() (string, error) {
	var candidates []string
	if custom := strings.TrimSpace(os.Getenv("GOLDER_X_CHROME")); custom != "" {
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
	return "", errors.New("Google Chrome or Chromium not found (install one or set GOLDER_X_CHROME)")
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

func (b *Browser) ensurePage(ctx context.Context) error {
	if b.ws == nil {
		return errors.New("browser is not running")
	}
	if b.sessionID != "" {
		if _, err := b.ws.send(ctx, "Runtime.evaluate",
			map[string]any{"expression": "1", "returnByValue": true}, b.sessionID); err == nil {
			return nil
		}
		b.sessionID, b.targetID = "", ""
	}
	var created struct {
		TargetID string `json:"targetId"`
	}
	if err := b.ws.call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank"}, &created); err != nil {
		return fmt.Errorf("create page: %w", err)
	}
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := b.ws.call(ctx, "", "Target.attachToTarget",
		map[string]any{"targetId": created.TargetID, "flatten": true}, &attached); err != nil {
		return fmt.Errorf("attach page: %w", err)
	}
	b.targetID, b.sessionID = created.TargetID, attached.SessionID
	for _, method := range []string{"Page.enable", "Runtime.enable", "Network.enable"} {
		if err := b.ws.call(ctx, b.sessionID, method, nil, nil); err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}
	}
	return nil
}

func (b *Browser) navigate(ctx context.Context, url string) error {
	if err := b.ensurePage(ctx); err != nil {
		return err
	}
	if err := b.ws.call(ctx, b.sessionID, "Page.navigate", map[string]any{"url": url}, nil); err != nil {
		return fmt.Errorf("navigate %s: %w", url, err)
	}
	// Give the navigation a moment to commit before polling, otherwise an
	// already-complete old document can satisfy the check immediately.
	time.Sleep(300 * time.Millisecond)
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := b.ws.send(ctx, "Runtime.evaluate",
			map[string]any{"expression": "document.readyState + '|' + location.href", "returnByValue": true}, b.sessionID)
		if err == nil {
			var out struct {
				Result struct {
					Value string `json:"value"`
				} `json:"result"`
			}
			if json.Unmarshal(raw, &out) == nil {
				ready, href, ok := strings.Cut(out.Result.Value, "|")
				if ok && ready == "complete" && strings.HasPrefix(href, "http") {
					return nil
				}
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("page did not finish loading: %s", url)
}

// LoggedIn reports whether the profile has an X auth_token cookie. It is a
// cookie check, not a network request, so status can be cheap.
func (b *Browser) LoggedIn(ctx context.Context) (bool, error) {
	if err := b.ensurePage(ctx); err != nil {
		return false, err
	}
	var out struct {
		Cookies []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"cookies"`
	}
	if err := b.ws.call(ctx, b.sessionID, "Network.getCookies",
		map[string]any{"urls": []string{"https://x.com/", "https://twitter.com/"}}, &out); err != nil {
		return false, err
	}
	for _, cookie := range out.Cookies {
		if cookie.Name == "auth_token" && cookie.Value != "" {
			return true, nil
		}
	}
	return false, nil
}

// Login opens X's login page in the owned browser window.
func (b *Browser) Login(ctx context.Context) error {
	return b.navigate(ctx, loginURL)
}

// Open navigates the timeline tab to a post URL.
func (b *Browser) Open(ctx context.Context, url string) error {
	if !strings.HasPrefix(url, "https://x.com/") && !strings.HasPrefix(url, "https://twitter.com/") {
		return fmt.Errorf("refusing to open non-X URL %q", url)
	}
	return b.navigate(ctx, url)
}

// Close stops the Chrome this process started. A reused browser is left alone.
func (b *Browser) Close() error {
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
	return nil
}

// --- minimal CDP over websocket ---

type cdpConn struct {
	conn *websocket.Conn

	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan cdpReply
	events  chan cdpEvent
	closed  chan struct{}
	err     error
	once    sync.Once
}

type cdpReply struct {
	result json.RawMessage
	err    error
}

type cdpEvent struct {
	Method    string
	Params    json.RawMessage
	SessionID string
}

type cdpProtocolError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func dialCDP(ctx context.Context, url string) (*cdpConn, error) {
	conn, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(64 << 20)
	c := &cdpConn{
		conn:    conn,
		pending: make(map[int64]chan cdpReply),
		events:  make(chan cdpEvent, 8192),
		closed:  make(chan struct{}),
	}
	go c.readLoop()
	return c, nil
}

func (c *cdpConn) readLoop() {
	for {
		_, data, err := c.conn.Read(context.Background())
		if err != nil {
			c.shutdown(fmt.Errorf("CDP connection closed: %w", err))
			return
		}
		var msg struct {
			ID        int64             `json:"id"`
			Method    string            `json:"method"`
			Params    json.RawMessage   `json:"params"`
			SessionID string            `json:"sessionId"`
			Result    json.RawMessage   `json:"result"`
			Error     *cdpProtocolError `json:"error"`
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
			continue
		}
		if msg.Method == "Network.responseReceived" {
			select {
			case c.events <- cdpEvent{Method: msg.Method, Params: msg.Params, SessionID: msg.SessionID}:
			default:
			}
		}
	}
}

func (c *cdpConn) shutdown(err error) {
	c.once.Do(func() {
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
	})
}

func (c *cdpConn) drop(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *cdpConn) send(ctx context.Context, method string, params any, sessionID string) (json.RawMessage, error) {
	c.mu.Lock()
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
	if err := c.conn.Write(ctx, websocket.MessageText, b); err != nil {
		c.drop(id)
		c.shutdown(err)
		return nil, err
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
	_ = c.conn.Close(websocket.StatusNormalClosure, "")
}
