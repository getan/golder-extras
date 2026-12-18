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
	oldWindow, oldPoll := feishuImportVerifyWindow, feishuImportPollInterval
	feishuImportVerifyWindow = 200 * time.Millisecond
	feishuImportPollInterval = time.Millisecond
	t.Cleanup(func() {
		feishuImportVerifyWindow, feishuImportPollInterval = oldWindow, oldPoll
	})
}

func TestVerifyImportedFeishuLoginPollsUntilReadyWithoutRenavigation(t *testing.T) {
	setupFeishuImportVerifyTest(t)
	var calls atomic.Int32
	browser := &fakeImportedLoginBrowser{
		loggedIn: func(call int) (bool, error) {
			return calls.Add(1) >= 3, nil
		},
	}
	svc := NewService(State{Dir: t.TempDir()}, nil)
	if err := svc.verifyImportedLogin(context.Background(), browser); err != nil {
		t.Fatalf("verifyImportedLogin: %v", err)
	}
	callCount, navs := browser.snapshot()
	if callCount < 3 {
		t.Fatalf("LoggedIn calls = %d, want polling retries before success", callCount)
	}
	if len(navs) != 0 {
		t.Fatalf("verifyImportedLogin must not force re-navigate, got %v", navs)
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
	browser := &fakeImportedLoginBrowser{
		loggedIn: func(call int) (bool, error) { return false, nil },
	}
	svc := NewService(State{Dir: t.TempDir()}, nil)
	err := svc.verifyImportedLogin(context.Background(), browser)
	if !errors.Is(err, errImportVerifyPending) {
		t.Fatalf("verifyImportedLogin error = %v, want errImportVerifyPending", err)
	}
	_, navs := browser.snapshot()
	if len(navs) != 0 {
		t.Fatalf("verifyImportedLogin must not force re-navigate, got %v", navs)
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
