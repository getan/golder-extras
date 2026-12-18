package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getan/golder-extras/internal/browserpane"
	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/feishucli"
)

type fakeEvalResult struct {
	raw string
	err error
}

type fakeLoginPane struct {
	mu          sync.Mutex
	evalResults []fakeEvalResult
	evalCalls   int
	cookies     []browserpane.Cookie
	cookiesErr  error
	closed      int
	closeErr    error
}

func (f *fakeLoginPane) Eval(ctx context.Context, script string) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.evalCalls++
	if len(f.evalResults) == 0 {
		return nil, errors.New("no eval results configured")
	}
	idx := f.evalCalls - 1
	if idx >= len(f.evalResults) {
		idx = len(f.evalResults) - 1
	}
	result := f.evalResults[idx]
	if result.err != nil {
		return nil, result.err
	}
	return json.RawMessage(result.raw), nil
}

func (f *fakeLoginPane) Cookies(ctx context.Context) ([]browserpane.Cookie, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cookiesErr != nil {
		return nil, f.cookiesErr
	}
	return append([]browserpane.Cookie(nil), f.cookies...), nil
}

func (f *fakeLoginPane) Close(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed++
	return f.closeErr
}

func (f *fakeLoginPane) snapshot() (evalCalls, closed int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.evalCalls, f.closed
}

func fastLoginPolling(t *testing.T) {
	t.Helper()
	old := loginPollInterval
	loginPollInterval = time.Millisecond
	t.Cleanup(func() { loginPollInterval = old })
}

func TestLoginInPaneSyncsCookiesAndCloses(t *testing.T) {
	fastLoginPolling(t)
	pane := &fakeLoginPane{
		evalResults: []fakeEvalResult{
			{err: errors.New("execution context destroyed")},
			{raw: `{"href":"https://accounts.feishu.cn/accounts/page/login","ready":"true"}`},
			{raw: `{"href":"https://example.feishu.cn/next/messenger/","ready":"true"}`},
		},
		cookies: []browserpane.Cookie{{
			Name: "sid", Value: "v1", Domain: ".feishu.cn", Path: "/",
			Expires: 1700000000, HTTPOnly: true, Secure: true, SameSite: "Lax",
		}},
	}
	var out bytes.Buffer
	var openedURL string
	var synced []browserpane.Cookie
	open := func(ctx context.Context, url string) (loginPane, error) {
		openedURL = url
		return pane, nil
	}
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (feishucli.Status, error) {
		synced = append([]browserpane.Cookie(nil), cookies...)
		return feishucli.Status{LoggedIn: true}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	handled, err := loginInPane(ctx, &out, "https://example.feishu.cn/next/messenger/", open, syncCookies)
	if err != nil || !handled {
		t.Fatalf("loginInPane = %v, %v", handled, err)
	}
	if openedURL != "https://example.feishu.cn/next/messenger/" {
		t.Fatalf("opened URL = %q", openedURL)
	}
	if len(synced) != 1 || synced[0].Name != "sid" || synced[0].Value != "v1" ||
		synced[0].Domain != ".feishu.cn" || synced[0].Expires != 1700000000 ||
		!synced[0].HTTPOnly || !synced[0].Secure || synced[0].SameSite != "Lax" {
		t.Fatalf("synced cookies = %+v", synced)
	}
	evalCalls, closed := pane.snapshot()
	if evalCalls != 3 {
		t.Fatalf("eval calls = %d, want 3", evalCalls)
	}
	if closed != 1 {
		t.Fatalf("pane Close calls = %d, want 1", closed)
	}
	text := out.String()
	for _, want := range []string{"飞书登录面板", "已检测到飞书登录状态。", "登录会话已同步到后台浏览器。"} {
		if !strings.Contains(text, want) {
			t.Fatalf("output missing %q: %s", want, text)
		}
	}
}

func TestLoginInPaneImportedPendingIsNonFatal(t *testing.T) {
	fastLoginPolling(t)
	pane := &fakeLoginPane{
		evalResults: []fakeEvalResult{{raw: `{"href":"https://example.feishu.cn/next/messenger/","ready":"true"}`}},
		cookies:     []browserpane.Cookie{{Name: "sid", Value: "v1", Domain: ".feishu.cn"}},
	}
	var out bytes.Buffer
	open := func(ctx context.Context, url string) (loginPane, error) { return pane, nil }
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (feishucli.Status, error) {
		return feishucli.Status{Browser: true, ImportPending: true}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	handled, err := loginInPane(ctx, &out, "https://example.feishu.cn/next/messenger/", open, syncCookies)
	if !handled || err != nil {
		t.Fatalf("loginInPane pending = %v, %v", handled, err)
	}
	if _, closed := pane.snapshot(); closed != 1 {
		t.Fatalf("pane Close calls = %d, want 1", closed)
	}
	if !strings.Contains(out.String(), "登录会话已导入，后台浏览器仍在加载，稍后会自动生效。") {
		t.Fatalf("pending output = %q", out.String())
	}
}

func TestLoginInPaneFallsBackWhenOpenFails(t *testing.T) {
	var out bytes.Buffer
	open := func(ctx context.Context, url string) (loginPane, error) {
		return nil, errors.New("kitty-browse is not on PATH")
	}
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (feishucli.Status, error) {
		t.Fatal("syncCookies must not be called when the pane cannot open")
		return feishucli.Status{}, nil
	}
	handled, err := loginInPane(context.Background(), &out,
		"https://example.feishu.cn/next/messenger/", open, syncCookies)
	if handled || err != nil {
		t.Fatalf("loginInPane = %v, %v", handled, err)
	}
	if !strings.Contains(out.String(), "改用独立 Chrome 窗口") {
		t.Fatalf("fallback output = %q", out.String())
	}
}

func TestLoginInPaneCancellationClosesPane(t *testing.T) {
	fastLoginPolling(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	pane := &fakeLoginPane{
		evalResults: []fakeEvalResult{{raw: `{"href":"https://example.feishu.cn/next/messenger/","ready":"false"}`}},
	}
	var out bytes.Buffer
	open := func(ctx context.Context, url string) (loginPane, error) { return pane, nil }
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (feishucli.Status, error) {
		t.Fatal("syncCookies must not be called after cancellation")
		return feishucli.Status{}, nil
	}
	handled, err := loginInPane(ctx, &out, "https://example.feishu.cn/next/messenger/", open, syncCookies)
	if !handled || err != nil {
		t.Fatalf("loginInPane = %v, %v", handled, err)
	}
	if _, closed := pane.snapshot(); closed != 1 {
		t.Fatalf("pane Close calls = %d, want 1", closed)
	}
}

func TestLoginInPaneTimeoutClosesPane(t *testing.T) {
	oldPoll, oldTimeout := loginPollInterval, feishuLoginTimeout
	loginPollInterval = time.Millisecond
	feishuLoginTimeout = 20 * time.Millisecond
	t.Cleanup(func() {
		loginPollInterval = oldPoll
		feishuLoginTimeout = oldTimeout
	})
	pane := &fakeLoginPane{
		evalResults: []fakeEvalResult{{raw: `{"href":"https://accounts.feishu.cn/accounts/page/login","ready":"false"}`}},
	}
	var out bytes.Buffer
	open := func(ctx context.Context, url string) (loginPane, error) { return pane, nil }
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (feishucli.Status, error) {
		t.Fatal("syncCookies must not be called after timeout")
		return feishucli.Status{}, nil
	}
	handled, err := loginInPane(context.Background(), &out,
		"https://example.feishu.cn/next/messenger/", open, syncCookies)
	if !handled || err == nil || !strings.Contains(err.Error(), "等待飞书登录超时") {
		t.Fatalf("loginInPane timeout = %v, %v", handled, err)
	}
	if _, closed := pane.snapshot(); closed != 1 {
		t.Fatalf("pane Close calls = %d, want 1", closed)
	}
}

func TestLoginInPaneSyncErrorClosesPane(t *testing.T) {
	fastLoginPolling(t)
	pane := &fakeLoginPane{
		evalResults: []fakeEvalResult{{raw: `{"href":"https://example.feishu.cn/next/messenger/","ready":"true"}`}},
		cookies:     []browserpane.Cookie{{Name: "sid", Value: "v1", Domain: ".feishu.cn"}},
	}
	var out bytes.Buffer
	open := func(ctx context.Context, url string) (loginPane, error) { return pane, nil }
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (feishucli.Status, error) {
		return feishucli.Status{}, errors.New("daemon unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	handled, err := loginInPane(ctx, &out, "https://example.feishu.cn/next/messenger/", open, syncCookies)
	if !handled || err == nil || !strings.Contains(err.Error(), "同步飞书登录状态到后台浏览器失败") {
		t.Fatalf("loginInPane sync error = %v, %v", handled, err)
	}
	if _, closed := pane.snapshot(); closed != 1 {
		t.Fatalf("pane Close calls = %d, want 1", closed)
	}
}

func TestSyncFeishuCookiesRPC(t *testing.T) {
	dir, err := os.MkdirTemp("", "gfs-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	state, err := feishucli.OpenState(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cookiesCh := make(chan []feishucli.BrowserCookie, 1)
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- daemon.Serve(ctx, state, func(ctx context.Context, req daemon.Request) (any, error) {
			if req.Method != "import_cookies" {
				return nil, fmt.Errorf("unexpected method %q", req.Method)
			}
			var p struct {
				Cookies []feishucli.BrowserCookie `json:"cookies"`
			}
			if err := json.Unmarshal(req.Params, &p); err != nil {
				return nil, err
			}
			cookiesCh <- p.Cookies
			return feishucli.Status{LoggedIn: true}, nil
		})
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, statErr := os.Stat(state.Socket); statErr == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("daemon socket was not created")
		}
		time.Sleep(10 * time.Millisecond)
	}
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	st, err := syncFeishuCookies(callCtx, state, []browserpane.Cookie{{
		Name: "sid", Value: "v1", Domain: ".feishu.cn", Path: "/",
		Expires: 1700000000, HTTPOnly: true, Secure: true, SameSite: "Lax",
	}})
	callCancel()
	if err != nil || !st.LoggedIn {
		t.Fatalf("syncFeishuCookies = %+v, %v", st, err)
	}
	select {
	case got := <-cookiesCh:
		if len(got) != 1 || got[0].Name != "sid" || got[0].Value != "v1" ||
			got[0].Domain != ".feishu.cn" || got[0].Path != "/" ||
			got[0].Expires != 1700000000 || !got[0].HTTPOnly || !got[0].Secure ||
			got[0].SameSite != "Lax" {
			t.Fatalf("converted cookies = %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("import_cookies handler did not receive cookies")
	}
	cancel()
	select {
	case err := <-serveErr:
		if err != nil {
			t.Fatalf("daemon.Serve returned: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("daemon.Serve did not stop")
	}
}
