// Package necli owns the NetEase daemon, terminal client and MCP adapter.
package necli

import (
	"context"
	"fmt"
	"sync"

	"github.com/getan/golder-extras/internal/api"
	"github.com/getan/golder-extras/internal/player"
)

// Version is reported by --version and by MCP initialization.
var Version = "0.1.0-dev"

// Daemon owns the one player and the one login on this machine.
type Daemon struct {
	State   State
	API     *api.Client
	Player  player.Player
	Confirm *Confirmer
	Queue   *Queue
	// Repeat is how the queue advances when a track ends on its own. It is
	// loaded from playback.json at startup and changed through the repeat
	// method, so the choice survives restarts.
	Repeat *repeatState
	// Shutdown asks the serving loop to return after the current request.
	// It is how the TUI's quit closes the daemon (and with it mpv) rather
	// than leaving a player process behind a closed window.
	Shutdown func()
}

// Service implements the methods the UI and the MCP adapter call.
type Service struct {
	api    *api.Client
	player player.Player
	queue  *Queue
}

// NewService wires one client instance.
func NewService(a *api.Client, p player.Player, q *Queue) *Service {
	return &Service{api: a, player: p, queue: q}
}

// Status is the daemon's answer to "what is going on".
type Status struct {
	Backend  string       `json:"backend"`
	Caps     player.Caps  `json:"caps"`
	Playing  bool         `json:"playing"`
	Track    player.Track `json:"track"`
	State    player.State `json:"state"`
	Volume   int          `json:"volume"`
	Position float64      `json:"position"`
	Repeat   RepeatMode   `json:"repeat"`
	Queue    int          `json:"queue"`
	Account  api.Account  `json:"account"`
}

// Status reports the player, the queue and the login.
func (s *Service) Status(ctx context.Context) (Status, error) {
	track, st, pos, vol := s.player.Snapshot()
	return Status{
		Backend:  player.Which(s.player),
		Caps:     s.player.Caps(),
		Playing:  st == player.StatePlaying,
		Track:    track,
		State:    st,
		Volume:   vol,
		Position: pos,
		Queue:    s.queue.Len(),
		Account:  s.api.Account(),
	}, nil
}

// playerStatus is the local half of Status. It exists so the UI can poll the
// player without asking the provider who is signed in: that check is a network
// call, and a once-a-second poll must not become one.
type playerStatus struct {
	Backend  string       `json:"backend"`
	Track    player.Track `json:"track"`
	State    player.State `json:"state"`
	Volume   int          `json:"volume"`
	Position float64      `json:"position"`
	Repeat   RepeatMode   `json:"repeat"`
	Queue    int          `json:"queue"`
}

// repeatParams sets the mode; an empty Mode asks for the current one.
type repeatParams struct {
	Mode string `json:"mode,omitempty"`
}

// repeatState is shared rather than copied with the Daemon value: handle and
// autoAdvance must see the same mode, and a value field would leave the
// goroutine on the startup setting until the next restart.
type repeatState struct {
	mu   sync.RWMutex
	mode RepeatMode
}

func (r *repeatState) get() RepeatMode {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.mode
}

func (r *repeatState) set(m RepeatMode) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.mode = m
}

// PlayerStatus is the local answer the TUI polls: no provider call, no login
// check, just what the daemon already knows.
func (s *Service) PlayerStatus() playerStatus {
	track, st, pos, vol := s.player.Snapshot()
	return playerStatus{
		Backend:  player.Which(s.player),
		Track:    track,
		State:    st,
		Volume:   vol,
		Position: pos,
		Queue:    s.queue.Len(),
	}
}

// playOutcome is the honest result of a play request: either a track started or
// a reason it did not, with the id so a caller can report the right one.
type playOutcome struct {
	TrackID int64  `json:"track_id"`
	Playing bool   `json:"playing"`
	Reason  string `json:"reason,omitempty"`
}

// Play resolves a stream and starts it. A track with no stream is a normal
// outcome (region, VIP, withdrawn), not an error to retry.
func (s *Service) play(ctx context.Context, id int64) (playOutcome, error) {
	song, err := s.api.Song(id)
	if err != nil {
		return playOutcome{}, err
	}
	u, err := s.api.SongURL(id, 0)
	if err != nil {
		return playOutcome{}, err
	}
	if u.URL == "" {
		return playOutcome{TrackID: id, Reason: "no playable stream for this track (region, VIP, or withdrawn)"}, nil
	}
	t := player.Track{ID: song.ID, Name: song.Name,
		Artist: joinArtists(song.Artists), URL: u.URL}
	if err := s.player.Play(ctx, t); err != nil {
		return playOutcome{}, err
	}
	s.queue.SetCurrent(id)
	return playOutcome{TrackID: id, Playing: true}, nil
}

// PlaySong plays one track by id.
func (s *Service) PlaySong(ctx context.Context, id int64) (playOutcome, error) {
	if id <= 0 {
		return playOutcome{}, fmt.Errorf("song id is required")
	}
	return s.play(ctx, id)
}

// PlayPlaylist replaces the queue with a playlist and starts its first track.
func (s *Service) PlayPlaylist(ctx context.Context, id int64) (playOutcome, error) {
	if id <= 0 {
		return playOutcome{}, fmt.Errorf("playlist id is required")
	}
	_, tracks, err := s.api.Playlist(id)
	if err != nil {
		return playOutcome{}, err
	}
	if len(tracks) == 0 {
		return playOutcome{}, fmt.Errorf("playlist %d has no tracks", id)
	}
	songs := make([]player.Track, 0, len(tracks))
	for _, t := range tracks {
		u, err := s.api.SongURL(t.ID, 0)
		if err != nil || u.URL == "" {
			continue // a playlist usually has a few unplayable entries
		}
		songs = append(songs, player.Track{ID: t.ID, Name: t.Name,
			Artist: joinArtists(t.Artists), URL: u.URL})
	}
	if len(songs) == 0 {
		return playOutcome{}, fmt.Errorf("playlist %d has no playable tracks", id)
	}
	s.queue.Replace(songs)
	first := s.queue.Next()
	if first == nil {
		return playOutcome{}, fmt.Errorf("queue is empty")
	}
	if err := s.player.Play(ctx, *first); err != nil {
		return playOutcome{}, err
	}
	return playOutcome{TrackID: first.ID, Playing: true}, nil
}

func joinArtists(names []string) string {
	out := ""
	for i, n := range names {
		if i > 0 {
			out += " / "
		}
		out += n
	}
	return out
}
