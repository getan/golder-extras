package xcli

import (
	"context"
	"fmt"
	"sync"

	"github.com/getan/golder-extras/internal/daemon"
)

// Daemon owns the service and serves one authenticated Unix socket.
type Daemon struct {
	State    State
	Shutdown func()
}

// Run connects and serves until ctx is cancelled or shutdown is requested.
func (d Daemon) Run(ctx context.Context, logf func(string, ...any)) error {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	svc := NewService(d.State, logf)
	defer svc.Close()

	var mu sync.Mutex
	return daemon.Serve(ctx, d.State, func(ctx context.Context, req daemon.Request) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		switch req.Method {
		case "version":
			return Version, nil
		case "status":
			return svc.Status(ctx), nil
		case "login":
			return svc.Login(ctx)
		case "home":
			var p struct {
				Limit int    `json:"limit"`
				Tab   string `json:"tab,omitempty"`
			}
			if len(req.Params) > 0 {
				if err := daemon.DecodeParams(req, &p); err != nil {
					return nil, err
				}
			}
			if p.Tab != "" && p.Tab != "for-you" {
				return nil, fmt.Errorf("unsupported timeline tab %q (only \"for-you\")", p.Tab)
			}
			res, err := svc.Home(ctx, p.Limit)
			if err != nil {
				logf("home: %v", err)
			} else {
				logf("home: %d posts", len(res.Posts))
			}
			return res, err
		case "open":
			var p struct {
				URL string `json:"url"`
			}
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			if p.URL == "" {
				return nil, fmt.Errorf("url is required")
			}
			return svc.Open(ctx, p.URL)
		case "shutdown":
			if d.Shutdown != nil {
				d.Shutdown()
			}
			return map[string]bool{"ok": true}, nil
		}
		return nil, fmt.Errorf("x: unknown method %q", req.Method)
	})
}

// CallOnce dials the daemon, performs one call, and closes.
func CallOnce(ctx context.Context, s State, method string, params, out any) error {
	return daemon.CallOnce(ctx, s, method, params, out)
}
