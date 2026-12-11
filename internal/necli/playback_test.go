package necli

import (
	"testing"

	"github.com/getan/golder-extras/internal/player"
)

func TestRepeatModeCycle(t *testing.T) {
	if RepeatLoop.next() != RepeatOne || RepeatOne.next() != RepeatShuffle || RepeatShuffle.next() != RepeatLoop {
		t.Fatal("repeat modes should cycle loop -> one -> shuffle -> loop")
	}
	if !RepeatLoop.valid() || RepeatMode("bogus").valid() {
		t.Fatal("valid() should accept the three modes and nothing else")
	}
}

func TestQueueWrapNext(t *testing.T) {
	q := NewQueue()
	q.Replace([]player.Track{{ID: 1}, {ID: 2}})
	if got := q.WrapNext(); got == nil || got.ID != 1 {
		t.Fatalf("first WrapNext = %+v", got)
	}
	if got := q.WrapNext(); got == nil || got.ID != 2 {
		t.Fatalf("second WrapNext = %+v", got)
	}
	if got := q.WrapNext(); got == nil || got.ID != 1 {
		t.Fatalf("WrapNext should wrap to the first entry, got %+v", got)
	}
}

func TestQueueShuffleNextSkipsCurrent(t *testing.T) {
	q := NewQueue()
	q.Replace([]player.Track{{ID: 1}, {ID: 2}, {ID: 3}})
	q.Jump(1) // current is 2
	// randFn always picks 1, which is the current index; the helper must
	// advance past it to 2.
	got := q.ShuffleNext(func(n int) int { return 1 })
	if got == nil || got.ID != 3 {
		t.Fatalf("ShuffleNext = %+v, want ID 3", got)
	}
	// A single-entry queue returns the same entry.
	q.Replace([]player.Track{{ID: 9}})
	if got := q.ShuffleNext(func(n int) int { return 0 }); got == nil || got.ID != 9 {
		t.Fatalf("single-entry ShuffleNext = %+v", got)
	}
}

func TestPlayListStart(t *testing.T) {
	tracks := []playListItem{{ID: 11}, {ID: 22}, {ID: 33}}
	if got, err := playListStart(tracks, 1, 33); err != nil || got != 2 {
		t.Fatalf("start_id should win over index: got %d, %v", got, err)
	}
	if _, err := playListStart(tracks, 1, 44); err == nil {
		t.Fatal("an unknown start_id must be an error, not a fallback to another song")
	}
	if got, err := playListStart(tracks, 5, 0); err != nil || got != 0 {
		t.Fatalf("out-of-range index without start_id should clamp: got %d, %v", got, err)
	}
	if _, err := playListStart(nil, 0, 0); err == nil {
		t.Fatal("an empty list must be an error")
	}
}
