package bcli

import (
	"context"
	"fmt"
	"strings"

	"github.com/getan/golder-extras/internal/bapi"
	"github.com/getan/golder-extras/internal/player"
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
	// player is the daemon-owned mpv (video window via IPC). It starts lazily
	// on the first play so an idle daemon runs no mpv process at all, and it
	// is closed again on halt.
	player player.Player
	// openPlayer builds the background player on first use.
	openPlayer func() (player.Player, error)
	// playErr is the last play failure, so status (and doctor) can report why
	// nothing appeared instead of leaving the user with a silent no-op.
	playErr string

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

// ParseQuality maps a user-facing quality name to the Bilibili qn code.
// Empty means "use the session default" and returns 0.
func ParseQuality(raw string) (int, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return 0, nil
	case "360p":
		return bapi.QN360P, nil
	case "480p":
		return bapi.QN480P, nil
	case "720p":
		return bapi.QN720P, nil
	case "1080p":
		return bapi.QN1080P, nil
	default:
		return 0, fmt.Errorf("unknown quality %q (use 360p, 480p, 720p, or 1080p)", raw)
	}
}

// Status is the session + playback view.
type Status struct {
	LoggedIn bool `json:"logged_in"`
	Visitor  bool `json:"visitor"`
	// Unknown means nav could not be read, so the session is neither confirmed
	// signed in nor confirmed a visitor. Reporting it as a visitor hid real
	// failures behind a normal-looking state.
	Unknown bool        `json:"unknown,omitempty"`
	Name    string      `json:"name,omitempty"`
	Mid     int64       `json:"mid,omitempty"`
	Volume  int         `json:"volume"`
	Now     *NowPlaying `json:"now,omitempty"`
	// Playback is the daemon-owned player's live state, when it has a track.
	Playback *PlaybackInfo `json:"playback,omitempty"`
	// PlayerError is the last play failure, if the latest attempt failed.
	PlayerError string       `json:"player_error,omitempty"`
	Account     bapi.Account `json:"account"`
}

// PlaybackInfo is what the background player is doing right now.
type PlaybackInfo struct {
	State    string  `json:"state"`
	Position float64 `json:"position"`
	Duration float64 `json:"duration,omitempty"`
	Volume   int     `json:"volume"`
}

// status is local: no network, so a broken connection never reads as signed out.
func (s *Service) status() Status {
	a := s.api.Account()
	st := Status{
		LoggedIn: a.LoggedIn, Visitor: !a.LoggedIn, Name: a.Name, Mid: a.UserID,
		Unknown: s.unknown && !a.LoggedIn, Account: a, Now: s.now,
		PlayerError: s.playErr,
	}
	if s.player != nil {
		_, state, pos, vol := s.player.Snapshot()
		pb := &PlaybackInfo{State: string(state), Position: pos, Volume: vol}
		if d, ok := s.player.(interface{ Duration() float64 }); ok {
			pb.Duration = d.Duration()
		}
		st.Playback = pb
	}
	return st
}

// Resolve picks the part to play and resolves its DASH pair. It is the one
// network step a play needs; the caller uses it to decide before touching the
// player, so a refusal cannot interrupt what is already playing.
func (s *Service) Resolve(ctx context.Context, bvid, page string, quality int) (NowPlaying, bapi.Stream, error) {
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
	qn := quality
	if qn <= 0 {
		qn = s.api.PreferredQN()
	}
	stream, err := s.api.PlayURLAt(ctx, d.ID, cid, qn)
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

// Play resolves the bvid and starts it in the daemon-owned player (its own
// gpu window). The terminal keeps running: Enter on another row simply calls
// Play again and replaces the playing entry.
func (s *Service) Play(ctx context.Context, bvid, page string, quality int) (Resolution, error) {
	np, stream, err := s.Resolve(ctx, bvid, page, quality)
	if err != nil {
		s.playErr = err.Error()
		return Resolution{}, err
	}
	p, err := s.ensurePlayer()
	if err != nil {
		s.playErr = err.Error()
		return Resolution{}, err
	}
	t := player.Track{Name: np.Title, URL: stream.VideoURL, Audio: stream.AudioURL}
	if err := p.Play(ctx, t); err != nil {
		s.playErr = err.Error()
		return Resolution{}, err
	}
	s.now = &np
	s.playErr = ""
	return Resolution{Now: np, Stream: stream}, nil
}

// ensurePlayer starts the background player on first use. An idle daemon (and
// one that has halted playback) therefore has no mpv process running.
func (s *Service) ensurePlayer() (player.Player, error) {
	if s.player != nil {
		return s.player, nil
	}
	if s.openPlayer == nil {
		return nil, fmt.Errorf("background playback needs mpv (install it, or set GOLDER_BILI_VO=tct|kitty to watch in the terminal)")
	}
	p, err := s.openPlayer()
	if err != nil {
		return nil, fmt.Errorf("start the background player: %w", err)
	}
	s.player = p
	return p, nil
}

// Pause pauses background playback.
func (s *Service) Pause(ctx context.Context) (Status, error) {
	if s.player == nil {
		return s.status(), fmt.Errorf("no background player")
	}
	return s.status(), s.player.Pause(ctx)
}

// Resume resumes background playback.
func (s *Service) Resume(ctx context.Context) (Status, error) {
	if s.player == nil {
		return s.status(), fmt.Errorf("no background player")
	}
	return s.status(), s.player.Resume(ctx)
}

// StopPlayback stops background playback and closes the player, so no mpv
// process is left running. The daemon stays up; the next Play starts a fresh
// player. It is idempotent.
func (s *Service) StopPlayback(ctx context.Context) (Status, error) {
	if s.player == nil {
		return s.status(), nil
	}
	stopErr := s.player.Stop(ctx)
	closeErr := s.player.Close()
	s.player = nil
	if stopErr != nil {
		return s.status(), stopErr
	}
	return s.status(), closeErr
}

// Close stops the background player and waits for its mpv to exit; called
// when the daemon itself shuts down.
func (s *Service) Close() error {
	if s.player == nil {
		return nil
	}
	err := s.player.Close()
	s.player = nil
	return err
}

// Seek moves the background player to an absolute position in seconds.
func (s *Service) Seek(ctx context.Context, seconds float64) (Status, error) {
	if s.player == nil {
		return s.status(), fmt.Errorf("no background player")
	}
	return s.status(), s.player.Seek(ctx, seconds)
}

// SetVolume sets the background player's volume in percent.
func (s *Service) SetVolume(ctx context.Context, percent int) (Status, error) {
	if s.player == nil {
		return s.status(), fmt.Errorf("no background player")
	}
	return s.status(), s.player.SetVolume(ctx, percent)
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
