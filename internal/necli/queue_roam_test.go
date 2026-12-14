package necli

import (
	"testing"

	"github.com/getan/golder-extras/internal/player"
)

// TestAppendSkipsRepeats: personal FM happily repeats a song across batches.
// Appending it again would make the queue look broken, so duplicates are
// dropped and the caller learns nothing was added.
func TestAppendSkipsRepeats(t *testing.T) {
	q := NewQueue()
	q.Replace([]player.Track{{ID: 1, Name: "a"}, {ID: 2, Name: "b"}})
	added, first := q.Append([]player.Track{{ID: 2, Name: "b"}, {ID: 3, Name: "c"}})
	if added != 1 || first != 2 {
		t.Fatalf("Append = (%d,%d), want (1,2)", added, first)
	}
	if got := len(q.Snapshot()); got != 3 {
		t.Fatalf("queue = %d, want 3", got)
	}
	if added, first := q.Append([]player.Track{{ID: 1, Name: "a"}}); added != 0 || first != -1 {
		t.Fatalf("repeat Append = (%d,%d), want (0,-1)", added, first)
	}
}

// TestSnapshotsDoNotShareBacking: appending must not write into the slice a
// caller already received from Snapshot.
func TestSnapshotsDoNotShareBacking(t *testing.T) {
	q := NewQueue()
	q.Replace([]player.Track{{ID: 1}})
	first := q.Snapshot()
	q.Append([]player.Track{{ID: 2}})
	if len(first) != 1 {
		t.Fatalf("snapshot grew to %d", len(first))
	}
}
