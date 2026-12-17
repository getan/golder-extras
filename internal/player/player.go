// Package player plays one NetEase track at a time.
//
// There are two backends, chosen once at startup:
//
//   - mpv, spoken to over its JSON IPC socket. It gives pause, seek, next and
//     end-of-track events, which is everything a real player needs.
//   - the platform player (afplay on macOS). It can only start a file and be
//     killed, so pause is implemented as stop and seek is unsupported.
//
// The interface is the same for both; a caller asks about capabilities rather
// than type-switching. mpv is the preferred backend but the program works
// without it, which matters because it is not installed by default anywhere.
package player

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sync"
)

// State is what the UI shows.
type State string

const (
	StateIdle    State = "idle"
	StatePlaying State = "playing"
	StatePaused  State = "paused"
	StateStopped State = "stopped"
)

// Track is the queue entry a player needs: a URL and a label.
type Track struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Artist string `json:"artist,omitempty"`
	URL    string `json:"url"`
	// Audio is a second stream for sources that deliver video and audio
	// separately (Bilibili DASH). Empty means the URL carries both.
	Audio string `json:"audio,omitempty"`
}

// Options configures how the backend is started. The zero value is the
// audio-only behaviour music callers use.
type Options struct {
	// Video gives the player its own window (mpv gpu output) instead of
	// starting with --no-video. The picture never touches the terminal, so
	// the pane that launched it stays usable while it plays.
	Video bool
	// Title is the window title, when Video is set.
	Title string
	// HTTPHeaders are sent with every network request mpv makes. Bilibili's
	// CDN rejects the default mpv client unless both a browser User-Agent and
	// the site Referer are present.
	HTTPHeaders map[string]string
	// ExtraArgs are appended to the mpv command line.
	ExtraArgs []string
}

// Caps reports what a backend can do, so the UI can disable what it cannot and
// the MCP tools can say "not supported by this backend" instead of pretending.
type Caps struct {
	Pause bool `json:"pause"`
	Seek  bool `json:"seek"`
	Next  bool `json:"next"`
}

// Player is the backend-independent surface.
type Player interface {
	// Play starts a track, replacing whatever was playing.
	Play(ctx context.Context, t Track) error
	Pause(ctx context.Context) error
	Resume(ctx context.Context) error
	Stop(ctx context.Context) error
	Seek(ctx context.Context, seconds float64) error
	SetVolume(ctx context.Context, percent int) error
	// Snapshot reports the current track and state.
	Snapshot() (Track, State, float64, int)
	Caps() Caps
	Close() error
	// Events reports track-ended events. A channel that never yields (or a
	// nil channel) means the backend cannot tell; the caller treats it as
	// "no auto-advance" rather than guessing.
	Events() <-chan Event
}

// Event is one player lifecycle fact the daemon reacts to.
type Event struct {
	Kind  string
	Track Track
}

// EventEnded means the track reached its end on its own (not a stop command).
const EventEnded = "ended"

// New picks a backend. It never fails for "no player": that is a state the
// caller reports, not an error a startup path should crash on.
func New(ctx context.Context, socketHint string) (Player, error) {
	return NewWith(ctx, socketHint, Options{})
}

// NewWith picks a backend with explicit options.
func NewWith(ctx context.Context, socketHint string, opts Options) (Player, error) {
	if path, err := exec.LookPath("mpv"); err == nil {
		p, err := newMPV(ctx, path, socketHint, opts)
		if err == nil {
			return p, nil
		}
		// mpv exists but its IPC did not come up: fall back rather than fail.
	}
	if opts.Video {
		// The platform fallback (afplay) has no picture.
		return nil, fmt.Errorf("video playback needs mpv")
	}
	if path, err := exec.LookPath("afplay"); err == nil {
		return newPlatform(path), nil
	}
	return nil, fmt.Errorf("no audio player found: install mpv (recommended) or use a system with afplay")
}

// shared is the state both backends keep so Snapshot has one implementation.
type shared struct {
	mu     sync.Mutex
	track  Track
	state  State
	volume int
	pos    float64
	dur    float64
	events chan Event
}

func newShared() *shared {
	return &shared{state: StateIdle, volume: 80, events: make(chan Event, 4)}
}

func (s *shared) Events() <-chan Event { return s.events }

func (s *shared) emit(kind string) {
	s.mu.Lock()
	t := s.track
	s.mu.Unlock()
	select {
	case s.events <- Event{Kind: kind, Track: t}:
	default: // a slow consumer must not block the read loop
	}
}

func (s *shared) set(t Track, st State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.track, s.state = t, st
}

func (s *shared) setState(st State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = st
}

func (s *shared) setPosition(sec float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pos = sec
}

func (s *shared) setDuration(sec float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dur = sec
}

// Duration reports the current track's length in seconds, 0 when unknown.
func (s *shared) Duration() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dur
}

// Snapshot satisfies Player for both backends. It is exported because the
// interface method is; embedding shared promotes it to each backend.
func (s *shared) Snapshot() (Track, State, float64, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.track, s.state, s.pos, s.volume
}

// ErrUnsupported is returned by a backend that cannot do an operation. The
// message names the missing capability so the caller can explain it.
func ErrUnsupported(op string) error {
	return fmt.Errorf("%s is not supported by this player backend", op)
}

var errNoTrack = errors.New("no track is loaded")

// Which is a small helper the daemon uses to name the active backend.
func Which(p Player) string {
	switch p.(type) {
	case interface{ backendName() string }:
		return p.(interface{ backendName() string }).backendName()
	default:
		return "unknown"
	}
}
