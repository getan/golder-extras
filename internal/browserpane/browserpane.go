// Package browserpane opens a disposable, visible browser pane in the caller's
// tuios workspace and exposes kitty-browse's owner-only control API for
// interactive login flows (JavaScript evaluation, cookie export, graceful
// quit). It depends only on the standalone kitty-browse binary and the
// TUIOS_SOCKET line protocol, not on golder.
//
// The caller must run inside a tuios pane (TUIOS_SOCKET and TUIOS_SESSION in
// its environment, normally with the pane's admin grant). A typical login flow
// opens a pane on the app's URL, lets the person finish signing in, polls the
// page with Eval, exports cookies with Cookies, and defers Close so the pane
// disappears when the flow ends:
//
//	sess, err := browserpane.Open(ctx, browserpane.Options{URL: url, Name: "login"})
//	if err != nil { ... }
//	defer sess.Close(ctx)
//	...
//	cookies, err := sess.Cookies(ctx)
package browserpane

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	envSocket      = "TUIOS_SOCKET"
	envSession     = "TUIOS_SESSION"
	envPaneID      = "TUIOS_PANE_ID"
	envChrome      = "KITTY_BROWSE_CHROME"
	defaultTimeout = 45 * time.Second
	maxTUIOSLine   = 16 << 20
	pollInterval   = 150 * time.Millisecond
)

// ErrUnavailable reports that this process has no tuios workspace socket and
// session in its environment, so a browser pane cannot be created here.
var ErrUnavailable = errors.New("browser pane unavailable: not inside a tuios workspace pane")

// Available reports whether the environment carries a tuios socket and session
// (TUIOS_SOCKET and TUIOS_SESSION). It does not contact the daemon.
func Available() bool {
	return strings.TrimSpace(os.Getenv(envSocket)) != "" &&
		strings.TrimSpace(os.Getenv(envSession)) != ""
}

// Options configures one disposable browser pane.
type Options struct {
	// URL is the page the pane opens. Required.
	URL string
	// Name is the pane title; default "browser".
	Name string
	// Cwd is the working directory of the pane; default the caller's.
	Cwd string
	// KittyBrowse overrides the kitty-browse executable. Empty searches PATH.
	KittyBrowse string
	// Chrome overrides the Chromium binary passed via -chrome. Empty uses
	// KITTY_BROWSE_CHROME or kitty-browse's own default.
	Chrome string
	// Proxy, when set, is passed to Chromium as --proxy-server through a small
	// wrapper script, because kitty-browse has no dedicated proxy flag.
	Proxy string
	// ChromeArgs are extra Chromium flags passed through the same wrapper.
	ChromeArgs []string
	// ProfileDir is a persistent Chromium profile. Empty creates a temporary
	// one inside the pane's private directory and deletes it on Close.
	ProfileDir string
	// TUIOSocket, TUIOSession and PaneID override the TUIOS_* environment.
	TUIOSocket  string
	TUIOSession string
	PaneID      string
	// Timeout bounds the wait for the browser control socket; default 45s.
	Timeout time.Duration
}

// Session is a running browser pane plus its owner-only control client.
type Session struct {
	URL           string `json:"url"`
	WindowID      string `json:"window_id"`
	PaneName      string `json:"pane_name"`
	PaneSession   string `json:"pane_session"`
	ControlSocket string `json:"control_socket"`
	ProfileDir    string `json:"profile_dir"`
	BrowserID     string `json:"browser_id"`

	ctl         *Control
	tuiosSocket string
	workDir     string
	closeOnce   sync.Once
	closeErr    error
}

// Open creates a visible browser pane in the caller's workspace and waits for
// kitty-browse's owner-only control socket to report a ready browser.
func Open(ctx context.Context, opts Options) (*Session, error) {
	url := strings.TrimSpace(opts.URL)
	if url == "" {
		return nil, errors.New("browser pane URL is required")
	}
	socket := strings.TrimSpace(opts.TUIOSocket)
	if socket == "" {
		socket = strings.TrimSpace(os.Getenv(envSocket))
	}
	paneSession := strings.TrimSpace(opts.TUIOSession)
	if paneSession == "" {
		paneSession = strings.TrimSpace(os.Getenv(envSession))
	}
	paneID := strings.TrimSpace(opts.PaneID)
	if paneID == "" {
		paneID = strings.TrimSpace(os.Getenv(envPaneID))
	}
	if socket == "" || paneSession == "" {
		return nil, ErrUnavailable
	}
	kitty, err := resolveKittyBrowse(opts.KittyBrowse)
	if err != nil {
		return nil, err
	}
	chrome, err := resolveChrome(opts.Chrome)
	if err != nil {
		return nil, err
	}
	cwd := strings.TrimSpace(opts.Cwd)
	if cwd == "" {
		if wd, wdErr := os.Getwd(); wdErr == nil {
			cwd = wd
		}
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	name := strings.TrimSpace(opts.Name)
	if name == "" {
		name = "browser"
	}

	workDir, err := os.MkdirTemp("", "gbp-")
	if err != nil {
		return nil, fmt.Errorf("create browser pane directory: %w", err)
	}
	proxy := strings.TrimSpace(opts.Proxy)
	if proxy != "" || len(opts.ChromeArgs) > 0 {
		baseChrome := chrome
		if baseChrome == "" {
			baseChrome = findDefaultChrome()
		}
		if baseChrome != "" {
			wrapper, wrapErr := writeChromeWrapper(workDir, baseChrome, proxy, opts.ChromeArgs)
			if wrapErr != nil {
				_ = os.RemoveAll(workDir)
				return nil, wrapErr
			}
			chrome = wrapper
		}
	}
	profileDir := strings.TrimSpace(opts.ProfileDir)
	if profileDir == "" {
		profileDir = filepath.Join(workDir, "profile")
	} else if abs, absErr := filepath.Abs(profileDir); absErr == nil {
		profileDir = abs
	}
	controlSocket := filepath.Join(workDir, "control.sock")
	argv := []string{kitty, "-profile-dir", profileDir, "-control-socket", controlSocket}
	if chrome != "" {
		argv = append(argv, "-chrome", chrome)
	}
	argv = append(argv, url)

	windowID, err := openPane(ctx, socket, paneSession, paneID, cwd, name, argv)
	if err != nil {
		_ = os.RemoveAll(workDir)
		return nil, err
	}
	sess := &Session{
		URL:           url,
		WindowID:      windowID,
		PaneName:      name,
		PaneSession:   paneSession,
		ControlSocket: controlSocket,
		ProfileDir:    profileDir,
		ctl:           newControl(controlSocket),
		tuiosSocket:   socket,
		workDir:       workDir,
	}
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		infoCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		info, infoErr := sess.ctl.Info(infoCtx)
		cancel()
		if infoErr == nil {
			sess.BrowserID = info.BrowserID
			return sess, nil
		}
		lastErr = infoErr
		if ctx.Err() != nil {
			sess.cleanupFailedOpen()
			return nil, ctx.Err()
		}
		if !time.Now().Before(deadline) {
			sess.cleanupFailedOpen()
			return nil, fmt.Errorf("browser pane did not become ready within %s: %w", timeout, lastErr)
		}
		select {
		case <-ctx.Done():
			sess.cleanupFailedOpen()
			return nil, ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}

func (s *Session) cleanupFailedOpen() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = closeWindowBySocket(ctx, s.tuiosSocket, s.PaneSession, s.WindowID)
	_ = os.RemoveAll(s.workDir)
}

// Info returns the current browser identity, tabs and capabilities.
func (s *Session) Info(ctx context.Context) (Info, error) { return s.ctl.Info(ctx) }

// Action runs one kitty-browse control action against the active tab.
func (s *Session) Action(ctx context.Context, action string, params any) (json.RawMessage, error) {
	return s.ctl.Action(ctx, action, params, nil)
}

// ActionOn runs one action against an explicit target.
func (s *Session) ActionOn(ctx context.Context, action string, params any, target Target) (json.RawMessage, error) {
	return s.ctl.Action(ctx, action, params, &target)
}

// Eval evaluates JavaScript in the active tab and returns its JSON result.
func (s *Session) Eval(ctx context.Context, script string) (json.RawMessage, error) {
	return s.ctl.Eval(ctx, script)
}

// EvalInto evaluates JavaScript and decodes its JSON result into out.
func (s *Session) EvalInto(ctx context.Context, script string, out any) error {
	raw, err := s.Eval(ctx, script)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode eval result: %w", err)
	}
	return nil
}

// Cookies reads the Chromium cookies applicable to the active tab.
func (s *Session) Cookies(ctx context.Context) ([]Cookie, error) { return s.ctl.Cookies(ctx) }

// Quit asks kitty-browse to shut down gracefully without touching the pane.
func (s *Session) Quit(ctx context.Context) error { return s.ctl.Quit(ctx) }

// Close asks the browser to quit, closes the pane, waits for it to disappear
// and removes temporary pane files. It is safe to call more than once.
func (s *Session) Close(ctx context.Context) error {
	s.closeOnce.Do(func() {
		base := context.Background()
		if ctx != nil && ctx.Err() == nil {
			base = ctx
		}
		s.closeErr = s.close(base)
	})
	return s.closeErr
}

func (s *Session) close(ctx context.Context) error {
	var errs []error
	// Graceful quit is best-effort: older kitty-browse builds do not expose
	// /v1/quit or the quit action, and close-window below is authoritative.
	quitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	_ = s.ctl.Quit(quitCtx)
	cancel()
	s.ctl.CloseIdleConnections()

	closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	closeErr := closeWindowBySocket(closeCtx, s.tuiosSocket, s.PaneSession, s.WindowID)
	if closeErr != nil && !isTUIOSNotFound(closeErr) {
		errs = append(errs, fmt.Errorf("close browser pane: %w", closeErr))
	} else {
		gone, waitErr := waitWindowGone(closeCtx, s.tuiosSocket, s.PaneSession, s.WindowID, 5*time.Second)
		if waitErr != nil && !isGone(waitErr) {
			errs = append(errs, fmt.Errorf("wait for browser pane exit: %w", waitErr))
		} else if !gone {
			errs = append(errs, fmt.Errorf("browser pane %s did not exit", s.WindowID))
		}
	}
	cancel()
	if s.workDir != "" {
		if err := os.RemoveAll(s.workDir); err != nil {
			errs = append(errs, fmt.Errorf("remove browser pane files: %w", err))
		}
	}
	return errors.Join(errs...)
}

func resolveKittyBrowse(explicit string) (string, error) {
	v := strings.TrimSpace(explicit)
	if v != "" {
		if strings.ContainsRune(v, os.PathSeparator) {
			abs, err := filepath.Abs(v)
			if err != nil {
				return "", err
			}
			return abs, nil
		}
		p, err := exec.LookPath(v)
		if err != nil {
			return "", fmt.Errorf("kitty-browse executable %q: %w", v, err)
		}
		return p, nil
	}
	p, err := exec.LookPath("kitty-browse")
	if err != nil {
		return "", errors.New("browser pane unavailable: kitty-browse is not on PATH")
	}
	if abs, absErr := filepath.Abs(p); absErr == nil {
		return abs, nil
	}
	return p, nil
}

func resolveChrome(explicit string) (string, error) {
	v := strings.TrimSpace(explicit)
	if v == "" {
		v = strings.TrimSpace(os.Getenv(envChrome))
	}
	if v == "" {
		return "", nil
	}
	if strings.ContainsRune(v, os.PathSeparator) {
		return filepath.Abs(v)
	}
	p, err := exec.LookPath(v)
	if err != nil {
		return "", fmt.Errorf("KITTY_BROWSE_CHROME %q: %w", v, err)
	}
	return p, nil
}

func findDefaultChrome() string {
	candidates := []string{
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
	}
	for _, candidate := range candidates {
		if strings.ContainsRune(candidate, os.PathSeparator) {
			if _, err := os.Stat(candidate); err == nil {
				return candidate
			}
			continue
		}
		if p, err := exec.LookPath(candidate); err == nil {
			return p
		}
	}
	return ""
}

// writeChromeWrapper writes an executable shim that launches Chrome with a
// proxy (when set) and extra flags while forwarding kitty-browse's own
// Chromium arguments.
func writeChromeWrapper(dir, chrome, proxy string, extraArgs []string) (string, error) {
	if dir == "" || strings.TrimSpace(chrome) == "" {
		return "", errors.New("chrome wrapper requires dir and chrome")
	}
	shield := func(s string) string {
		return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
	}
	parts := []string{"exec " + shield(chrome)}
	if p := strings.TrimSpace(proxy); p != "" {
		parts = append(parts, "--proxy-server="+shield(p))
	}
	for _, arg := range extraArgs {
		if arg = strings.TrimSpace(arg); arg != "" {
			parts = append(parts, shield(arg))
		}
	}
	path := filepath.Join(dir, "chrome-wrapper.sh")
	script := "#!/bin/sh\n" + strings.Join(parts, " ") + ` "$@"` + "\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		return "", fmt.Errorf("write chrome wrapper: %w", err)
	}
	return path, nil
}

// --- tuios socket protocol ---

type tuiosCallError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *tuiosCallError) Error() string {
	if e == nil {
		return "tuios: unknown error"
	}
	if e.Code == "" {
		return e.Message
	}
	return e.Code + ": " + e.Message
}

type tuiosWindow struct {
	WindowID  string `json:"window_id"`
	Workspace int    `json:"workspace"`
}

type tuiosClient struct {
	conn   net.Conn
	reader *bufio.Reader
	nextID int
}

func dialTUIOS(ctx context.Context, socket string) (*tuiosClient, error) {
	d := net.Dialer{Timeout: 3 * time.Second}
	conn, err := d.DialContext(ctx, "unix", socket)
	if err != nil {
		return nil, fmt.Errorf("connect tuios socket: %w", err)
	}
	c := &tuiosClient{conn: conn, reader: bufio.NewReaderSize(conn, 64<<10)}
	if _, err := c.call(ctx, "hello", map[string]any{
		"client": "golder-extras-browserpane", "version": "1", "protocol": 1,
	}, nil); err != nil {
		var te *tuiosCallError
		if !errors.As(err, &te) || te.Code != "unknown_verb" {
			_ = conn.Close()
			return nil, fmt.Errorf("tuios hello: %w", err)
		}
	}
	return c, nil
}

func (c *tuiosClient) Close() error {
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn = nil
	return err
}

func (c *tuiosClient) call(ctx context.Context, verb string, params any, out any) (json.RawMessage, error) {
	if c.conn == nil {
		return nil, errors.New("tuios connection is closed")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(15 * time.Second)
	if d, ok := ctx.Deadline(); ok {
		deadline = d
	}
	_ = c.conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = c.conn.SetDeadline(time.Now()) })
	defer stop()

	c.nextID++
	id := c.nextID
	req := struct {
		ID     int    `json:"id"`
		Verb   string `json:"verb"`
		Params any    `json:"params,omitempty"`
	}{ID: id, Verb: verb, Params: params}
	line, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	line = append(line, '\n')
	for len(line) > 0 {
		n, writeErr := c.conn.Write(line)
		if writeErr != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("tuios %s write: %w", verb, writeErr)
		}
		line = line[n:]
	}
	for {
		raw, err := readTUIOSLine(c.reader, maxTUIOSLine)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				return nil, fmt.Errorf("tuios %s timed out: %w", verb, context.DeadlineExceeded)
			}
			return nil, fmt.Errorf("tuios %s read: %w", verb, err)
		}
		var resp struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *tuiosCallError `json:"error"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, fmt.Errorf("tuios %s decode response: %w", verb, err)
		}
		if resp.ID != id {
			continue
		}
		if resp.Error != nil {
			return nil, resp.Error
		}
		if out != nil && len(resp.Result) > 0 {
			if err := json.Unmarshal(resp.Result, out); err != nil {
				return nil, fmt.Errorf("tuios %s decode result: %w", verb, err)
			}
		}
		return resp.Result, nil
	}
}

func readTUIOSLine(r *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(line)+len(frag) > limit {
			return nil, errors.New("tuios response line exceeds limit")
		}
		line = append(line, frag...)
		if err == nil {
			return bytes.TrimSpace(line), nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) && len(line) > 0 {
			return nil, io.ErrUnexpectedEOF
		}
		return nil, err
	}
}

func (c *tuiosClient) NewWindow(ctx context.Context, params map[string]any) (string, error) {
	var out struct {
		WindowID string `json:"window_id"`
	}
	if _, err := c.call(ctx, "new-window", params, &out); err != nil {
		return "", err
	}
	if out.WindowID == "" {
		return "", errors.New("tuios new-window returned no window_id")
	}
	return out.WindowID, nil
}

func (c *tuiosClient) CloseWindow(ctx context.Context, session, window string) error {
	_, err := c.call(ctx, "close-window", map[string]any{"session": session, "window": window}, nil)
	return err
}

func (c *tuiosClient) ListWindows(ctx context.Context, session string) ([]tuiosWindow, error) {
	var out struct {
		Windows []tuiosWindow `json:"windows"`
	}
	if _, err := c.call(ctx, "list-windows", map[string]any{"session": session}, &out); err != nil {
		return nil, err
	}
	return out.Windows, nil
}

func openPane(ctx context.Context, socket, session, callerPane, cwd, name string, argv []string) (string, error) {
	c, err := dialTUIOS(ctx, socket)
	if err != nil {
		return "", err
	}
	defer c.Close()
	params := map[string]any{
		"session":       session,
		"name":          name,
		"command":       argv,
		"focus":         true,
		"close_on_exit": true,
	}
	if cwd != "" {
		params["cwd"] = cwd
	}
	if callerPane != "" {
		if windows, listErr := c.ListWindows(ctx, session); listErr == nil {
			for _, w := range windows {
				if w.WindowID == callerPane && w.Workspace > 0 {
					params["workspace"] = w.Workspace
					break
				}
			}
		}
	}
	windowID, err := c.NewWindow(ctx, params)
	if err != nil {
		return "", fmt.Errorf("open browser pane: %w", err)
	}
	return windowID, nil
}

func closeWindowBySocket(ctx context.Context, socket, session, windowID string) error {
	c, err := dialTUIOS(ctx, socket)
	if err != nil {
		return err
	}
	defer c.Close()
	return c.CloseWindow(ctx, session, windowID)
}

func waitWindowGone(ctx context.Context, socket, session, windowID string, timeout time.Duration) (bool, error) {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		c, err := dialTUIOS(ctx, socket)
		if err == nil {
			windows, listErr := c.ListWindows(ctx, session)
			_ = c.Close()
			if listErr == nil {
				found := false
				for _, w := range windows {
					if w.WindowID == windowID {
						found = true
						break
					}
				}
				if !found {
					return true, nil
				}
			} else if !isTUIOSNotFound(listErr) {
				lastErr = listErr
			} else {
				return true, nil
			}
		} else {
			lastErr = err
		}
		if !time.Now().Before(deadline) {
			return false, lastErr
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func isTUIOSNotFound(err error) bool {
	var te *tuiosCallError
	return errors.As(err, &te) && (te.Code == "window_not_found" || te.Code == "session_not_found")
}

func isGone(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "no such file") ||
		strings.Contains(s, "connection refused") ||
		strings.Contains(s, "broken pipe") ||
		strings.Contains(s, "connection reset") ||
		strings.Contains(s, "use of closed network connection")
}
