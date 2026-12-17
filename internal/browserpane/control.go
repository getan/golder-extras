package browserpane

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	controlAPIVersion = "v1"
	maxControlBody    = 16 << 20
)

// Target pins one kitty-browse tab. The zero value addresses the active tab.
type Target struct {
	BrowserID string `json:"browserId,omitempty"`
	TabID     string `json:"tabId,omitempty"`
	TargetID  string `json:"targetId,omitempty"`
}

// Tab is one open page in the browser pane.
type Tab struct {
	ID       string `json:"id"`
	TargetID string `json:"targetId"`
	URL      string `json:"url"`
	Title    string `json:"title"`
	Index    int    `json:"index"`
	Active   bool   `json:"active"`
}

// Info is the browser's /v1/info document.
type Info struct {
	APIVersion  string `json:"apiVersion"`
	BrowserID   string `json:"browserId"`
	ActiveTabID string `json:"activeTabId"`
	Backend     string `json:"backend"`
	Tabs        []Tab  `json:"tabs"`
}

// APIError is the action-level error returned by the control API.
type APIError struct {
	Code      string          `json:"code"`
	Message   string          `json:"message"`
	Retryable bool            `json:"retryable"`
	Details   json.RawMessage `json:"details,omitempty"`
}

func (e *APIError) Error() string {
	if e == nil {
		return "browser control: unknown error"
	}
	if e.Code == "" {
		return e.Message
	}
	return e.Code + ": " + e.Message
}

// Cookie mirrors the fields returned by kitty-browse's cookies.get action.
type Cookie struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Domain   string  `json:"domain"`
	Path     string  `json:"path"`
	Expires  float64 `json:"expires"`
	HTTPOnly bool    `json:"httpOnly"`
	Secure   bool    `json:"secure"`
	Session  bool    `json:"session"`
	SameSite string  `json:"sameSite,omitempty"`
}

// Control is a typed client for kitty-browse's owner-only control socket. The
// socket lives inside the private pane directory created by Open.
type Control struct {
	socket string
	client *http.Client
}

func newControl(socket string) *Control {
	tr := &http.Transport{
		Proxy:              nil,
		DisableCompression: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		},
	}
	return &Control{socket: socket, client: &http.Client{Transport: tr}}
}

// CloseIdleConnections releases pooled HTTP connections to the control socket.
func (c *Control) CloseIdleConnections() {
	if c != nil && c.client != nil {
		c.client.CloseIdleConnections()
	}
}

func (c *Control) request(ctx context.Context, method, path string, body []byte) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://unix"+path, reader)
	if err != nil {
		return nil, 0, err
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxControlBody+1))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if len(raw) > maxControlBody {
		return nil, resp.StatusCode, fmt.Errorf("browser control reply exceeds %d bytes", maxControlBody)
	}
	return raw, resp.StatusCode, nil
}

// Info returns the browser identity, active tab and capabilities.
func (c *Control) Info(ctx context.Context) (Info, error) {
	raw, status, err := c.request(ctx, http.MethodGet, "/v1/info", nil)
	if err != nil {
		return Info{}, fmt.Errorf("browser pane info: %w", err)
	}
	if status != http.StatusOK {
		return Info{}, fmt.Errorf("browser pane info: status %d: %s", status, truncateBody(raw))
	}
	var info Info
	if err := json.Unmarshal(raw, &info); err != nil {
		return Info{}, fmt.Errorf("decode browser pane info: %w", err)
	}
	if info.APIVersion != controlAPIVersion {
		return Info{}, fmt.Errorf("browser pane speaks apiVersion %q, want %q", info.APIVersion, controlAPIVersion)
	}
	if info.BrowserID == "" {
		return Info{}, errors.New("browser pane info is missing browserId")
	}
	return info, nil
}

type actionRequest struct {
	APIVersion string  `json:"apiVersion"`
	ID         string  `json:"id"`
	Action     string  `json:"action"`
	Params     any     `json:"params,omitempty"`
	Target     *Target `json:"target,omitempty"`
	TimeoutMS  int     `json:"timeoutMs,omitempty"`
}

type actionResponse struct {
	APIVersion string          `json:"apiVersion"`
	ID         string          `json:"id"`
	OK         bool            `json:"ok"`
	Result     json.RawMessage `json:"result"`
	Error      *APIError       `json:"error"`
}

// Action runs one kitty-browse action against the active tab (or target when
// non-nil) and returns its raw JSON result.
func (c *Control) Action(ctx context.Context, action string, params any, target *Target) (json.RawMessage, error) {
	action = strings.TrimSpace(action)
	if action == "" {
		return nil, errors.New("browser pane action is empty")
	}
	timeoutMS := 30000
	if deadline, ok := ctx.Deadline(); ok {
		if ms := int(time.Until(deadline) / time.Millisecond); ms > 0 && ms < timeoutMS {
			timeoutMS = ms
		}
	}
	if timeoutMS < 1 {
		timeoutMS = 1
	}
	body, err := json.Marshal(actionRequest{
		APIVersion: controlAPIVersion,
		ID:         fmt.Sprintf("browserpane-%d", time.Now().UnixNano()),
		Action:     action,
		Params:     params,
		Target:     target,
		TimeoutMS:  timeoutMS,
	})
	if err != nil {
		return nil, fmt.Errorf("encode browser pane action: %w", err)
	}
	raw, status, err := c.request(ctx, http.MethodPost, "/v1/actions", body)
	if err != nil {
		return nil, fmt.Errorf("browser pane action %s: %w", action, err)
	}
	var resp actionResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("browser pane action %s: status %d: %s", action, status, truncateBody(raw))
	}
	if !resp.OK {
		if resp.Error != nil {
			return nil, resp.Error
		}
		return nil, fmt.Errorf("browser pane action %s failed (status %d)", action, status)
	}
	if len(resp.Result) == 0 {
		return json.RawMessage("null"), nil
	}
	return resp.Result, nil
}

// Eval evaluates JavaScript in the active tab and returns its JSON result.
func (c *Control) Eval(ctx context.Context, script string) (json.RawMessage, error) {
	if strings.TrimSpace(script) == "" {
		return nil, errors.New("eval script is empty")
	}
	return c.Action(ctx, "eval", map[string]any{"script": script}, nil)
}

// Cookies reads the Chromium cookies applicable to the active tab.
func (c *Control) Cookies(ctx context.Context) ([]Cookie, error) {
	raw, err := c.Action(ctx, "cookies.get", map[string]any{}, nil)
	if err != nil {
		return nil, err
	}
	var result struct {
		Cookies []Cookie `json:"cookies"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("decode browser pane cookies: %w", err)
	}
	if result.Cookies == nil {
		result.Cookies = []Cookie{}
	}
	return result.Cookies, nil
}

// Quit asks kitty-browse to shut down gracefully. Newer builds expose
// POST /v1/quit; older standalone builds advertise only the host-managed
// "quit" action, so fall back to that action when the HTTP route is absent.
func (c *Control) Quit(ctx context.Context) error {
	body, _ := json.Marshal(map[string]string{
		"apiVersion": controlAPIVersion,
		"id":         fmt.Sprintf("browserpane-quit-%d", time.Now().UnixNano()),
	})
	raw, status, err := c.request(ctx, http.MethodPost, "/v1/quit", body)
	if err != nil {
		return err
	}
	if status == http.StatusOK {
		var resp struct {
			OK     bool `json:"ok"`
			Result struct {
				Quitting bool `json:"quitting"`
			} `json:"result"`
		}
		if json.Unmarshal(raw, &resp) == nil && resp.OK && resp.Result.Quitting {
			return nil
		}
	}
	if _, actionErr := c.Action(ctx, "quit", nil, nil); actionErr != nil {
		if status != http.StatusOK {
			return fmt.Errorf("browser pane quit: status %d: %s (quit action: %w)",
				status, truncateBody(raw), actionErr)
		}
		return fmt.Errorf("browser pane quit: %w", actionErr)
	}
	return nil
}

func truncateBody(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	if len(s) > 240 {
		s = s[:240] + "…"
	}
	return s
}
