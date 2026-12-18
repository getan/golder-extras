package feishucli

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestPaneLoggedIn(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		evalErr bool
		want    bool
		wantErr bool
	}{
		{"ready string", `{"href":"https://example.feishu.cn/next/messenger/","ready":"true"}`, false, true, false},
		{"ready bool", `{"href":"https://example.feishu.cn/next/messenger/","ready":true}`, false, true, false},
		{"not ready", `{"href":"https://example.feishu.cn/next/messenger/","ready":"false"}`, false, false, false},
		{"login page", `{"href":"https://accounts.feishu.cn/accounts/page/login?redirect_uri=x","ready":"true"}`, false, false, false},
		{"bad json", `{`, false, false, true},
		{"eval error", ``, true, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var script string
			eval := func(ctx context.Context, s string) (json.RawMessage, error) {
				script = s
				if tt.evalErr {
					return nil, errors.New("eval failed")
				}
				return json.RawMessage(tt.raw), nil
			}
			got, err := PaneLoggedIn(context.Background(), eval)
			if (err != nil) != tt.wantErr {
				t.Fatalf("PaneLoggedIn error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("PaneLoggedIn = %v, want %v", got, tt.want)
			}
			if script == "" || !strings.Contains(script, "location.href") || !strings.Contains(script, "messenger") {
				t.Fatalf("eval script = %q", script)
			}
		})
	}
}

func TestBrowserImportCookies(t *testing.T) {
	const messenger = "https://example.feishu.cn/next/messenger/"
	t.Setenv("GOLDER_FEISHU_URL", messenger)
	fake, cdpSocket := startFakeCDP(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", cdpSocket)
		},
	}
	defer tr.CloseIdleConnections()
	wsConn, _, err := websocket.Dial(ctx, "ws://cdp/control", &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: tr},
	})
	if err != nil {
		t.Fatalf("dial fake CDP: %v", err)
	}
	ws := newCDPConn(wsConn)
	defer ws.close()
	b := &Browser{
		state:     State{Dir: t.TempDir()},
		ws:        ws,
		sessionID: "session-1",
		targetID:  "target-1",
	}
	err = b.ImportCookies(ctx, []BrowserCookie{
		{Name: "sid", Value: "v1", Domain: ".feishu.cn", Path: "", Expires: 1700000000, HTTPOnly: true, Secure: true, Session: false, SameSite: "Lax"},
		{Name: "temp", Value: "v2", Domain: "example.feishu.cn", Path: "/", Secure: true, Session: true},
		{Name: "", Value: "skip"},
	})
	if err != nil {
		t.Fatalf("ImportCookies: %v", err)
	}
	calls := fake.snapshot()
	setIdx, navIdx := -1, -1
	for i, c := range calls {
		switch c.Method {
		case "Network.setCookies":
			setIdx = i
		case "Page.navigate":
			navIdx = i
		}
	}
	if setIdx < 0 || navIdx < 0 || setIdx > navIdx {
		t.Fatalf("CDP calls = %+v", calls)
	}
	setCall := calls[setIdx]
	if setCall.SessionID != "session-1" {
		t.Fatalf("Network.setCookies sessionId = %q", setCall.SessionID)
	}
	cookies, ok := setCall.Params["cookies"].([]any)
	if !ok || len(cookies) != 2 {
		t.Fatalf("Network.setCookies cookies = %#v", setCall.Params["cookies"])
	}
	first, _ := cookies[0].(map[string]any)
	if first["name"] != "sid" || first["value"] != "v1" || first["domain"] != ".feishu.cn" ||
		first["path"] != "/" || first["secure"] != true || first["httpOnly"] != true ||
		first["sameSite"] != "Lax" || first["expires"] != float64(1700000000) {
		t.Fatalf("first imported cookie = %+v", first)
	}
	if _, has := first["session"]; has {
		t.Fatalf("first imported cookie carried session field: %+v", first)
	}
	second, _ := cookies[1].(map[string]any)
	if second["name"] != "temp" || second["path"] != "/" || second["domain"] != "example.feishu.cn" {
		t.Fatalf("second imported cookie = %+v", second)
	}
	if _, has := second["expires"]; has {
		t.Fatalf("session cookie must omit expires: %+v", second)
	}
	if _, has := second["sameSite"]; has {
		t.Fatalf("empty sameSite must be omitted: %+v", second)
	}
	if calls[navIdx].Params["url"] != messenger {
		t.Fatalf("Page.navigate params = %+v", calls[navIdx].Params)
	}
}

func TestBrowserImportCookiesValidation(t *testing.T) {
	ctx := context.Background()
	t.Setenv("GOLDER_FEISHU_URL", "")
	b := &Browser{state: State{Dir: t.TempDir()}}
	if err := b.ImportCookies(ctx, nil); err == nil || !strings.Contains(err.Error(), "no cookies") {
		t.Fatalf("empty cookie list error = %v", err)
	}
	if err := b.ImportCookies(ctx, []BrowserCookie{{Name: "sid", Value: "v", Domain: ".feishu.cn"}}); err == nil ||
		!strings.Contains(err.Error(), "messenger URL") {
		t.Fatalf("missing messenger URL error = %v", err)
	}
	t.Setenv("GOLDER_FEISHU_URL", "https://example.feishu.cn/next/messenger/")
	if err := b.ImportCookies(ctx, []BrowserCookie{{Name: "", Value: "v"}}); err == nil ||
		!strings.Contains(err.Error(), "no valid cookies") {
		t.Fatalf("invalid cookies error = %v", err)
	}
}

func TestServiceImportCookiesDoesNotStartBrowserOnInvalidInput(t *testing.T) {
	t.Setenv("GOLDER_FEISHU_URL", "")
	dir := t.TempDir()
	svc := NewService(State{Dir: dir}, nil)
	if _, err := svc.ImportCookies(context.Background(),
		[]BrowserCookie{{Name: "sid", Value: "v", Domain: ".feishu.cn"}}); err == nil ||
		!strings.Contains(err.Error(), "messenger URL") {
		t.Fatalf("missing messenger URL error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "chrome-profile")); err == nil {
		t.Fatal("import_cookies without a messenger URL must not create a Chrome profile")
	}
	t.Setenv("GOLDER_FEISHU_URL", "https://example.feishu.cn/next/messenger/")
	if _, err := svc.ImportCookies(context.Background(), nil); err == nil ||
		!strings.Contains(err.Error(), "no cookies") {
		t.Fatalf("empty cookie list error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "chrome-profile")); err == nil {
		t.Fatal("import_cookies with an empty cookie list must not create a Chrome profile")
	}
}

func TestDaemonImportCookiesRPCRequiresMessengerURL(t *testing.T) {
	t.Setenv("GOLDER_FEISHU_URL", "")
	dir, err := os.MkdirTemp("", "gfs-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	state, err := OpenState(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- Daemon{State: state}.Run(ctx, nil)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		callCtx, callCancel := context.WithTimeout(ctx, 500*time.Millisecond)
		var st Status
		statusErr := CallOnce(callCtx, state, "status", nil, &st)
		callCancel()
		if statusErr == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("daemon did not start: %v", statusErr)
		}
		time.Sleep(50 * time.Millisecond)
	}
	callCtx, callCancel := context.WithTimeout(ctx, time.Second)
	var out Status
	err = CallOnce(callCtx, state, "import_cookies",
		map[string]any{"cookies": []BrowserCookie{{Name: "sid", Value: "v", Domain: ".feishu.cn"}}}, &out)
	callCancel()
	if err == nil || !strings.Contains(err.Error(), "messenger URL") {
		t.Fatalf("import_cookies error = %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "chrome-profile")); statErr == nil {
		t.Fatal("import_cookies must not start Chrome without a messenger URL")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("daemon returned: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("daemon did not stop")
	}
}

type fakeCDPCall struct {
	Method    string
	Params    map[string]any
	SessionID string
}

type fakeCDP struct {
	mu    sync.Mutex
	calls []fakeCDPCall
}

func startFakeCDP(t *testing.T) (*fakeCDP, string) {
	t.Helper()
	f := &fakeCDP{}
	dir, err := os.MkdirTemp("", "gfs-cdp-")
	if err != nil {
		t.Fatalf("create fake CDP temp dir: %v", err)
	}
	socket := filepath.Join(dir, "cdp.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		_ = os.RemoveAll(dir)
		t.Fatalf("listen fake CDP socket: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(f.serve)}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
		_ = os.RemoveAll(dir)
	})
	return f, socket
}

func (f *fakeCDP) serve(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
	for {
		_, data, err := conn.Read(context.Background())
		if err != nil {
			return
		}
		var msg struct {
			ID        int64           `json:"id"`
			Method    string          `json:"method"`
			Params    json.RawMessage `json:"params"`
			SessionID string          `json:"sessionId"`
		}
		if err := json.Unmarshal(data, &msg); err != nil {
			return
		}
		var params map[string]any
		if len(msg.Params) > 0 {
			_ = json.Unmarshal(msg.Params, &params)
		}
		f.mu.Lock()
		f.calls = append(f.calls, fakeCDPCall{Method: msg.Method, Params: params, SessionID: msg.SessionID})
		f.mu.Unlock()
		var result any = map[string]any{}
		if msg.Method == "Runtime.evaluate" {
			result = map[string]any{
				"result": map[string]any{
					"type":  "string",
					"value": "complete|https://example.feishu.cn/next/messenger/",
				},
			}
		}
		out, err := json.Marshal(map[string]any{"id": msg.ID, "result": result})
		if err != nil {
			return
		}
		if err := conn.Write(context.Background(), websocket.MessageText, out); err != nil {
			return
		}
	}
}

func (f *fakeCDP) snapshot() []fakeCDPCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, _ := json.Marshal(f.calls)
	var out []fakeCDPCall
	_ = json.Unmarshal(raw, &out)
	return out
}
