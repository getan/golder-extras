package xqcli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/xqapi"
)

// Daemon owns the cookie and serves one local socket. The TUI and the MCP
// adapter are clients; neither reads the cookie file directly, so there is one
// place that knows whether a session is usable.
type Daemon struct {
	State    State
	API      *xqapi.Client
	Confirm  *daemon.Confirmer
	Shutdown func()
}

type symbolParams struct {
	Symbol string `json:"symbol"`
}

type symbolsParams struct {
	Symbols []string `json:"symbols"`
}

type klineParams struct {
	Symbol string `json:"symbol"`
	Period string `json:"period,omitempty"`
	Count  int    `json:"count,omitempty"`
}

type searchParams struct {
	Query string `json:"query"`
	Limit int    `json:"limit,omitempty"`
}

type watchParams struct {
	PID int64 `json:"pid,omitempty"`
}

type cubeParams struct {
	Symbol string `json:"symbol"`
}

type timelineParams struct {
	Limit  int   `json:"limit,omitempty"`
	UserID int64 `json:"user_id,omitempty"`
}

type timelinePageParams struct {
	MaxID int64 `json:"max_id,omitempty"`
	Limit int   `json:"limit,omitempty"`
	// Source is one of following/hot/live/news/video/fund/investor/etf.
	// Empty keeps the old behaviour: following when signed in, hot otherwise.
	Source string `json:"source,omitempty"`
}

type hotCubesParams struct {
	Profit string `json:"profit,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

type statusParams struct {
	ID     int64 `json:"id"`
	UserID int64 `json:"user_id"`
}

type cookieParams struct {
	Cookie string `json:"cookie"`
}

type postParams struct {
	Text      string `json:"text"`
	ConfirmID string `json:"confirm_id,omitempty"`
}

type commentParams struct {
	StatusID  int64  `json:"status_id"`
	Text      string `json:"text"`
	ConfirmID string `json:"confirm_id,omitempty"`
}

type likeParams struct {
	StatusID  int64  `json:"status_id"`
	ConfirmID string `json:"confirm_id,omitempty"`
}

type confirmParams struct {
	ID      string `json:"id"`
	Approve bool   `json:"approve"`
}

// Run connects and serves until ctx is cancelled or shutdown is requested.
func (d Daemon) Run(ctx context.Context, logf func(string, ...any)) error {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	client := d.API
	if client == nil {
		client = xqapi.New(d.State.Dir)
	}
	// A missing cookie is not fatal: the anonymous session still serves quotes
	// and F10, and the UI says what is unavailable.
	if err := client.Load(); err != nil {
		logf("cookie load: %v", err)
	}
	client.VerifyLogin(ctx)
	if d.Confirm == nil {
		d.Confirm = daemon.NewConfirmer()
	}
	svc := &Service{client: client, confirm: d.Confirm, state: d.State}
	logf("serving %s (logged_in=%v)", d.State.Socket, svc.status().LoggedIn)

	var mu sync.Mutex
	return daemon.Serve(ctx, d.State, func(ctx context.Context, req daemon.Request) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		return handle(ctx, svc, d, client, req)
	})
}

func handle(ctx context.Context, svc *Service, d Daemon, client *xqapi.Client, req daemon.Request) (any, error) {
	switch req.Method {
	case "status":
		return svc.status(), nil
	case "set_cookie":
		var p cookieParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		ck := xqapi.CookieFromFile([]byte(p.Cookie))
		if !strings.Contains(ck, "xq_a_token=") {
			return nil, fmt.Errorf("cookie must contain xq_a_token=…; copy it from a signed-in browser")
		}
		client.SetCookie(ck)
		if err := saveCookie(d.State, ck); err != nil {
			return nil, err
		}
		client.VerifyLogin(ctx)
		return svc.status(), nil
	case "quote":
		var p symbolParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Quote(ctx, p.Symbol)
	case "quotes":
		var p symbolsParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Quotes(ctx, p.Symbols)
	case "kline":
		var p klineParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Kline(ctx, p.Symbol, p.Period, p.Count)
	case "search":
		var p searchParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Search(ctx, p.Query, p.Limit)
	case "watch_groups":
		return svc.WatchGroups(ctx)
	case "watch_items":
		var p watchParams
		if len(req.Params) > 0 {
			if err := json.Unmarshal(req.Params, &p); err != nil {
				return nil, err
			}
		}
		return svc.WatchItems(ctx, p.PID)
	case "cube":
		var p cubeParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Cube(ctx, p.Symbol)
	case "holdings":
		var p cubeParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Holdings(ctx, p.Symbol)
	case "timeline":
		var p timelineParams
		if len(req.Params) > 0 {
			if err := json.Unmarshal(req.Params, &p); err != nil {
				return nil, err
			}
		}
		if p.UserID > 0 {
			return svc.UserTimeline(ctx, p.UserID, p.Limit)
		}
		return svc.Timeline(ctx, p.Limit)
	case "timeline_page":
		var p timelinePageParams
		if len(req.Params) > 0 {
			if err := json.Unmarshal(req.Params, &p); err != nil {
				return nil, err
			}
		}
		return svc.TimelinePage(ctx, p.Source, p.MaxID, p.Limit)
	case "hot_cubes":
		var p hotCubesParams
		if len(req.Params) > 0 {
			if err := json.Unmarshal(req.Params, &p); err != nil {
				return nil, err
			}
		}
		return svc.HotCubes(ctx, p.Profit, p.Limit)
	case "status_show":
		var p statusParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Status(ctx, p.UserID, p.ID)
	case "post":
		var p postParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Post(ctx, p.Text, p.ConfirmID)
	case "comment":
		var p commentParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Comment(ctx, p.StatusID, p.Text, p.ConfirmID)
	case "like":
		var p likeParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Like(ctx, p.StatusID, p.ConfirmID)
	case "confirmations":
		out := d.Confirm.Pending()
		if out == nil {
			out = []daemon.Confirmation{}
		}
		return out, nil
	case "confirm":
		var p confirmParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		if p.Approve {
			if !d.Confirm.Approve(p.ID) {
				return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ID)
			}
		} else if !d.Confirm.Deny(p.ID) {
			return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ID)
		}
		return map[string]bool{"ok": true}, nil
	case "shutdown":
		if d.Shutdown != nil {
			d.Shutdown()
		}
		return map[string]bool{"ok": true}, nil
	default:
		return nil, fmt.Errorf("unknown method %q", req.Method)
	}
}

// saveCookie writes the session file the daemon and the CLI share.
func saveCookie(s State, cookie string) error {
	b, err := json.Marshal(struct {
		Cookie    string `json:"cookie"`
		UpdatedAt string `json:"updated_at"`
	}{Cookie: cookie, UpdatedAt: time.Now().Format(time.RFC3339)})
	if err != nil {
		return err
	}
	return os.WriteFile(s.Session, b, 0o600)
}

// CallOnce dials the daemon, performs one call, and closes.
func CallOnce(ctx context.Context, s State, method string, params, out any) error {
	return daemon.CallOnce(ctx, s, method, params, out)
}
