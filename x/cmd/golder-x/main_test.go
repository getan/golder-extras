package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getan/golder-extras/internal/browserpane"
	"github.com/getan/golder-extras/internal/xcli"
)

type fakeCookieResult struct {
	cookies []browserpane.Cookie
	err     error
}

type fakeLoginPane struct {
	mu      sync.Mutex
	results []fakeCookieResult
	closed  int
}

func (f *fakeLoginPane) Cookies(ctx context.Context) ([]browserpane.Cookie, error) {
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

func (f *fakeLoginPane) Close(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed++
	return nil
}

func (f *fakeLoginPane) closeCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

func fastXLoginPolling(t *testing.T) {
	t.Helper()
	oldPoll, oldTimeout := loginPollInterval, xLoginTimeout
	loginPollInterval = time.Millisecond
	xLoginTimeout = 2 * time.Second
	t.Cleanup(func() {
		loginPollInterval = oldPoll
		xLoginTimeout = oldTimeout
	})
}

func TestXLoginInPaneSyncsCookiesAndCloses(t *testing.T) {
	fastXLoginPolling(t)
	pane := &fakeLoginPane{results: []fakeCookieResult{
		{err: errors.New("execution context destroyed")},
		{cookies: []browserpane.Cookie{{Name: "guest_id", Value: "g1", Domain: ".x.com"}}},
		{cookies: []browserpane.Cookie{{
			Name: "auth_token", Value: "a1", Domain: ".x.com", Path: "/",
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
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (xcli.Status, error) {
		syncCalls++
		synced = append([]browserpane.Cookie(nil), cookies...)
		return xcli.Status{LoggedIn: true}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	handled, err := loginInPane(ctx, &out, open, syncCookies)
	if err != nil || !handled {
		t.Fatalf("loginInPane = %v, %v", handled, err)
	}
	if openedURL != xLoginURL {
		t.Fatalf("opened URL = %q, want %q", openedURL, xLoginURL)
	}
	if syncCalls != 1 || len(synced) != 1 || synced[0].Name != "auth_token" {
		t.Fatalf("syncCalls=%d synced=%+v", syncCalls, synced)
	}
	if pane.closeCalls() != 1 {
		t.Fatalf("pane Close calls = %d, want 1", pane.closeCalls())
	}
	if !strings.Contains(out.String(), "登录会话已同步到后台浏览器") {
		t.Fatalf("output = %q", out.String())
	}
}

func TestXLoginInPaneImportPendingIsNonFatal(t *testing.T) {
	fastXLoginPolling(t)
	pane := &fakeLoginPane{results: []fakeCookieResult{{cookies: []browserpane.Cookie{{Name: "auth_token", Value: "a1", Domain: ".x.com"}}}}}
	var out bytes.Buffer
	open := func(ctx context.Context, url string) (loginPane, error) { return pane, nil }
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (xcli.Status, error) {
		return xcli.Status{Browser: true, ImportPending: true}, nil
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

func TestXLoginInPaneFallsBackWhenOpenFails(t *testing.T) {
	var out bytes.Buffer
	open := func(ctx context.Context, url string) (loginPane, error) {
		return nil, errors.New("kitty-browse is not on PATH")
	}
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (xcli.Status, error) {
		t.Fatal("syncCookies must not be called when the pane cannot open")
		return xcli.Status{}, nil
	}
	handled, err := loginInPane(context.Background(), &out, open, syncCookies)
	if handled || err != nil {
		t.Fatalf("loginInPane = %v, %v", handled, err)
	}
	if !strings.Contains(out.String(), "改用独立 Chrome 窗口") {
		t.Fatalf("fallback output = %q", out.String())
	}
}

func TestXLoginInPaneCancellationClosesPane(t *testing.T) {
	fastXLoginPolling(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	pane := &fakeLoginPane{}
	var out bytes.Buffer
	open := func(ctx context.Context, url string) (loginPane, error) { return pane, nil }
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (xcli.Status, error) {
		t.Fatal("syncCookies must not be called after cancellation")
		return xcli.Status{}, nil
	}
	handled, err := loginInPane(ctx, &out, open, syncCookies)
	if !handled || err != nil {
		t.Fatalf("loginInPane = %v, %v", handled, err)
	}
	if pane.closeCalls() != 1 {
		t.Fatalf("pane Close calls = %d, want 1", pane.closeCalls())
	}
}

func TestXLoginInPaneTimeoutClosesPane(t *testing.T) {
	fastXLoginPolling(t)
	xLoginTimeout = 20 * time.Millisecond
	pane := &fakeLoginPane{}
	var out bytes.Buffer
	open := func(ctx context.Context, url string) (loginPane, error) { return pane, nil }
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (xcli.Status, error) {
		t.Fatal("syncCookies must not be called after timeout")
		return xcli.Status{}, nil
	}
	handled, err := loginInPane(context.Background(), &out, open, syncCookies)
	if !handled || err == nil || !strings.Contains(err.Error(), "等待 X 登录超时") {
		t.Fatalf("loginInPane timeout = %v, %v", handled, err)
	}
	if pane.closeCalls() != 1 {
		t.Fatalf("pane Close calls = %d, want 1", pane.closeCalls())
	}
}

func TestXLoginInPaneSyncErrorClosesPane(t *testing.T) {
	fastXLoginPolling(t)
	pane := &fakeLoginPane{results: []fakeCookieResult{{cookies: []browserpane.Cookie{{Name: "auth_token", Value: "a1", Domain: ".x.com"}}}}}
	var out bytes.Buffer
	open := func(ctx context.Context, url string) (loginPane, error) { return pane, nil }
	syncCookies := func(ctx context.Context, cookies []browserpane.Cookie) (xcli.Status, error) {
		return xcli.Status{}, errors.New("daemon unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	handled, err := loginInPane(ctx, &out, open, syncCookies)
	if !handled || err == nil || !strings.Contains(err.Error(), "同步 X 登录状态到后台浏览器失败") {
		t.Fatalf("loginInPane sync error = %v, %v", handled, err)
	}
	if pane.closeCalls() != 1 {
		t.Fatalf("pane Close calls = %d, want 1", pane.closeCalls())
	}
}

func TestXBrowserCookiesFromPanePreservesFields(t *testing.T) {
	converted := browserCookiesFromPane([]browserpane.Cookie{{
		Name: "auth_token", Value: "v1", Domain: ".x.com", Path: "/",
		Expires: 1700000000, HTTPOnly: true, Secure: true, Session: false, SameSite: "Lax",
	}})
	if len(converted) != 1 {
		t.Fatalf("converted = %+v", converted)
	}
	c := converted[0]
	if c.Name != "auth_token" || c.Value != "v1" || c.Domain != ".x.com" || c.Path != "/" ||
		c.Expires != 1700000000 || !c.HTTPOnly || !c.Secure || c.Session || c.SameSite != "Lax" {
		t.Fatalf("converted cookie = %+v", c)
	}
}

func TestXLoginProfileDirLivesUnderStateDir(t *testing.T) {
	state, err := xcli.OpenState(t.TempDir())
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

func TestXLoginCooldown(t *testing.T) {
	state, err := xcli.OpenState(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOLDER_X_LOGIN_COOLDOWN", "1m")
	if wait := loginCooldownRemaining(state); wait != 0 {
		t.Fatalf("initial cooldown = %v, want 0", wait)
	}
	if err := recordLoginAttempt(state); err != nil {
		t.Fatal(err)
	}
	if wait := loginCooldownRemaining(state); wait <= 0 || wait > time.Minute {
		t.Fatalf("after attempt cooldown = %v, want (0, 1m]", wait)
	}
	info, err := os.Stat(loginCooldownPath(state))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("cooldown file mode = %o, want 600", info.Mode().Perm())
	}
	t.Setenv("GOLDER_X_LOGIN_COOLDOWN", "0")
	if wait := loginCooldownRemaining(state); wait != 0 {
		t.Fatalf("disabled cooldown = %v, want 0", wait)
	}
}
