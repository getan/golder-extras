package bcli

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/getan/golder-extras/internal/bapi"
	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/player"
)

// waitForIdentity asks nav up to three times. The third result is false when no
// attempt produced a usable answer, which is different from a definite
// "not signed in": the caller must not record an unknown state as a visitor.
func waitForIdentity(ctx context.Context, c *bapi.Client) (bapi.Account, string, bool) {
	var acct bapi.Account
	var diag string
	known := false
	for i := 0; i < 3; i++ {
		acct, diag, known = c.ReadNav(ctx)
		if acct.LoggedIn || known {
			return acct, diag, known
		}
		select {
		case <-ctx.Done():
			return acct, diag, known
		case <-time.After(time.Second):
		}
	}
	return acct, diag, known
}

// Daemon owns the session and the player, and serves one local socket.
type Daemon struct {
	State    State
	API      *bapi.Client
	Confirm  *Confirmer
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
	// A nav read that fails is not a verdict on the session. Asking once and
	// logging "visitor" on any failure froze a signed-in session into a guest
	// state for the life of the daemon, which is exactly how `up` kept showing
	// a visitor after a successful login.
	// The daemon owns one background mpv (its own gpu window, controlled over
	// IPC), started lazily on the first play: an idle daemon runs no mpv.
	// That is what keeps the launching pane usable while a video plays: Enter
	// on another row just replaces the entry in this player.
	svc := &Service{api: client}
	confirm := d.Confirm
	if confirm == nil {
		confirm = NewConfirmer()
	}
	svc.openPlayer = func() (player.Player, error) {
		p, err := player.NewWith(ctx, filepath.Join(d.State.Dir, "player.sock"), player.Options{
			Video:       true,
			HTTPHeaders: bapi.PlaybackHeaders(),
		})
		if err != nil {
			logf("player: %v", err)
			return nil, err
		}
		logf("player backend: %s", player.Which(p))
		return p, nil
	}
	defer svc.Close()
	if a, diag, known := waitForIdentity(ctx, client); a.LoggedIn {
		client.SetAccount(a)
		logf("session: signed in as %s", a.Name)
	} else if known {
		logf("session: visitor (%s)", diag)
	} else {
		svc.unknown = true
		logf("session: unknown — could not read nav (%s); will retry on demand", diag)
	}

	// No player here: this process is detached and its stdout is a log file,
	// so an mpv child could only lose its frames. The terminal side owns the
	// picture; the daemon owns the session and the URL resolution.
	var mu sync.Mutex
	return daemon.Serve(ctx, d.State, func(ctx context.Context, req daemon.Request) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		// login runs in its own process: it saves the session and exits. This
		// daemon loaded the jar when it started, which is usually before that
		// scan, so without this check every later request would keep answering
		// "visitor" from the stale in-memory jar.
		if reloaded, err := client.ReloadIfChanged(ctx); err != nil {
			logf("session reload: %v", err)
		} else if reloaded {
			if a, diag, known := waitForIdentity(ctx, client); a.LoggedIn {
				client.SetAccount(a)
				svc.unknown = false
				logf("session reloaded: signed in as %s", a.Name)
			} else if known {
				svc.unknown = false
				logf("session reloaded: visitor (%s)", diag)
			} else {
				svc.unknown = true
				logf("session reloaded: identity unknown (%s)", diag)
			}
		}
		switch req.Method {
		case "version":
			return Version, nil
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
		case "recommend":
			var p struct {
				Count int `json:"count"`
				Page  int `json:"page"`
			}
			if len(req.Params) > 0 {
				if err := daemon.DecodeParams(req, &p); err != nil {
					return nil, err
				}
			}
			return svc.api.Recommend(ctx, p.Count, p.Page)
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
				Bvid    string `json:"bvid"`
				Page    string `json:"page,omitempty"`
				Quality int    `json:"quality,omitempty"`
			}
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			res, err := svc.Play(ctx, p.Bvid, p.Page, p.Quality)
			if err != nil {
				logf("play %s: %v", p.Bvid, err)
			} else {
				logf("play %s: %s", p.Bvid, res.Now.Title)
			}
			return res, err
		case "resolve":
			// Read-only: same resolution a play does, but the player is left
			// alone. The MCP info tool uses it to check a bvid first.
			var p struct {
				Bvid    string `json:"bvid"`
				Page    string `json:"page,omitempty"`
				Quality int    `json:"quality,omitempty"`
			}
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			np, stream, err := svc.Resolve(ctx, p.Bvid, p.Page, p.Quality)
			if err != nil {
				return nil, err
			}
			return map[string]any{"now": np, "stream": stream}, nil
		case "pause":
			return svc.Pause(ctx)
		case "resume":
			return svc.Resume(ctx)
		case "stop":
			return svc.StopPlayback(ctx)
		case "seek":
			var p struct {
				Seconds float64 `json:"seconds"`
			}
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			return svc.Seek(ctx, p.Seconds)
		case "volume":
			var p struct {
				Percent int `json:"percent"`
			}
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			return svc.SetVolume(ctx, p.Percent)
		case "set_cookie":
			var p struct {
				Cookie string `json:"cookie"`
			}
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			return svc.SetCookie(ctx, p.Cookie)
		case "confirmations":
			out := confirm.Pending()
			if out == nil {
				out = []Confirmation{}
			}
			return out, nil
		case "confirm":
			var p confirmParams
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			if p.Approve {
				if !confirm.Approve(p.ID) {
					return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ID)
				}
			} else if !confirm.Deny(p.ID) {
				return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ID)
			}
			return map[string]bool{"ok": true}, nil
		case "post":
			var p postParams
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			res, err := postAction(ctx, confirm, svc.Post, p.Text, p.Media, p.ConfirmID)
			if err != nil {
				logf("post: %v", err)
			} else if posted, ok := res.(bapi.DynamicPost); ok {
				logf("post: %s", posted.URL)
			}
			return res, err
		case "shutdown":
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
