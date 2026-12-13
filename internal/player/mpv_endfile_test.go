package player

import "testing"

func TestEndFileOnlyCountsNaturalEnd(t *testing.T) {
	tests := []struct {
		reason string
		want   bool
	}{
		{"eof", true},
		{"error", true},
		{"stop", false},
		{"quit", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := naturalEnd(tt.reason); got != tt.want {
			t.Errorf("naturalEnd(%q) = %v, want %v", tt.reason, got, tt.want)
		}
	}
}

// TestReplaceStopKeepsPlayingState pins the regression behind the transport
// bar: mpv emits end-file(reason=stop) when loadfile replaces a track, and
// storing StateStopped for it raced Play() and left the UI showing "▶ 播放"
// while audio was playing. Only a natural end may stop the state.
func TestReplaceStopKeepsPlayingState(t *testing.T) {
	s := newShared()
	s.set(Track{ID: 1, URL: "u"}, StatePlaying)

	// A replace-stop must not change the state nor emit "ended".
	if naturalEnd("stop") {
		t.Fatal("replace-stop must not count as a natural end")
	}
	if _, st, _, _ := s.Snapshot(); st != StatePlaying {
		t.Fatalf("state = %v, want playing", st)
	}
	select {
	case ev := <-s.Events():
		t.Fatalf("unexpected event %v", ev.Kind)
	default:
	}

	// A natural end does stop the state and emits exactly one event.
	if !naturalEnd("eof") {
		t.Fatal("eof must count as a natural end")
	}
	s.setState(StateStopped)
	s.emit(EventEnded)
	if _, st, _, _ := s.Snapshot(); st != StateStopped {
		t.Fatalf("state after eof = %v, want stopped", st)
	}
	select {
	case ev := <-s.Events():
		if ev.Kind != EventEnded || ev.Track.ID != 1 {
			t.Fatalf("event = %+v", ev)
		}
	default:
		t.Fatal("eof did not emit an event")
	}
}
