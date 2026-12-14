package bcli

import (
	"context"
	"fmt"
	"sync"

	"github.com/getan/golder-extras/internal/bapi"
	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/player"
)

// Daemon owns the session and the player, and serves one local socket.
type Daemon struct {
	State    State
	API      *bapi.Client
	Shutdown func()
}

// Run connects and serves until ctx is cancelled or shutdown is requested.
func (d Daemon) Run(ctx context.Context, logf func(string, ...any)) error {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	client := d.API
	if client == nil {
		client = bapi.New(d.State.Dir)
	}
	// A visitor session reads 热门/搜索 and plays 480P; that is the normal case.
	if err := client.Load(ctx); err != nil {
		logf("session load: %v", err)
	}
	if a := client.VerifyLogin(ctx); a.LoggedIn {
		client.SetAccount(a)
		logf("session: signed in as %s", a.Name)
	} else {
		logf("session: visitor (480P; log in for higher quality)")
	}
	p, err := player.NewWithVideo(ctx, "", true)
	if err != nil {
		logf("player: %v", err)
	}
	svc := &Service{api: client, player: p}
	if p != nil {
		defer func() { _ = p.Close() }()
	}

	var mu sync.Mutex
	return daemon.Serve(ctx, d.State, func(ctx context.Context, req daemon.Request) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		switch req.Method {
		case "status":
			return svc.status(), nil
		case "popular":
			var p struct {
				Count int `json:"count"`
			}
			if len(req.Params) > 0 {
				if err := daemon.DecodeParams(req, &p); err != nil {
					return nil, err
				}
			}
			return svc.api.Popular(ctx, p.Count)
		case "search":
			var p struct {
				Query string `json:"query"`
				Count int    `json:"count"`
			}
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			return svc.api.Search(ctx, p.Query, p.Count)
		case "play":
			var p struct {
				Bvid string `json:"bvid"`
				Page string `json:"page,omitempty"`
			}
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			return svc.Play(ctx, p.Bvid, p.Page)
		case "resolve":
			// Read-only: same resolution a play does, but the player is left
			// alone. The MCP info tool uses it to check a bvid first.
			var p struct {
				Bvid string `json:"bvid"`
				Page string `json:"page,omitempty"`
			}
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			np, stream, err := svc.Resolve(ctx, p.Bvid, p.Page)
			if err != nil {
				return nil, err
			}
			return map[string]any{"now": np, "stream": stream}, nil
		case "pause":
			if svc.player == nil {
				return nil, fmt.Errorf("no player")
			}
			if err := svc.player.Pause(ctx); err != nil {
				return nil, err
			}
			return svc.status(), nil
		case "resume":
			if svc.player == nil {
				return nil, fmt.Errorf("no player")
			}
			if err := svc.player.Resume(ctx); err != nil {
				return nil, err
			}
			return svc.status(), nil
		case "stop":
			if svc.player == nil {
				return nil, fmt.Errorf("no player")
			}
			if err := svc.player.Stop(ctx); err != nil {
				return nil, err
			}
			return svc.status(), nil
		case "seek":
			var p struct {
				Seconds float64 `json:"seconds"`
			}
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			if svc.player == nil {
				return nil, fmt.Errorf("no player")
			}
			if err := svc.player.Seek(ctx, p.Seconds); err != nil {
				return nil, err
			}
			return svc.status(), nil
		case "volume":
			var p struct {
				Percent int `json:"percent"`
			}
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			if svc.player == nil {
				return nil, fmt.Errorf("no player")
			}
			if err := svc.player.SetVolume(ctx, p.Percent); err != nil {
				return nil, err
			}
			return svc.status(), nil
		case "set_cookie":
			var p struct {
				Cookie string `json:"cookie"`
			}
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			return svc.SetCookie(ctx, p.Cookie)
		case "shutdown":
			if svc.player != nil {
				_ = svc.player.Stop(ctx)
			}
			if d.Shutdown != nil {
				d.Shutdown()
			}
			return map[string]bool{"ok": true}, nil
		}
		return nil, fmt.Errorf("bilibili: unknown method %q", req.Method)
	})
}

// CallOnce dials the daemon, performs one call, and closes.
func CallOnce(ctx context.Context, s State, method string, params, out any) error {
	return daemon.CallOnce(ctx, s, method, params, out)
}
