package bapi

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestReloadIfChangedPicksUpALaterLogin: `login` is its own process and writes
// cookies.json after the daemon has already started. A daemon that read the jar
// only at startup kept answering "visitor" from the session it loaded before
// the scan; this is the check that fixes that.
func TestReloadIfChangedPicksUpALaterLogin(t *testing.T) {
	dir := t.TempDir()
	c := New(dir)
	ctx := context.Background()

	// No file yet: nothing to reload, and that is not an error.
	if ok, err := c.ReloadIfChanged(ctx); err != nil || ok {
		t.Fatalf("missing file: ok=%v err=%v", ok, err)
	}

	path := filepath.Join(dir, "cookies.json")
	write := func(value string, at time.Time) {
		t.Helper()
		b, err := json.Marshal([]*http.Cookie{{Name: "SESSDATA", Value: value, Path: "/"}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}

	base := time.Now().Add(-time.Hour)
	write("first", base)
	if ok, err := c.ReloadIfChanged(ctx); err != nil || !ok {
		t.Fatalf("first reload: ok=%v err=%v", ok, err)
	}
	if got := c.CookieString(); got != "SESSDATA=first" {
		t.Fatalf("jar = %q, want the first session", got)
	}

	// Same file, same timestamp: no second reload.
	if ok, _ := c.ReloadIfChanged(ctx); ok {
		t.Fatal("an unchanged file must not reload")
	}

	write("second", base.Add(time.Minute))
	if ok, err := c.ReloadIfChanged(ctx); err != nil || !ok {
		t.Fatalf("second reload: ok=%v err=%v", ok, err)
	}
	if got := c.CookieString(); got != "SESSDATA=second" {
		t.Fatalf("jar = %q, want the newer session", got)
	}
}
