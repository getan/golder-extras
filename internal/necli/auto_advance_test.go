package necli

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/getan/golder-extras/internal/player"
)

// autoAdvancePlayer emits one end-of-track event and records what the daemon
// asks it to play next.
type autoAdvancePlayer struct {
	events chan player.Event
	played chan player.Track
}

func (p *autoAdvancePlayer) Play(_ context.Context, t player.Track) error {
	p.played <- t
	return nil
}
func (p *autoAdvancePlayer) Pause(context.Context) error          { return nil }
func (p *autoAdvancePlayer) Resume(context.Context) error         { return nil }
func (p *autoAdvancePlayer) Stop(context.Context) error           { return nil }
func (p *autoAdvancePlayer) Seek(context.Context, float64) error  { return nil }
func (p *autoAdvancePlayer) SetVolume(context.Context, int) error { return nil }
func (p *autoAdvancePlayer) Snapshot() (player.Track, player.State, float64, int) {
	return player.Track{}, player.StateIdle, 0, 0
}
func (p *autoAdvancePlayer) Caps() player.Caps           { return player.Caps{} }
func (p *autoAdvancePlayer) Close() error                { return nil }
func (p *autoAdvancePlayer) Events() <-chan player.Event { return p.events }

func newAdvanceQueue() *Queue {
	q := NewQueue()
	q.Replace([]player.Track{
		{ID: 1, Name: "one", URL: "https://example.test/1"},
		{ID: 2, Name: "two", URL: "https://example.test/2"},
		{ID: 3, Name: "three", URL: "https://example.test/3"},
	})
	q.Jump(1) // track 2 is current
	return q
}

func playAfterEnded(t *testing.T, mode RepeatMode) player.Track {
	t.Helper()
	q := newAdvanceQueue()
	p := &autoAdvancePlayer{events: make(chan player.Event, 1), played: make(chan player.Track, 1)}
	d := Daemon{Queue: q, Repeat: &repeatState{mode: mode}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	go d.autoAdvance(ctx, nil, p, &mu, func(string, ...any) {})
	p.events <- player.Event{Kind: player.EventEnded}
	select {
	case got := <-p.played:
		return got
	case <-time.After(2 * time.Second):
		t.Fatal("auto-advance did not start a track")
		return player.Track{}
	}
}

func TestAutoAdvanceRepeatOneReplaysCurrent(t *testing.T) {
	if got := playAfterEnded(t, RepeatOne); got.ID != 2 {
		t.Fatalf("RepeatOne played %d, want the current track 2", got.ID)
	}
}

func TestAutoAdvanceLoopMovesToNextEntry(t *testing.T) {
	if got := playAfterEnded(t, RepeatLoop); got.ID != 3 {
		t.Fatalf("RepeatLoop played %d, want the next entry 3", got.ID)
	}
}

func TestAutoAdvanceShuffleMovesElsewhere(t *testing.T) {
	if got := playAfterEnded(t, RepeatShuffle); got.ID == 0 || got.ID == 2 {
		t.Fatalf("RepeatShuffle played %d, want another entry", got.ID)
	}
}
