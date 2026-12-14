package bcli

import (
	"context"
	"fmt"
	"strings"

	"github.com/getan/golder-extras/internal/bapi"
)

// Service is what the daemon exposes: the API client and the last resolution.
//
// It deliberately owns no player. The daemon is started detached (Setsid) and
// its stdout is a log file, so an mpv child of the daemon can never paint the
// picture into a terminal — its tct frames land in the log and are lost. The
// process that owns the terminal (the TUI or the CLI) runs mpv itself; the
// daemon only resolves signed URLs, which is the part that needs the session.
type Service struct {
	api *bapi.Client

	// now is the last resolved item, so the info panel can describe it without
	// a second resolution (which expires and costs a WBI signature).
	now *NowPlaying
	// unknown is set when the identity could not be read; status then says so
	// instead of claiming the visitor state.
	unknown bool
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

// Resolution is what a play hands back to the terminal side: the metadata and
// the two signed URLs. The daemon resolves; the caller paints.
type Resolution struct {
	Now    NowPlaying  `json:"now"`
	Stream bapi.Stream `json:"stream"`
}

// Status is the session + playback view.
type Status struct {
	LoggedIn bool `json:"logged_in"`
	Visitor  bool `json:"visitor"`
	// Unknown means nav could not be read, so the session is neither confirmed
	// signed in nor confirmed a visitor. Reporting it as a visitor hid real
	// failures behind a normal-looking state.
	Unknown bool         `json:"unknown,omitempty"`
	Name    string       `json:"name,omitempty"`
	Mid     int64        `json:"mid,omitempty"`
	Volume  int          `json:"volume"`
	Now     *NowPlaying  `json:"now,omitempty"`
	Account bapi.Account `json:"account"`
}

// status is local: no network, so a broken connection never reads as signed out.
func (s *Service) status() Status {
	a := s.api.Account()
	return Status{
		LoggedIn: a.LoggedIn, Visitor: !a.LoggedIn, Name: a.Name, Mid: a.UserID,
		Unknown: s.unknown && !a.LoggedIn, Account: a, Now: s.now,
	}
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

// Play is the daemon-side "play" call. It can only remember what was asked
// for; the picture is started by the terminal side, which is why this returns
// the resolved stream along with the status.
func (s *Service) Play(ctx context.Context, bvid, page string) (Resolution, error) {
	np, stream, err := s.Resolve(ctx, bvid, page)
	if err != nil {
		return Resolution{}, err
	}
	s.now = &np
	return Resolution{Now: np, Stream: stream}, nil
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
