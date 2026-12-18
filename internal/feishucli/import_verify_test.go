package feishucli

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const feishuVerifyTestURL = "https://example.feishu.cn/next/messenger/"

type fakeImportedLoginBrowser struct {
	mu          sync.Mutex
	calls       int
	navigations []string
	navErr      error
	loggedIn    func(call int) (bool, error)
	onNavigate  func()
}

func (f *fakeImportedLoginBrowser) LoggedIn(ctx context.Context) (bool, error) {
	f.mu.Lock()
	f.calls++
	call := f.calls
	fn := f.loggedIn
	f.mu.Unlock()
	if fn == nil {
		return false, nil
	}
	return fn(call)
}

func (f *fakeImportedLoginBrowser) navigate(ctx context.Context, target string) error {
	f.mu.Lock()
	f.navigations = append(f.navigations, target)
	navErr := f.navErr
	onNavigate := f.onNavigate
	f.mu.Unlock()
	if onNavigate != nil {
		onNavigate()
	}
	return navErr
}

func (f *fakeImportedLoginBrowser) snapshot() (int, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls, append([]string(nil), f.navigations...)
}

func setupFeishuImportVerifyTest(t *testing.T) {
	t.Helper()
	t.Setenv("GOLDER_FEISHU_URL", feishuVerifyTestURL)
	oldWindow, oldDelay, oldPeriod, oldTimeout, oldPoll :=
		feishuImportVerifyWindow, feishuImportReenterDelay, feishuImportReenterPeriod,
		feishuImportReenterTimeout, feishuImportPollInterval
	feishuImportVerifyWindow = 200 * time.Millisecond
	feishuImportReenterDelay = 5 * time.Millisecond
	feishuImportReenterPeriod = 50 * time.Millisecond
	feishuImportReenterTimeout = 50 * time.Millisecond
	feishuImportPollInterval = time.Millisecond
	t.Cleanup(func() {
		feishuImportVerifyWindow, feishuImportReenterDelay, feishuImportReenterPeriod,
			feishuImportReenterTimeout, feishuImportPollInterval =
			oldWindow, oldDelay, oldPeriod, oldTimeout, oldPoll
	})
}

func TestVerifyImportedFeishuLoginRetriesTransientLoginPage(t *testing.T) {
	setupFeishuImportVerifyTest(t)
	var navigated atomic.Bool
	browser := &fakeImportedLoginBrowser{
		loggedIn: func(call int) (bool, error) {
			return navigated.Load(), nil
		},
		onNavigate: func() { navigated.Store(true) },
	}
	svc := NewService(State{Dir: t.TempDir()}, nil)
	if err := svc.verifyImportedLogin(context.Background(), browser); err != nil {
		t.Fatalf("verifyImportedLogin: %v", err)
	}
	calls, navs := browser.snapshot()
	if calls < 2 {
		t.Fatalf("LoggedIn calls = %d, want retries before success", calls)
	}
	if len(navs) == 0 || navs[0] != feishuVerifyTestURL {
		t.Fatalf("navigations = %v, want %q", navs, feishuVerifyTestURL)
	}
}

func TestVerifyImportedFeishuLoginRetriesTransientEvalError(t *testing.T) {
	setupFeishuImportVerifyTest(t)
	var calls atomic.Int32
	browser := &fakeImportedLoginBrowser{
		loggedIn: func(call int) (bool, error) {
			if calls.Add(1) < 3 {
				return false, errors.New("execution context destroyed")
			}
			return true, nil
		},
	}
	svc := NewService(State{Dir: t.TempDir()}, nil)
	if err := svc.verifyImportedLogin(context.Background(), browser); err != nil {
		t.Fatalf("verifyImportedLogin: %v", err)
	}
}

func TestVerifyImportedFeishuLoginTimesOut(t *testing.T) {
	setupFeishuImportVerifyTest(t)
	feishuImportVerifyWindow = 30 * time.Millisecond
	feishuImportReenterDelay = 5 * time.Millisecond
	browser := &fakeImportedLoginBrowser{
		loggedIn: func(call int) (bool, error) { return false, nil },
	}
	svc := NewService(State{Dir: t.TempDir()}, nil)
	err := svc.verifyImportedLogin(context.Background(), browser)
	if !errors.Is(err, ErrLoginRequired) {
		t.Fatalf("verifyImportedLogin error = %v, want ErrLoginRequired", err)
	}
	_, navs := browser.snapshot()
	if len(navs) == 0 {
		t.Fatal("expected at least one re-navigation attempt before timeout")
	}
}

func TestVerifyImportedFeishuLoginPropagatesConnectionError(t *testing.T) {
	setupFeishuImportVerifyTest(t)
	var calls atomic.Int32
	browser := &fakeImportedLoginBrowser{
		loggedIn: func(call int) (bool, error) {
			calls.Add(1)
			return false, errors.New("CDP connection closed")
		},
	}
	svc := NewService(State{Dir: t.TempDir()}, nil)
	err := svc.verifyImportedLogin(context.Background(), browser)
	if err == nil || !strings.Contains(err.Error(), "CDP connection closed") {
		t.Fatalf("verifyImportedLogin error = %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("LoggedIn calls = %d, want immediate connection failure", calls.Load())
	}
}
