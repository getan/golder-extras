package feishucli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestIsConnectionErrorRecognizesCDPWriteFailures(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"write msg timeout", errors.New("create page: failed to write msg: failed to acquire lock: context deadline exceeded"), true},
		{"acquire lock", errors.New("failed to acquire lock: context deadline exceeded"), true},
		{"wrapped sentinel", fmt.Errorf("create page: %w", wrapCDPConnectionError(context.DeadlineExceeded)), true},
		{"cdp closed", errors.New("CDP connection closed: EOF"), true},
		{"browser stopped", errors.New("browser is not running"), true},
		{"connect failed", errors.New("connect to Chrome CDP: dial tcp: connection refused"), true},
		{"protocol error", errors.New("CDP: Invalid parameters"), false},
		{"page script error", errors.New("page script failed: TypeError"), false},
		{"bare deadline", context.DeadlineExceeded, false},
		{"nil", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isConnectionError(tc.err); got != tc.want {
				t.Fatalf("isConnectionError(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestCDPConnWriteLockTimeoutShutsDownAndWakesWaiters(t *testing.T) {
	c := &cdpConn{
		writeSem: make(chan struct{}, 1),
		pending:  make(map[int64]chan cdpReply),
		closed:   make(chan struct{}),
	}
	c.writeSem <- struct{}{} // simulate another write holding the lock
	waiter := make(chan cdpReply, 1)
	c.pending[99] = waiter

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	_, err := c.send(ctx, "Target.createTarget", map[string]any{"url": "about:blank"}, "")
	if err == nil {
		t.Fatal("expected write lock timeout")
	}
	for _, want := range []string{"failed to write msg", "failed to acquire lock", "context deadline exceeded"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err, want)
		}
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error %v does not unwrap to context.DeadlineExceeded", err)
	}
	if !errors.Is(err, errCDPConnectionClosed) {
		t.Errorf("error %v is not a CDP connection error", err)
	}
	if !isConnectionError(err) {
		t.Errorf("isConnectionError(%v) = false", err)
	}
	select {
	case <-c.closed:
	default:
		t.Fatal("lock timeout did not shut down the connection")
	}
	select {
	case reply := <-waiter:
		if !errors.Is(reply.err, errCDPConnectionClosed) {
			t.Fatalf("waiter error = %v, want CDP connection error", reply.err)
		}
	case <-time.After(time.Second):
		t.Fatal("shutdown did not wake pending waiter")
	}
	if _, err := c.send(context.Background(), "Runtime.evaluate", nil, ""); err == nil || !isConnectionError(err) {
		t.Fatalf("send after shutdown = %v, want connection error", err)
	}
}

func dialTestCDP(t *testing.T, socket string) *cdpConn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		},
	}
	t.Cleanup(tr.CloseIdleConnections)
	wsConn, _, err := websocket.Dial(ctx, "ws://cdp/control", &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: tr},
	})
	if err != nil {
		t.Fatalf("dial fake CDP: %v", err)
	}
	return newCDPConn(wsConn)
}

func TestCDPConnShutdownClosesUnderlyingWebSocket(t *testing.T) {
	_, socket := startFakeCDP(t)
	c := dialTestCDP(t, socket)
	c.shutdown(errors.New("write lock stuck"))
	select {
	case <-c.closed:
	case <-time.After(time.Second):
		t.Fatal("shutdown did not close channel")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := c.conn.Write(ctx, websocket.MessageText, []byte("after-shutdown")); err == nil {
		t.Fatal("underlying websocket is still writable after shutdown")
	}
	c.close()
}

func TestBrowserEnsurePageReturnsConnectionErrorOnShutdownCDP(t *testing.T) {
	c := &cdpConn{
		writeSem: make(chan struct{}, 1),
		pending:  make(map[int64]chan cdpReply),
		closed:   make(chan struct{}),
	}
	c.shutdown(errors.New("stuck write"))
	b := &Browser{ws: c, sessionID: "session-1", targetID: "target-1"}
	err := b.ensurePage(context.Background())
	if err == nil || !isConnectionError(err) {
		t.Fatalf("ensurePage error = %v, want connection error", err)
	}
	if !errors.Is(err, errCDPConnectionClosed) {
		t.Fatalf("ensurePage error = %v, want wrapped CDP connection error", err)
	}
}

func TestServiceEnsureBrowserPageRetriesOnceAfterConnectionError(t *testing.T) {
	_, socket := startFakeCDP(t)
	liveWS := dialTestCDP(t, socket)
	live := &Browser{state: State{Dir: t.TempDir()}, ws: liveWS}
	deadWS := &cdpConn{
		writeSem: make(chan struct{}, 1),
		pending:  make(map[int64]chan cdpReply),
		closed:   make(chan struct{}),
	}
	deadWS.shutdown(errors.New("stuck write"))
	dead := &Browser{state: State{Dir: t.TempDir()}, ws: deadWS, sessionID: "session-1", targetID: "target-1"}

	svc := NewService(State{Dir: t.TempDir()}, nil)
	t.Cleanup(svc.Close)
	calls := 0
	ensure := func(ctx context.Context) (*Browser, error) {
		calls++
		if calls == 1 {
			svc.browser = dead
			return dead, nil
		}
		svc.browser = live
		return live, nil
	}
	b, err := svc.ensureBrowserPageWith(context.Background(), ensure)
	if err != nil {
		t.Fatalf("ensureBrowserPageWith: %v", err)
	}
	if calls != 2 {
		t.Fatalf("ensure calls = %d, want 2 (one retry)", calls)
	}
	if b != live {
		t.Fatalf("returned browser = %p, want retry browser %p", b, live)
	}
}

func TestServiceEnsureBrowserPageGivesUpAfterOneRetry(t *testing.T) {
	deadWS := &cdpConn{
		writeSem: make(chan struct{}, 1),
		pending:  make(map[int64]chan cdpReply),
		closed:   make(chan struct{}),
	}
	deadWS.shutdown(errors.New("stuck write"))
	dead := &Browser{state: State{Dir: t.TempDir()}, ws: deadWS, sessionID: "session-1", targetID: "target-1"}
	svc := NewService(State{Dir: t.TempDir()}, nil)
	calls := 0
	ensure := func(ctx context.Context) (*Browser, error) {
		calls++
		svc.browser = dead
		return dead, nil
	}
	_, err := svc.ensureBrowserPageWith(context.Background(), ensure)
	if err == nil || !isConnectionError(err) {
		t.Fatalf("ensureBrowserPageWith error = %v, want connection error", err)
	}
	if calls != 2 {
		t.Fatalf("ensure calls = %d, want 2 (one retry only)", calls)
	}
	if svc.browser != nil {
		t.Fatal("failed retry should drop the browser")
	}
}
