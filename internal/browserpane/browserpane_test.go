package browserpane

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestControlClient(t *testing.T) {
	dir, err := os.MkdirTemp("", "gbp-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "control.sock")
	fc, err := newFakeControl(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer fc.close()
	ctl := newControl(sock)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	info, err := ctl.Info(ctx)
	if err != nil {
		t.Fatalf("Info: %v", err)
	}
	if info.BrowserID != "browser-test" || info.APIVersion != "v1" || len(info.Tabs) != 1 {
		t.Fatalf("Info = %+v", info)
	}

	raw, err := ctl.Eval(ctx, "1+1")
	if err != nil {
		t.Fatalf("Eval: %v", err)
	}
	var ok bool
	if err := json.Unmarshal(raw, &ok); err != nil || !ok {
		t.Fatalf("Eval result = %s, err=%v", raw, err)
	}
	recs := fc.actionRecords()
	if len(recs) != 1 || recs[0]["action"] != "eval" || recs[0]["apiVersion"] != "v1" {
		t.Fatalf("action records = %+v", recs)
	}

	cookies, err := ctl.Cookies(ctx)
	if err != nil {
		t.Fatalf("Cookies: %v", err)
	}
	if len(cookies) != 1 || cookies[0].Name != "sid" || cookies[0].Value != "v1" ||
		cookies[0].Domain != ".example.com" || cookies[0].Path != "/" ||
		!cookies[0].HTTPOnly || !cookies[0].Secure || cookies[0].SameSite != "Lax" {
		t.Fatalf("cookies = %+v", cookies)
	}

	if _, err := ctl.Action(ctx, "unsupported", nil, nil); err == nil {
		t.Fatal("unsupported action must fail")
	} else {
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Code != "unsupported_action" {
			t.Fatalf("unsupported action error = %v", err)
		}
	}

	if err := ctl.Quit(ctx); err != nil {
		t.Fatalf("Quit: %v", err)
	}
	if got := fc.quitCountValue(); got != 1 {
		t.Fatalf("quit count = %d, want 1", got)
	}
}

func TestControlQuitFallsBackToAction(t *testing.T) {
	dir, err := os.MkdirTemp("", "gbp-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "control.sock")
	fc, err := newFakeControl(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer fc.close()
	fc.mu.Lock()
	fc.legacyQuit = true
	fc.mu.Unlock()
	ctl := newControl(sock)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := ctl.Quit(ctx); err != nil {
		t.Fatalf("Quit fallback: %v", err)
	}
	recs := fc.actionRecords()
	found := false
	for _, rec := range recs {
		if rec["action"] == "quit" {
			found = true
		}
	}
	if !found {
		t.Fatalf("fallback action records = %+v", recs)
	}
	if got := fc.quitCountValue(); got != 0 {
		t.Fatalf("legacy /v1/quit count = %d, want 0", got)
	}
}

func TestCloseIgnoresUnsupportedQuit(t *testing.T) {
	t.Setenv(envChrome, "")
	fake := startFakeTUIOS(t, true, "pane-close")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	sess, err := Open(ctx, Options{
		URL:         "https://example.feishu.cn/next/messenger/",
		Name:        "login",
		KittyBrowse: "/usr/bin/kitty-browse",
		TUIOSocket:  fake.socket,
		TUIOSession: "test-session",
		PaneID:      "caller-pane",
		Timeout:     5 * time.Second,
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	ctl := fake.controlRef()
	if ctl == nil {
		t.Fatal("fake control server was not started")
	}
	ctl.mu.Lock()
	ctl.legacyQuit = true
	ctl.unsupportedQuit = true
	ctl.mu.Unlock()
	if err := sess.Close(ctx); err != nil {
		t.Fatalf("Close with unsupported quit: %v", err)
	}
	calls := fake.closeWindowCalls()
	if len(calls) != 1 || calls[0] != "pane-close" {
		t.Fatalf("close-window calls = %v", calls)
	}
	if _, err := os.Stat(sess.ProfileDir); !os.IsNotExist(err) {
		t.Fatalf("profile dir still exists: %v", err)
	}
}

func TestOpenPaneSessionFlow(t *testing.T) {
	t.Setenv(envChrome, "")
	fake := startFakeTUIOS(t, true, "pane-123")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	sess, err := Open(ctx, Options{
		URL:         "https://example.feishu.cn/next/messenger/",
		Name:        "login",
		Cwd:         "/tmp",
		KittyBrowse: "/usr/bin/kitty-browse",
		TUIOSocket:  fake.socket,
		TUIOSession: "test-session",
		PaneID:      "caller-pane",
		Timeout:     5 * time.Second,
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if sess.WindowID != "pane-123" || sess.BrowserID != "browser-test" ||
		sess.PaneSession != "test-session" || sess.PaneName != "login" ||
		sess.URL != "https://example.feishu.cn/next/messenger/" {
		t.Fatalf("session = %+v", sess)
	}
	newCalls := fake.newWindowRequests()
	if len(newCalls) != 1 {
		t.Fatalf("new-window calls = %d, want 1", len(newCalls))
	}
	params := newCalls[0]
	if params["session"] != "test-session" || params["name"] != "login" ||
		params["focus"] != true || params["close_on_exit"] != true ||
		params["workspace"] != float64(2) {
		t.Fatalf("new-window params = %+v", params)
	}
	args := fakeCommandArgs(params)
	if len(args) < 6 || args[0] != "/usr/bin/kitty-browse" || args[len(args)-1] != sess.URL {
		t.Fatalf("new-window command = %v", args)
	}
	if got, err := flagValue(args, "-profile-dir"); err != nil || got != sess.ProfileDir {
		t.Fatalf("-profile-dir = %q, %v; want %q", got, err, sess.ProfileDir)
	}
	if got, err := flagValue(args, "-control-socket"); err != nil || got != sess.ControlSocket {
		t.Fatalf("-control-socket = %q, %v; want %q", got, err, sess.ControlSocket)
	}

	raw, err := sess.Eval(ctx, "location.href")
	if err != nil {
		t.Fatalf("Eval: %v", err)
	}
	var evalResult bool
	if err := json.Unmarshal(raw, &evalResult); err != nil || !evalResult {
		t.Fatalf("Eval returned %s, %v", raw, err)
	}
	var into bool
	if err := sess.EvalInto(ctx, "true", &into); err != nil || !into {
		t.Fatalf("EvalInto = %v, %v", into, err)
	}
	recs := fake.controlRef().actionRecords()
	var sawEval bool
	for _, rec := range recs {
		if rec["action"] == "eval" {
			params, _ := rec["params"].(map[string]any)
			if params["script"] == "location.href" {
				sawEval = true
			}
		}
	}
	if !sawEval {
		t.Fatalf("control action records = %+v", recs)
	}

	cookies, err := sess.Cookies(ctx)
	if err != nil {
		t.Fatalf("Cookies: %v", err)
	}
	if len(cookies) != 1 || cookies[0].Name != "sid" || cookies[0].Value != "v1" {
		t.Fatalf("cookies = %+v", cookies)
	}
	info, err := sess.Info(ctx)
	if err != nil || info.BrowserID != "browser-test" {
		t.Fatalf("Info = %+v, %v", info, err)
	}

	if err := sess.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if fake.controlRef().quitCountValue() != 1 {
		t.Fatalf("quit count = %d, want 1", fake.controlRef().quitCountValue())
	}
	closeCalls := fake.closeWindowCalls()
	if len(closeCalls) != 1 || closeCalls[0] != "pane-123" {
		t.Fatalf("close-window calls = %v", closeCalls)
	}
	if _, err := os.Stat(sess.ProfileDir); !os.IsNotExist(err) {
		t.Fatalf("profile dir still exists: %v", err)
	}
	if _, err := os.Stat(sess.ControlSocket); !os.IsNotExist(err) {
		t.Fatalf("control socket still exists: %v", err)
	}
	if err := sess.Close(ctx); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if fake.controlRef().quitCountValue() != 1 {
		t.Fatalf("idempotent Close called quit %d times", fake.controlRef().quitCountValue())
	}
}

func TestOpenTimeoutCleansPane(t *testing.T) {
	t.Setenv(envChrome, "")
	fake := startFakeTUIOS(t, false, "pane-timeout")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := Open(ctx, Options{
		URL:         "https://example.feishu.cn/next/messenger/",
		Name:        "login",
		KittyBrowse: "/usr/bin/kitty-browse",
		TUIOSocket:  fake.socket,
		TUIOSession: "test-session",
		PaneID:      "caller-pane",
		Timeout:     60 * time.Millisecond,
	})
	if err == nil || !strings.Contains(err.Error(), "did not become ready") {
		t.Fatalf("Open timeout error = %v", err)
	}
	if calls := fake.closeWindowCalls(); len(calls) != 1 || calls[0] != "pane-timeout" {
		t.Fatalf("cleanup close-window calls = %v", calls)
	}
	call := fake.newWindowRequests()[0]
	args := fakeCommandArgs(call)
	profileDir, err := flagValue(args, "-profile-dir")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(profileDir); !os.IsNotExist(err) {
		t.Fatalf("temporary profile dir still exists: %v", err)
	}
}

func TestOpenUnavailable(t *testing.T) {
	t.Setenv(envSocket, "")
	t.Setenv(envSession, "")
	_, err := Open(context.Background(), Options{URL: "https://example.feishu.cn/"})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Open without tuios env = %v, want ErrUnavailable", err)
	}
}

// --- fake kitty-browse control socket ---

type fakeControl struct {
	mu              sync.Mutex
	socket          string
	ln              net.Listener
	srv             *http.Server
	actions         []map[string]any
	quitCount       int
	legacyQuit      bool
	unsupportedQuit bool
}

func newFakeControl(socket string) (*fakeControl, error) {
	ln, err := net.Listen("unix", socket)
	if err != nil {
		return nil, fmt.Errorf("listen fake control socket: %w", err)
	}
	_ = os.Chmod(socket, 0o600)
	fc := &fakeControl{socket: socket, ln: ln}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/info", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"apiVersion":"v1","browserId":"browser-test","activeTabId":"tab-1","backend":"native-cdp","tabs":[{"id":"tab-1","targetId":"target-1","url":"https://example.feishu.cn/next/messenger/","title":"test","index":0,"active":true}]}`)
	})
	mux.HandleFunc("/v1/actions", func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		fc.mu.Lock()
		fc.actions = append(fc.actions, req)
		fc.mu.Unlock()
		action, _ := req["action"].(string)
		w.Header().Set("Content-Type", "application/json")
		switch action {
		case "eval":
			_, _ = io.WriteString(w, `{"apiVersion":"v1","id":"reply","ok":true,"result":true}`)
		case "cookies.get":
			_, _ = io.WriteString(w, `{"apiVersion":"v1","id":"reply","ok":true,"result":{"cookies":[{"name":"sid","value":"v1","domain":".example.com","path":"/","expires":1700000000,"httpOnly":true,"secure":true,"session":false,"sameSite":"Lax"}]}}`)
		case "quit":
			fc.mu.Lock()
			unsupported := fc.unsupportedQuit
			fc.mu.Unlock()
			if unsupported {
				_, _ = io.WriteString(w, `{"apiVersion":"v1","id":"reply","ok":false,"error":{"code":"unsupported_action","message":"unsupported action"}}`)
				return
			}
			_, _ = io.WriteString(w, `{"apiVersion":"v1","id":"reply","ok":true,"result":{"quitting":true}}`)
		default:
			_, _ = io.WriteString(w, `{"apiVersion":"v1","id":"reply","ok":false,"error":{"code":"unsupported_action","message":"unsupported action"}}`)
		}
	})
	mux.HandleFunc("/v1/quit", func(w http.ResponseWriter, r *http.Request) {
		fc.mu.Lock()
		legacy := fc.legacyQuit
		if !legacy {
			fc.quitCount++
		}
		fc.mu.Unlock()
		if legacy {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"apiVersion":"v1","id":"quit","ok":true,"result":{"quitting":true}}`)
	})
	fc.srv = &http.Server{Handler: mux}
	go func() { _ = fc.srv.Serve(ln) }()
	return fc, nil
}

func (fc *fakeControl) close() {
	_ = fc.srv.Close()
	_ = fc.ln.Close()
}

func (fc *fakeControl) actionRecords() []map[string]any {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	out := make([]map[string]any, 0, len(fc.actions))
	for _, rec := range fc.actions {
		out = append(out, cloneJSONMap(rec))
	}
	return out
}

func (fc *fakeControl) quitCountValue() int {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	return fc.quitCount
}

// --- fake tuios daemon ---

type fakeTUIOS struct {
	t            *testing.T
	socket       string
	ln           net.Listener
	mu           sync.Mutex
	windows      map[string]int
	newCalls     []map[string]any
	closeCalls   []string
	startControl bool
	windowID     string
	control      *fakeControl
}

func startFakeTUIOS(t *testing.T, startControl bool, windowID string) *fakeTUIOS {
	t.Helper()
	dir, err := os.MkdirTemp("", "gp-")
	if err != nil {
		t.Fatalf("create fake tuios dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "tuios.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatalf("listen fake tuios socket: %v", err)
	}
	f := &fakeTUIOS{
		t:            t,
		socket:       socket,
		ln:           ln,
		windows:      map[string]int{"caller-pane": 2},
		startControl: startControl,
		windowID:     windowID,
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serveConn(conn)
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		f.mu.Lock()
		ctl := f.control
		f.mu.Unlock()
		if ctl != nil {
			ctl.close()
		}
	})
	return f
}

type fakeTUIOSError struct {
	code string
	msg  string
}

func (e *fakeTUIOSError) Error() string { return e.msg }

func (f *fakeTUIOS) serveConn(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			return
		}
		var req struct {
			ID     int            `json:"id"`
			Verb   string         `json:"verb"`
			Params map[string]any `json:"params"`
		}
		if err := json.Unmarshal(line, &req); err != nil {
			return
		}
		result, callErr := f.handle(req.Verb, req.Params)
		resp := map[string]any{"id": req.ID}
		if callErr != nil {
			code, msg := "internal", callErr.Error()
			var te *fakeTUIOSError
			if errors.As(callErr, &te) {
				code, msg = te.code, te.msg
			}
			resp["error"] = map[string]any{"code": code, "message": msg}
		} else if result != nil {
			resp["result"] = result
		}
		data, _ := json.Marshal(resp)
		data = append(data, '\n')
		if _, err := conn.Write(data); err != nil {
			return
		}
	}
}

func (f *fakeTUIOS) handle(verb string, params map[string]any) (map[string]any, error) {
	switch verb {
	case "hello":
		return map[string]any{"type": "hello", "pane_grants": true}, nil
	case "list-windows":
		f.mu.Lock()
		windows := make([]map[string]any, 0, len(f.windows))
		for id, ws := range f.windows {
			windows = append(windows, map[string]any{"window_id": id, "workspace": ws})
		}
		f.mu.Unlock()
		return map[string]any{"type": "window_list", "windows": windows}, nil
	case "new-window":
		f.mu.Lock()
		f.newCalls = append(f.newCalls, cloneJSONMap(params))
		windowID := f.windowID
		startControl := f.startControl
		f.mu.Unlock()
		if startControl {
			sock, err := flagValue(fakeCommandArgs(params), "-control-socket")
			if err != nil {
				return nil, err
			}
			fc, err := newFakeControl(sock)
			if err != nil {
				return nil, err
			}
			f.mu.Lock()
			f.control = fc
			f.mu.Unlock()
		}
		workspace := 1
		if ws, ok := params["workspace"].(float64); ok && ws > 0 {
			workspace = int(ws)
		}
		f.mu.Lock()
		f.windows[windowID] = workspace
		f.mu.Unlock()
		name, _ := params["name"].(string)
		return map[string]any{"type": "window_created", "window_id": windowID, "name": name}, nil
	case "close-window":
		window, _ := params["window"].(string)
		f.mu.Lock()
		_, existed := f.windows[window]
		if existed {
			delete(f.windows, window)
		}
		f.closeCalls = append(f.closeCalls, window)
		f.mu.Unlock()
		if !existed {
			return nil, &fakeTUIOSError{code: "window_not_found", msg: "window not found"}
		}
		return map[string]any{"type": "ok"}, nil
	default:
		return nil, &fakeTUIOSError{code: "unknown_verb", msg: "unknown verb " + verb}
	}
}

func (f *fakeTUIOS) newWindowRequests() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]map[string]any, len(f.newCalls))
	copy(out, f.newCalls)
	return out
}

func (f *fakeTUIOS) closeWindowCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.closeCalls))
	copy(out, f.closeCalls)
	return out
}

func (f *fakeTUIOS) controlRef() *fakeControl {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.control
}

func cloneJSONMap(in map[string]any) map[string]any {
	raw, err := json.Marshal(in)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]any{}
	}
	return out
}

func fakeCommandArgs(params map[string]any) []string {
	switch v := params["command"].(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func flagValue(args []string, flag string) (string, error) {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1], nil
		}
	}
	return "", fmt.Errorf("missing %s", flag)
}
