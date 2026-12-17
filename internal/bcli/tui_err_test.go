package bcli

import (
	"context"
	"errors"
	"testing"
)

// A click-play failure must survive the periodic status poll and stay readable
// for about ten seconds (errorVisibleTicks * 2s) instead of being wiped by the
// next status tick.
func TestPlayErrorSurvivesStatusPoll(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.Update(playFailedMsg{er: errors.New("mpv command: write: broken pipe")})
	if m.err == nil {
		t.Fatal("play failure was not recorded")
	}
	// A successful status poll carries er == nil and must not clear the error.
	m.Update(statusMsg{})
	if m.err == nil {
		t.Fatal("status poll cleared the play error")
	}
	for i := 0; i < errorVisibleTicks-1; i++ {
		m.Update(tickMsg{})
		if m.err == nil {
			t.Fatalf("error cleared after %d ticks, want %d", i+1, errorVisibleTicks)
		}
	}
	m.Update(tickMsg{})
	if m.err != nil {
		t.Fatalf("error still visible after %d ticks: %v", errorVisibleTicks, m.err)
	}
}

// A successful play clears the previous error immediately.
func TestPlayStartedClearsError(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.Update(playFailedMsg{er: errors.New("boom")})
	m.Update(playStartedMsg{res: Resolution{}})
	if m.err != nil {
		t.Fatalf("play start did not clear error: %v", m.err)
	}
}
