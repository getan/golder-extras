package bcli

import (
	"context"
	"testing"

	"github.com/getan/golder-extras/internal/bapi"
	"github.com/getan/golder-extras/internal/player"
)

// fakePlayer records the calls the daemon makes into the background mpv, so
// the service wiring can be checked without launching mpv.
type fakePlayer struct {
	track  player.Track
	state  player.State
	pos    float64
	dur    float64
	vol    int
	calls  []string
	closed bool
}

func (f *fakePlayer) Play(_ context.Context, t player.Track) error {
	f.calls = append(f.calls, "play")
	f.track, f.state = t, player.StatePlaying
	return nil
}
func (f *fakePlayer) Pause(context.Context) error {
	f.calls = append(f.calls, "pause")
	f.state = player.StatePaused
	return nil
}
func (f *fakePlayer) Resume(context.Context) error {
	f.calls = append(f.calls, "resume")
	f.state = player.StatePlaying
	return nil
}
func (f *fakePlayer) Stop(context.Context) error {
	f.calls = append(f.calls, "stop")
	f.state = player.StateStopped
	return nil
}
func (f *fakePlayer) Seek(_ context.Context, seconds float64) error {
	f.calls = append(f.calls, "seek")
	f.pos = seconds
	return nil
}
func (f *fakePlayer) SetVolume(_ context.Context, percent int) error {
	f.calls = append(f.calls, "volume")
	f.vol = percent
	return nil
}
func (f *fakePlayer) Snapshot() (player.Track, player.State, float64, int) {
	return f.track, f.state, f.pos, f.vol
}
func (f *fakePlayer) Caps() player.Caps { return player.Caps{Pause: true, Seek: true} }
func (f *fakePlayer) Close() error {
	f.calls = append(f.calls, "close")
	f.closed = true
	return nil
}
func (f *fakePlayer) Events() <-chan player.Event { return nil }
func (f *fakePlayer) Duration() float64           { return f.dur }

func newTestService(t *testing.T, p player.Player) *Service {
	return &Service{api: bapi.New(t.TempDir()), player: p}
}

// A freshly started daemon must not run mpv: the player is created on first
// use and reused after that.
func TestEnsurePlayerStartsLazily(t *testing.T) {
	fp := &fakePlayer{}
	opened := 0
	svc := &Service{api: bapi.New(t.TempDir()), openPlayer: func() (player.Player, error) {
		opened++
		return fp, nil
	}}
	if svc.player != nil {
		t.Fatal("player must not exist before the first play")
	}
	if _, err := svc.Pause(context.Background()); err == nil {
		t.Fatal("pause without a player must error, not start mpv")
	}
	if opened != 0 {
		t.Fatalf("openPlayer called %d times before any play", opened)
	}
	p, err := svc.ensurePlayer()
	if err != nil || p != fp || opened != 1 {
		t.Fatalf("ensurePlayer: p=%v err=%v opened=%d", p, err, opened)
	}
	if _, err := svc.ensurePlayer(); err != nil || opened != 1 {
		t.Fatalf("second ensurePlayer must reuse the player: opened=%d err=%v", opened, err)
	}
}

// halt must close the player so no mpv process stays in the background, and
// repeating it must be harmless.
func TestStopPlaybackClosesThePlayer(t *testing.T) {
	ctx := context.Background()
	fp := &fakePlayer{state: player.StatePlaying}
	svc := newTestService(t, fp)
	st, err := svc.StopPlayback(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !fp.closed {
		t.Fatal("halt must close the player (otherwise mpv stays in the background)")
	}
	if svc.player != nil {
		t.Fatal("player must be nil after halt")
	}
	if st.Playback != nil {
		t.Fatalf("status must not report playback after halt: %+v", st.Playback)
	}
	if _, err := svc.StopPlayback(ctx); err != nil {
		t.Fatalf("second halt must be harmless: %v", err)
	}
}

// A failed play must leave a message in status; otherwise Enter looks like a
// silent no-op on a machine without mpv.
func TestStatusReportsLastPlayError(t *testing.T) {
	svc := newTestService(t, &fakePlayer{})
	svc.playErr = "start the background player: mpv not found"
	if st := svc.status(); st.PlayerError == "" {
		t.Fatal("status lost the last play error")
	}
}

// status must include the daemon player's live state, position and duration.
func TestStatusIncludesPlayback(t *testing.T) {
	fp := &fakePlayer{state: player.StatePlaying, pos: 61, dur: 240, vol: 80}
	svc := newTestService(t, fp)
	st := svc.status()
	if st.Playback == nil {
		t.Fatal("status has no playback info")
	}
	if st.Playback.State != "playing" || st.Playback.Position != 61 || st.Playback.Duration != 240 {
		t.Fatalf("playback = %+v", st.Playback)
	}
}

// Pause/Resume/Seek/SetVolume must reach the player and be reflected in status.
func TestServiceControlsDelegateToThePlayer(t *testing.T) {
	ctx := context.Background()
	fp := &fakePlayer{state: player.StatePlaying}
	svc := newTestService(t, fp)
	if _, err := svc.Pause(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetVolume(ctx, 45); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Seek(ctx, 90); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	st := svc.status()
	if st.Playback.State != "playing" || st.Playback.Position != 90 || st.Playback.Volume != 45 {
		t.Fatalf("after controls: %+v", st.Playback)
	}
}

// Without a background player the controls fail clearly instead of pretending.
func TestServiceControlsWithoutPlayer(t *testing.T) {
	svc := newTestService(t, nil)
	if _, err := svc.Pause(context.Background()); err == nil {
		t.Fatal("pause without a player must error")
	}
}

// ForegroundRequested selects the old in-terminal path only when asked for.
func TestForegroundRequested(t *testing.T) {
	t.Setenv("GOLDER_BILI_VO", "")
	if ForegroundRequested() {
		t.Fatal("default must be the background window")
	}
	for _, vo := range []string{"tct", "kitty"} {
		t.Setenv("GOLDER_BILI_VO", vo)
		if !ForegroundRequested() {
			t.Fatalf("%s must select foreground playback", vo)
		}
	}
	t.Setenv("GOLDER_BILI_VO", "gpu")
	if ForegroundRequested() {
		t.Fatal("gpu is the background window, not foreground")
	}
}
