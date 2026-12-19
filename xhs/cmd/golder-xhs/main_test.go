package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getan/golder-extras/internal/browserpane"
	"github.com/getan/golder-extras/internal/xhscli"
)

type fakeXhsCookieResult struct {
	cookies []browserpane.Cookie
	err     error
}

type fakeXhsLoginPane struct {
	mu      sync.Mutex
	results []fakeXhsCookieResult
	evals   []json.RawMessage
	closed  int
}

func (f *fakeXhsLoginPane) Cookies(ctx context.Context) ([]browserpane.Cookie, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.results) == 0 {
		return nil, nil
	}
	r := f.results[0]
	if len(f.results) > 1 {
		f.results = f.results[1:]
	}
	if r.err != nil {
		return nil, r.err
	}
	return append([]browserpane.Cookie(nil), r.cookies...), nil
}

func (f *fakeXhsLoginPane) Eval(ctx context.Context, script string) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.evals) == 0 {
		return json.RawMessage("true"), nil
	}
	r := f.evals[0]
	if len(f.evals) > 1 {
		f.evals = f.evals[1:]
	}
	return r, nil
}

func (f *fakeXhsLoginPane) Close(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed++
	return nil
}

func (f *fakeXhsLoginPane) closeCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

func fastXhsLoginPolling(t *testing.T) {
	t.Helper()
	oldPoll, oldTimeout := loginPollInterval, xhsLoginTimeout
	loginPollInterval = time.Millisecond
	xhsLoginTimeout = 2 * time.Second
	t.Cleanup(func() {
		loginPollInterval = oldPoll
		xhsLoginTimeout = oldTimeout
	})
}

func TestXhsLoginInPaneSyncsCookiesAndCloses(t *testing.T) {
	fastXhsLoginPolling(t)
	pane := &fakeXhsLoginPane{results: []fakeXhsCookieResult{
		{err: errors.New("execution context destroyed")},
		{cookies: []browserpane.Cookie{{Name: "a1", Value: "cookie", Domain: ".xiaohongshu.com"}}},
		{cookies: []browserpane.Cookie{{
			Name: "web_session", Value: "s1", Domain: ".xiaohongshu.com", Path: "/",
			Expires: 1700000000, HTTPOnly: true, Secure: true, SameSite: "Lax",
		}}},
	}}
	var out bytes.Buffer
	var openedURL string
	var synced []browserpane.Cookie
	syncCalls := 0
	open := func(ctx context.Context, url string) (loginPane, error) {
		openedURL = url
		return pane, nil
	}
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (xhscli.Status, error) {
		syncCalls++
		synced = append([]browserpane.Cookie(nil), cookies...)
		return xhscli.Status{LoggedIn: true}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	handled, err := loginInPane(ctx, &out, open, syncCookies)
	if err != nil || !handled {
		t.Fatalf("loginInPane = %v, %v", handled, err)
	}
	if openedURL != xhsLoginURL {
		t.Fatalf("opened URL = %q, want %q", openedURL, xhsLoginURL)
	}
	if syncCalls != 1 || len(synced) != 1 || synced[0].Name != "web_session" {
		t.Fatalf("syncCalls=%d synced=%+v", syncCalls, synced)
	}
	if pane.closeCalls() != 1 {
		t.Fatalf("pane Close calls = %d, want 1", pane.closeCalls())
	}
	if !strings.Contains(out.String(), "登录会话已同步到后台浏览器") {
		t.Fatalf("output = %q", out.String())
	}
}

func TestXhsLoginInPaneImportPendingIsNonFatal(t *testing.T) {
	fastXhsLoginPolling(t)
	pane := &fakeXhsLoginPane{results: []fakeXhsCookieResult{{cookies: []browserpane.Cookie{{Name: "web_session", Value: "s1", Domain: ".xiaohongshu.com"}}}}}
	var out bytes.Buffer
	open := func(ctx context.Context, url string) (loginPane, error) { return pane, nil }
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (xhscli.Status, error) {
		return xhscli.Status{Browser: true, ImportPending: true}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	handled, err := loginInPane(ctx, &out, open, syncCookies)
	if !handled || err != nil {
		t.Fatalf("loginInPane pending = %v, %v", handled, err)
	}
	if pane.closeCalls() != 1 {
		t.Fatalf("pane Close calls = %d, want 1", pane.closeCalls())
	}
	if !strings.Contains(out.String(), "登录会话已导入，后台浏览器仍在加载，稍后会自动生效。") {
		t.Fatalf("pending output = %q", out.String())
	}
}

func TestXhsLoginInPaneFallsBackWhenOpenFails(t *testing.T) {
	var out bytes.Buffer
	open := func(ctx context.Context, url string) (loginPane, error) {
		return nil, errors.New("kitty-browse is not on PATH")
	}
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (xhscli.Status, error) {
		t.Fatal("syncCookies must not be called when the pane cannot open")
		return xhscli.Status{}, nil
	}
	handled, err := loginInPane(context.Background(), &out, open, syncCookies)
	if handled || err != nil {
		t.Fatalf("loginInPane = %v, %v", handled, err)
	}
	if !strings.Contains(out.String(), "改用独立 Chrome 窗口") {
		t.Fatalf("fallback output = %q", out.String())
	}
}

func TestXhsLoginInPaneCancellationClosesPane(t *testing.T) {
	fastXhsLoginPolling(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	pane := &fakeXhsLoginPane{}
	var out bytes.Buffer
	open := func(ctx context.Context, url string) (loginPane, error) { return pane, nil }
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (xhscli.Status, error) {
		t.Fatal("syncCookies must not be called after cancellation")
		return xhscli.Status{}, nil
	}
	handled, err := loginInPane(ctx, &out, open, syncCookies)
	if !handled || err != nil {
		t.Fatalf("loginInPane = %v, %v", handled, err)
	}
	if pane.closeCalls() != 1 {
		t.Fatalf("pane Close calls = %d, want 1", pane.closeCalls())
	}
}

func TestXhsLoginInPaneTimeoutClosesPane(t *testing.T) {
	fastXhsLoginPolling(t)
	xhsLoginTimeout = 20 * time.Millisecond
	pane := &fakeXhsLoginPane{}
	var out bytes.Buffer
	open := func(ctx context.Context, url string) (loginPane, error) { return pane, nil }
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (xhscli.Status, error) {
		t.Fatal("syncCookies must not be called after timeout")
		return xhscli.Status{}, nil
	}
	handled, err := loginInPane(context.Background(), &out, open, syncCookies)
	if !handled || err == nil || !strings.Contains(err.Error(), "等待小红书登录超时") {
		t.Fatalf("loginInPane timeout = %v, %v", handled, err)
	}
	if pane.closeCalls() != 1 {
		t.Fatalf("pane Close calls = %d, want 1", pane.closeCalls())
	}
}

func TestXhsLoginInPaneSyncErrorClosesPane(t *testing.T) {
	fastXhsLoginPolling(t)
	pane := &fakeXhsLoginPane{results: []fakeXhsCookieResult{{cookies: []browserpane.Cookie{{Name: "web_session", Value: "s1", Domain: ".xiaohongshu.com"}}}}}
	var out bytes.Buffer
	open := func(ctx context.Context, url string) (loginPane, error) { return pane, nil }
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (xhscli.Status, error) {
		return xhscli.Status{}, errors.New("daemon unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	handled, err := loginInPane(ctx, &out, open, syncCookies)
	if !handled || err == nil || !strings.Contains(err.Error(), "同步小红书登录状态到后台浏览器失败") {
		t.Fatalf("loginInPane sync error = %v, %v", handled, err)
	}
	if pane.closeCalls() != 1 {
		t.Fatalf("pane Close calls = %d, want 1", pane.closeCalls())
	}
}

func TestXhsBrowserCookiesFromPanePreservesFields(t *testing.T) {
	converted := browserCookiesFromPane([]browserpane.Cookie{{
		Name: "web_session", Value: "v1", Domain: ".xiaohongshu.com", Path: "/",
		Expires: 1700000000, HTTPOnly: true, Secure: true, Session: false, SameSite: "Lax",
	}})
	if len(converted) != 1 {
		t.Fatalf("converted = %+v", converted)
	}
	c := converted[0]
	if c.Name != "web_session" || c.Value != "v1" || c.Domain != ".xiaohongshu.com" || c.Path != "/" ||
		c.Expires != 1700000000 || !c.HTTPOnly || !c.Secure || c.Session || c.SameSite != "Lax" {
		t.Fatalf("converted cookie = %+v", c)
	}
}

func TestXhsLoginProfileDirLivesUnderStateDir(t *testing.T) {
	state, err := xhscli.OpenState(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := loginProfileDir(state)
	if filepath.Dir(dir) != state.Dir || filepath.Base(dir) != "chrome-login-profile" {
		t.Fatalf("loginProfileDir = %q, want under state dir %q", dir, state.Dir)
	}
	if rel, err := filepath.Rel(state.Dir, dir); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("login profile escapes state dir: rel=%q err=%v", rel, err)
	}
}

func TestXhsLoginInPaneWaitsForRealLogin(t *testing.T) {
	fastXhsLoginPolling(t)
	guest := []browserpane.Cookie{{Name: "web_session", Value: "guest", Domain: ".xiaohongshu.com"}}
	pane := &fakeXhsLoginPane{
		results: []fakeXhsCookieResult{{cookies: guest}},
		evals:   []json.RawMessage{json.RawMessage("false"), json.RawMessage("false"), json.RawMessage("true")},
	}
	var out bytes.Buffer
	open := func(ctx context.Context, url string) (loginPane, error) { return pane, nil }
	syncCalls := 0
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (xhscli.Status, error) {
		syncCalls++
		return xhscli.Status{LoggedIn: true}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	handled, err := loginInPane(ctx, &out, open, syncCookies)
	if !handled || err != nil {
		t.Fatalf("loginInPane = %v, %v", handled, err)
	}
	if syncCalls != 1 {
		t.Fatalf("syncCalls = %d, want 1 after real login", syncCalls)
	}
	if pane.closeCalls() != 1 {
		t.Fatalf("pane Close calls = %d, want 1", pane.closeCalls())
	}
}
