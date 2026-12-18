package xhscli

import (
	"context"
	"os"
	"testing"
)

// TestXhsBrowserLiveSmoke launches a real headless Chromium-family browser and
// checks the CDP handshake and cookie query. It is opt-in because it starts a
// browser process.
func TestXhsBrowserLiveSmoke(t *testing.T) {
	if os.Getenv("GOLDER_XHS_LIVE") != "1" {
		t.Skip("set GOLDER_XHS_LIVE=1 to launch a real browser")
	}
	dir, err := os.MkdirTemp("", "gxhs-live-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	state, err := OpenState(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewBrowser(context.Background(), state, func(format string, a ...any) {
		t.Logf(format, a...)
	})
	if err != nil {
		t.Fatalf("NewBrowser: %v", err)
	}
	defer b.Close()
	if !b.headless {
		t.Fatal("NewBrowser must launch headless Chrome")
	}
	logged, err := b.LoggedIn(context.Background())
	if err != nil {
		t.Fatalf("LoggedIn: %v", err)
	}
	if logged {
		t.Fatal("a fresh browser profile must not be logged in")
	}
}
