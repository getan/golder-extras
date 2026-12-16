package necli

import (
	"sync"

	"github.com/getan/golder-extras/internal/player"
)

// Queue is the play order. It is the one piece of state a real player needs
// beyond the current track: "next" has nothing to mean without it.
//
// It holds the resolved stream URL for each entry, because resolving a URL is a
// network call and "next" must be instant. The tradeoff is that a URL can
// expire; a failed load is answered by resolving that track again, not by
// keeping stale URLs alive longer.
type Queue struct {
	mu      sync.Mutex
	tracks  []player.Track
	pos     int // index of the current track, -1 when nothing is loaded
	current int64
	// history is the recent playback order, used by the shuffle-mode previous
	// button: random next has no list position to walk back to.
	history []int64
	// endless marks a queue that may be extended from a provider (personal FM).
	// It is a plain bool rather than a callback so the queue stays a data
	// structure and the daemon keeps the network.
	endless bool
}

// NewQueue returns an empty queue.
func NewQueue() *Queue { return &Queue{pos: -1} }

// remember records the entry being left so a shuffle-mode previous button can
// return to it. Callers hold q.mu.
func (q *Queue) remember() {
	if q.pos < 0 || q.pos >= len(q.tracks) {
		return
	}
	id := q.tracks[q.pos].ID
	if n := len(q.history); n > 0 && q.history[n-1] == id {
		return
	}
	q.history = append(q.history, id)
	if len(q.history) > 100 {
		q.history = q.history[len(q.history)-100:]
	}
}

// Replace resets the queue to tracks and puts the cursor before the first.
func (q *Queue) Replace(tracks []player.Track) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.tracks = append([]player.Track(nil), tracks...)
	q.pos = -1
	q.current = 0
	q.history = nil
}

// SetEndless records whether this queue can be extended by its provider.
func (q *Queue) SetEndless(v bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.endless = v
}

// Endless reports whether the provider refills this queue.
func (q *Queue) Endless() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.endless
}

// Append adds tracks after the existing ones and reports how many were added
// and where the first new entry sits. Existing ids are skipped: the personal
// FM endpoint happily repeats a song across batches, and a queue that plays it
// twice looks broken.
func (q *Queue) Append(tracks []player.Track) (added, first int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	seen := make(map[int64]bool, len(q.tracks))
	for _, t := range q.tracks {
		seen[t.ID] = true
	}
	first = len(q.tracks)
	for _, t := range tracks {
		if t.ID == 0 || seen[t.ID] {
			continue
		}
		seen[t.ID] = true
		q.tracks = append(q.tracks, t)
		added++
	}
	if added == 0 {
		first = -1
	}
	return added, first
}

// Len returns the number of entries.
func (q *Queue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.tracks)
}

// SetCurrent records that id is playing without moving the cursor.
func (q *Queue) SetCurrent(id int64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.current = id
}

// Next advances and returns the next track, or nil at the end.
func (q *Queue) Next() *player.Track {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.tracks) == 0 {
		return nil
	}
	if q.pos+1 >= len(q.tracks) {
		return nil
	}
	q.remember()
	q.pos++
	t := q.tracks[q.pos]
	q.current = t.ID
	return &t
}

// Prev steps back and returns the previous track, or the first one when the
// cursor is already at the start (a music app restarts rather than doing
// nothing, which is what a person expects from a back button).
func (q *Queue) Prev() *player.Track {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.tracks) == 0 {
		return nil
	}
	if q.pos > 0 {
		q.pos--
	} else {
		q.pos = 0
	}
	t := q.tracks[q.pos]
	q.current = t.ID
	return &t
}

// PrevPlayed steps back through the recorded playback history. It is the
// shuffle-mode previous button: random next has no list position to walk back
// to. Entries no longer in the queue are skipped.
func (q *Queue) PrevPlayed() *player.Track {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.history) > 0 {
		id := q.history[len(q.history)-1]
		q.history = q.history[:len(q.history)-1]
		for i := range q.tracks {
			if q.tracks[i].ID == id {
				q.pos = i
				q.current = id
				t := q.tracks[i]
				return &t
			}
		}
	}
	return nil
}

// Snapshot returns the queue contents, for the UI and the MCP tool.
func (q *Queue) Snapshot() []player.Track {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]player.Track, len(q.tracks))
	copy(out, q.tracks)
	return out
}

// Position reports where the cursor is and which track is current.
func (q *Queue) Position() (index int, current int64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.pos, q.current
}

// At returns one entry by index, or nil when out of range.
func (q *Queue) At(i int) *player.Track {
	q.mu.Lock()
	defer q.mu.Unlock()
	if i < 0 || i >= len(q.tracks) {
		return nil
	}
	t := q.tracks[i]
	return &t
}

// Jump moves the cursor to i and returns that entry. It is how the UI plays a
// clicked queue row: the queue stays the play order, and the cursor follows the
// person rather than the other way round.
func (q *Queue) Jump(i int) *player.Track {
	q.mu.Lock()
	defer q.mu.Unlock()
	if i < 0 || i >= len(q.tracks) {
		return nil
	}
	if i != q.pos {
		q.remember()
	}
	q.pos = i
	t := q.tracks[i]
	q.current = t.ID
	return &t
}

// WrapNext is Next for list-loop: at the end it returns to the first entry.
func (q *Queue) WrapNext() *player.Track {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.tracks) == 0 {
		return nil
	}
	q.remember()
	q.pos = (q.pos + 1) % len(q.tracks)
	t := q.tracks[q.pos]
	q.current = t.ID
	return &t
}

// Current returns the entry the cursor points at, without moving it.
func (q *Queue) Current() *player.Track {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.pos < 0 || q.pos >= len(q.tracks) {
		return nil
	}
	t := q.tracks[q.pos]
	return &t
}

// AtEnd reports whether the cursor sits on the last entry, which is the moment
// a provider-fed queue may be extended.
func (q *Queue) AtEnd() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.tracks) > 0 && q.pos >= len(q.tracks)-1
}

// ShuffleNext returns a random entry other than the current one when the queue
// holds more than one track. randFn is injectable so the choice is testable.
func (q *Queue) ShuffleNext(randFn func(n int) int) *player.Track {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.tracks) == 0 {
		return nil
	}
	if len(q.tracks) == 1 {
		q.pos = 0
	} else {
		q.remember()
		i := randFn(len(q.tracks) - 1)
		if i >= q.pos {
			i++
		}
		q.pos = i
	}
	t := q.tracks[q.pos]
	q.current = t.ID
	return &t
}
