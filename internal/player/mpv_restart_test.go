package player

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func waitUntil(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// Closing mpv's window kills the child process and its IPC socket. The backend
// must notice, mark the player stopped, and let the next Play start a fresh
// mpv instead of failing with broken pipe forever.
func TestMPVPlayRestartsAfterProcessExit(t *testing.T) {
	path, err := exec.LookPath("mpv")
	if err != nil {
		t.Skip("mpv not installed")
	}
	ctx := context.Background()
	// Keep the socket path short: macOS rejects Unix socket paths over 104 bytes,
	// and t.TempDir() under the test runner is already close to that limit.
	socket := filepath.Join(os.TempDir(), fmt.Sprintf("gold-mpvtest-%d.sock", os.Getpid()))
	p, err := newMPV(ctx, path, socket,
		Options{ExtraArgs: []string{"--ao=null"}})
	if err != nil {
		t.Fatalf("newMPV: %v", err)
	}
	defer p.Close()

	p.set(Track{ID: 1, URL: "file:///nonexistent-a"}, StatePlaying)
	p.mu.Lock()
	firstCmd := p.cmd
	first := firstCmd.Process.Pid
	p.mu.Unlock()

	// Quit through IPC (what closing the window ends up doing) instead of
	// signalling the child, so this test also runs where signals are restricted.
	_ = p.command(ctx, "quit")
	waitUntil(t, 5*time.Second, "mpv exit to be noticed", func() bool { return !p.alive() })
	if _, st, _, _ := p.Snapshot(); st != StateStopped {
		t.Fatalf("state after exit = %v, want stopped", st)
	}

	// The next Play must restart mpv rather than write to the dead socket.
	if err := p.Play(ctx, Track{ID: 1, URL: "file:///nonexistent-b"}); err != nil {
		t.Fatalf("Play after exit: %v", err)
	}
	p.mu.Lock()
	secondCmd := p.cmd
	second := secondCmd.Process.Pid
	p.mu.Unlock()
	if second == first {
		t.Fatalf("mpv pid did not change after restart: %d", first)
	}

	// Stop on an already-exited player is a no-op, not a broken-pipe error.
	_ = p.command(ctx, "quit")
	waitUntil(t, 5*time.Second, "second mpv exit to be noticed", func() bool { return !p.alive() })
	if err := p.Stop(ctx); err != nil {
		t.Fatalf("Stop after exit: %v", err)
	}
}
