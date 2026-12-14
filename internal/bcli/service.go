package bcli

import (
	"context"
	"fmt"
	"strings"

	"github.com/getan/golder-extras/internal/bapi"
	"github.com/getan/golder-extras/internal/player"
)

// Service is what the daemon exposes: the API client, the player, and the
// current video. The TUI and MCP adapter are clients of this, not of the API.
type Service struct {
	api    *bapi.Client
	player player.Player

	// now is the resolved item, so pause/resume and the info panel do not
	// re-resolve a stream (which expires and costs a WBI signature).
	now *NowPlaying
}

// NowPlaying is the video currently loaded, with the facts the UI shows.
type NowPlaying struct {
	Bvid     string `json:"bvid"`
	Cid      int64  `json:"cid"`
	Title    string `json:"title"`
	Owner    string `json:"owner,omitempty"`
	Cover    string `json:"cover,omitempty"`
	Quality  int    `json:"quality"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	LoggedIn bool   `json:"logged_in"`
}

// Status is the session + playback view.
type Status struct {
	LoggedIn bool         `json:"logged_in"`
	Visitor  bool         `json:"visitor"`
	Name     string       `json:"name,omitempty"`
	Mid      int64        `json:"mid,omitempty"`
	Backend  string       `json:"backend"`
	Playing  bool         `json:"playing"`
	Paused   bool         `json:"paused"`
	Position float64      `json:"position"`
	Volume   int          `json:"volume"`
	Now      *NowPlaying  `json:"now,omitempty"`
	Account  bapi.Account `json:"account"`
}

// status is local: no network, so a broken connection never reads as signed out.
func (s *Service) status() Status {
	a := s.api.Account()
	st := Status{
		LoggedIn: a.LoggedIn, Visitor: !a.LoggedIn, Name: a.Name, Mid: a.UserID,
		Account: a, Now: s.now,
	}
	if s.player != nil {
		_, stt, pos, vol := s.player.Snapshot()
		st.Backend = player.Which(s.player)
		st.Position, st.Volume = pos, vol
		st.Playing = stt == player.StatePlaying
		st.Paused = stt == player.StatePaused
	}
	return st
}

// Resolve picks the part to play and resolves its DASH pair. It is the one
// network step a play needs; the caller uses it to decide before touching the
// player, so a refusal cannot interrupt what is already playing.
func (s *Service) Resolve(ctx context.Context, bvid, page string) (NowPlaying, bapi.Stream, error) {
	d, err := s.api.View(ctx, bvid)
	if err != nil {
		return NowPlaying{}, bapi.Stream{}, err
	}
	cid := d.Cid
	if page != "" && len(d.Pages) > 0 {
		for _, p := range d.Pages {
			if strings.EqualFold(p.Title, page) || fmt.Sprint(p.Page) == page {
				cid = p.Cid
				break
			}
		}
	}
	stream, err := s.api.PlayURL(ctx, d.ID, cid)
	if err != nil {
		return NowPlaying{}, bapi.Stream{}, err
	}
	np := NowPlaying{
		Bvid: d.ID, Cid: cid, Title: d.Title, Owner: d.Owner, Cover: d.Cover,
		Quality: stream.Quality, Width: stream.Width, Height: stream.Height,
		LoggedIn: s.api.Account().LoggedIn,
	}
	return np, stream, nil
}

// Play resolves and starts a video.
func (s *Service) Play(ctx context.Context, bvid, page string) (Status, error) {
	np, stream, err := s.Resolve(ctx, bvid, page)
	if err != nil {
		return s.status(), err
	}
	if s.player == nil {
		return s.status(), fmt.Errorf("no player: install mpv")
	}
	t := player.Track{ID: 1, Name: np.Title, Artist: np.Owner,
		URL: stream.VideoURL, AudioURL: stream.AudioURL}
	if err := s.player.Play(ctx, t); err != nil {
		return s.status(), err
	}
	s.now = &np
	return s.status(), nil
}

// SetCookie installs a pasted session and verifies it before saving.
func (s *Service) SetCookie(ctx context.Context, raw string) (Status, error) {
	a, err := s.api.LoginFromCookie(ctx, raw)
	if err != nil {
		return s.status(), err
	}
	s.api.SetAccount(a)
	return s.status(), nil
}
