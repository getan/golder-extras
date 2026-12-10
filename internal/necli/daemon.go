package necli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/getan/golder-extras/internal/api"
	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/player"
)

// Run connects the API, starts the player, and serves the local socket until
// ctx is cancelled.
//
// The mutex serializes calls: "next" both resolves a URL and starts playback,
// and two of those interleaved would leave the queue and the player disagreeing
// about which track is current.
func (d Daemon) Run(ctx context.Context, logf func(string, ...any)) error {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if err := d.API.Load(); err != nil {
		return err
	}
	p, err := player.New(ctx, "")
	if err != nil {
		return err
	}
	d.Player = p
	defer func() { _ = p.Close() }()
	if d.Queue == nil {
		d.Queue = NewQueue()
	}
	if d.Confirm == nil {
		d.Confirm = NewConfirmer()
	}
	svc := NewService(d.API, d.Player, d.Queue)
	logf("player backend: %s", player.Which(p))

	var mu sync.Mutex
	return daemon.Serve(ctx, d.State, func(ctx context.Context, req daemon.Request) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		return d.handle(ctx, svc, req)
	})
}

func (d Daemon) handle(ctx context.Context, svc *Service, req daemon.Request) (any, error) {
	switch req.Method {
	case "status":
		return svc.Status(ctx)
	case "search":
		var p searchParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Search(p.Query, p.Limit)
	case "playlists":
		var p playlistsParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Playlists(p.UID, p.Limit)
	case "playlist":
		var p playlistParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Playlist(p.ID)
	case "play_song":
		var p idParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.PlaySong(ctx, p.ID)
	case "play_playlist":
		var p idParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.PlayPlaylist(ctx, p.ID)
	case "pause":
		if err := d.Player.Pause(ctx); err != nil {
			return nil, err
		}
		return svc.Status(ctx)
	case "resume":
		if err := d.Player.Resume(ctx); err != nil {
			return nil, err
		}
		return svc.Status(ctx)
	case "stop":
		if err := d.Player.Stop(ctx); err != nil {
			return nil, err
		}
		return svc.Status(ctx)
	case "next":
		return d.step(ctx, svc, +1)
	case "prev":
		return d.step(ctx, svc, -1)
	case "seek":
		var p seekParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		if err := d.Player.Seek(ctx, p.Seconds); err != nil {
			return nil, err
		}
		return svc.Status(ctx)
	case "volume":
		var p volumeParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		if err := d.Player.SetVolume(ctx, p.Percent); err != nil {
			return nil, err
		}
		return svc.Status(ctx)
	case "queue":
		idx, cur := d.Queue.Position()
		return queueResult{Tracks: d.Queue.Snapshot(), Index: idx, Current: cur}, nil
	case "like":
		var p likeParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return d.like(svc, p)
	case "confirmations":
		out := d.Confirm.Pending()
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
			if !d.Confirm.Approve(p.ID) {
				return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ID)
			}
		} else if !d.Confirm.Deny(p.ID) {
			return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ID)
		}
		return map[string]bool{"ok": true}, nil
	default:
		return nil, fmt.Errorf("unknown method %q", req.Method)
	}
}

// step moves the queue one track and starts it.
func (d Daemon) step(ctx context.Context, svc *Service, dir int) (any, error) {
	var t *player.Track
	if dir > 0 {
		t = d.Queue.Next()
	} else {
		t = d.Queue.Prev()
	}
	if t == nil {
		return nil, fmt.Errorf("no %s track in the queue", map[int]string{1: "next", -1: "previous"}[dir])
	}
	// The queued URL may have expired since the playlist was resolved; a
	// failure is answered by resolving that track once, not by giving up.
	if err := d.Player.Play(ctx, *t); err != nil {
		u, rerr := svc.api.SongURL(t.ID, 0)
		if rerr != nil || u.URL == "" {
			return nil, err
		}
		fresh := *t
		fresh.URL = u.URL
		if err := d.Player.Play(ctx, fresh); err != nil {
			return nil, err
		}
	}
	return svc.Status(ctx)
}

// like applies a like after the person approves it in the terminal. A like is
// visible to other people, so it goes through the shared gate rather than
// firing straight from an agent call.
func (d Daemon) like(svc *Service, p likeParams) (any, error) {
	if p.SongID == 0 {
		return nil, fmt.Errorf("song id is required")
	}
	if p.ConfirmID == "" {
		conf, err := d.Confirm.Request("like", p.SongID, fmt.Sprintf("like song %d", p.SongID))
		if err != nil {
			return nil, err
		}
		return conf, nil
	}
	approved, ok := d.Confirm.Consume(p.ConfirmID)
	if !ok {
		return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ConfirmID)
	}
	if approved.Target != p.SongID {
		return nil, fmt.Errorf("confirmation %s was for song %d", p.ConfirmID, approved.Target)
	}
	if err := svc.Like(approved.Target, true); err != nil {
		return nil, err
	}
	return map[string]any{"song_id": approved.Target, "liked": true}, nil
}

// --- parameter and result types (the wire shape) ---

type searchParams struct {
	Query string `json:"query"`
	Limit int    `json:"limit,omitempty"`
}

type playlistsParams struct {
	UID   int64 `json:"uid"`
	Limit int   `json:"limit,omitempty"`
}

type playlistParams struct {
	ID int64 `json:"id"`
}

type idParams struct {
	ID int64 `json:"id"`
}

type seekParams struct {
	Seconds float64 `json:"seconds"`
}

type volumeParams struct {
	Percent int `json:"percent"`
}

type likeParams struct {
	SongID    int64  `json:"song_id"`
	ConfirmID string `json:"confirm_id,omitempty"`
}

type confirmParams struct {
	ID      string `json:"id"`
	Approve bool   `json:"approve"`
}

type queueResult struct {
	Tracks  []player.Track `json:"tracks"`
	Index   int            `json:"index"`
	Current int64          `json:"current"`
}

// CallOnce dials the daemon, performs one call, and closes.
func CallOnce(ctx context.Context, s State, method string, params, out any) error {
	return daemon.CallOnce(ctx, s, method, params, out)
}

// rawParams lets the MCP adapter pass a decoded struct without re-marshaling.
func rawParams(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

var _ = strings.TrimSpace
var _ = api.Account{}
