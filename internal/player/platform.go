package player

import (
	"context"
	"fmt"
	"os/exec"
	"sync"
	"time"
)

// platformBackend runs the system player as a plain child process. It exists
// because mpv is not installed by default on macOS (or on many Linux images),
// and a music program that refuses to start without it is worse than one that
// plays without pause and seek.
//
// The honest limits are reported through Caps: pause is stop (the position is
// lost), seek does nothing, and there is no end-of-track event — the process
// simply exits, which a watcher turns into StateStopped.
type platformBackend struct {
	*shared

	bin string
	mu  sync.Mutex
	cmd *exec.Cmd
	// track is the URL the current child is playing, so a watcher can tell
	// "this track ended" from "the user replaced it".
	playing Track
	stopped chan struct{}
	// started is the wall clock when the current child began; this backend has
	// no position query, so elapsed time is the honest estimate.
	started time.Time
}

func newPlatform(bin string) *platformBackend {
	return &platformBackend{shared: newShared(), bin: bin}
}

func (p *platformBackend) backendName() string {
	return filepathBase(p.bin)
}

func (p *platformBackend) Caps() Caps { return Caps{Pause: false, Seek: false, Next: true} }

func (p *platformBackend) Play(ctx context.Context, t Track) error {
	if t.URL == "" {
		return fmt.Errorf("track %d has no playable URL", t.ID)
	}
	p.stopChild()
	cmd := exec.Command(p.bin, t.URL)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", p.backendName(), err)
	}
	p.mu.Lock()
	p.cmd, p.playing = cmd, t
	p.stopped = make(chan struct{})
	done := p.stopped
	p.mu.Unlock()

	p.set(t, StatePlaying)
	p.mu.Lock()
	p.started = time.Now()
	p.mu.Unlock()
	// The watcher owns Wait, because only one caller may. It marks the track
	// stopped unless the child was replaced first.
	go func() {
		_ = cmd.Wait()
		close(done)
		p.mu.Lock()
		same := p.cmd == cmd
		p.mu.Unlock()
		if same {
			p.setState(StateStopped)
			// The child exiting is this backend's end-of-track signal.
			p.emit(EventEnded)
		}
	}()
	return nil
}

// Snapshot estimates the position from the start time: afplay exposes no
// position, and reporting 0 forever would make the lyric panel freeze.
func (p *platformBackend) Snapshot() (Track, State, float64, int) {
	t, st, _, vol := p.shared.Snapshot()
	if st != StatePlaying {
		return t, st, 0, vol
	}
	p.mu.Lock()
	started := p.started
	p.mu.Unlock()
	if started.IsZero() {
		return t, st, 0, vol
	}
	return t, st, time.Since(started).Seconds(), vol
}

func (p *platformBackend) Pause(ctx context.Context) error {
	// Stopping is the only lever this backend has; say so instead of lying.
	if err := p.Stop(ctx); err != nil {
		return err
	}
	p.setState(StatePaused)
	return nil
}

func (p *platformBackend) Resume(ctx context.Context) error {
	// Resume restarts the track from the beginning. That is a real limitation,
	// so the error path is not used to hide it — Caps reports Pause=false and
	// the UI says "restart" rather than "resume".
	p.mu.Lock()
	t := p.playing
	p.mu.Unlock()
	if t.URL == "" {
		return errNoTrack
	}
	return p.Play(ctx, t)
}

func (p *platformBackend) Stop(ctx context.Context) error {
	p.stopChild()
	p.setState(StateStopped)
	return nil
}

func (p *platformBackend) stopChild() {
	p.mu.Lock()
	cmd := p.cmd
	p.cmd = nil
	p.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		// Give Wait a bounded chance to reap the child.
		select {
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (p *platformBackend) Seek(ctx context.Context, seconds float64) error {
	return ErrUnsupported("seek")
}

func (p *platformBackend) SetVolume(ctx context.Context, percent int) error {
	return ErrUnsupported("set volume")
}

func (p *platformBackend) Close() error {
	p.stopChild()
	return nil
}
