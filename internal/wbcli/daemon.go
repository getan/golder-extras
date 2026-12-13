package wbcli

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/wbapi"
)

// Daemon owns the session cookie and serves one local socket. The TUI and the
// MCP adapter are clients; neither reads the cookie file itself.
type Daemon struct {
	State    State
	API      *wbapi.Client
	Shutdown func()
}

type feedParams struct {
	Count int   `json:"count,omitempty"`
	MaxID int64 `json:"max_id,omitempty"`
}

type cookieParams struct {
	Cookie string `json:"cookie"`
}

// Run connects and serves until ctx is cancelled or shutdown is requested.
func (d Daemon) Run(ctx context.Context, logf func(string, ...any)) error {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	client := d.API
	if client == nil {
		client = wbapi.New(d.State.Dir)
	}
	// A visitor session is enough for 推荐/热搜; it is not an error.
	if err := client.Load(ctx); err != nil {
		logf("session load: %v", err)
	}
	if a := client.VerifyLogin(ctx); a.LoggedIn {
		client.SetAccount(a)
	} else if len(client.RawCookie()) > 0 {
		// A stored personal session that the site no longer accepts poisons the
		// whole client, feeds included. Start a clean visitor session instead.
		if err := client.ResetVisitor(ctx); err != nil {
			logf("visitor reset: %v", err)
		} else {
			logf("stored session was rejected; reset to a visitor session")
		}
	}
	svc := &Service{client: client}
	logf("serving %s (logged_in=%v)", d.State.Socket, svc.status().LoggedIn)

	var mu sync.Mutex
	return daemon.Serve(ctx, d.State, func(ctx context.Context, req daemon.Request) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		switch req.Method {
		case "status":
			return svc.status(), nil
		case "hot":
			var p feedParams
			if len(req.Params) > 0 {
				if err := json.Unmarshal(req.Params, &p); err != nil {
					return nil, err
				}
			}
			return svc.HotFeed(ctx, p.Count, p.MaxID)
		case "hot_search":
			return svc.HotSearch(ctx)
		case "set_cookie":
			var p cookieParams
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			return svc.SetCookie(ctx, p.Cookie)
		}
		return nil, fmt.Errorf("weibo: unknown method %q", req.Method)
	})
}

// CallOnce dials the daemon, performs one call, and closes.
func CallOnce(ctx context.Context, s State, method string, params, out any) error {
	return daemon.CallOnce(ctx, s, method, params, out)
}

// daemonRunning is daemon.EnsureRunning under a name that says what the
// connect flow wants: a daemon outside Golder's sandbox.
func daemonRunning(ctx context.Context, s State, exe string, extraArgs ...string) (bool, error) {
	return daemon.EnsureRunning(ctx, s, exe, extraArgs...)
}
