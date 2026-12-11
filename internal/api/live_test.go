//go:build live

// This test talks to the real service, so it is behind a build tag: a default
// `go test ./...` must not depend on the network (CI, a sandbox, an offline
// laptop), while a release check still has a way to prove request signing works
// against the live server.
//
// Run with: go test -tags=live ./internal/api -run TestLiveSearch -v
package api

import (
	"os"
	"testing"
)

func TestLiveSearch(t *testing.T) {
	c := New(t.TempDir())
	songs, err := c.Search("周杰伦", 3)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(songs) == 0 {
		t.Fatal("no results")
	}
	t.Logf("first: %d %q by %v", songs[0].ID, songs[0].Name, songs[0].Artists)
	if songs[0].ID == 0 || songs[0].Name == "" {
		t.Fatalf("parsed song has no identity: %+v", songs[0])
	}
}

// TestLiveSong guards the detail request format: SongDetailService already
// wraps the id list in brackets, so passing "[id]" produced a 400 参数错误.
func TestLiveSong(t *testing.T) {
	c := New(t.TempDir())
	song, err := c.Song(496869422) // 打上花火
	if err != nil {
		t.Fatalf("song detail: %v", err)
	}
	if song.ID != 496869422 || song.Name == "" {
		t.Fatalf("unexpected song: %+v", song)
	}
	t.Logf("song: %d %q by %v", song.ID, song.Name, song.Artists)
}

// liveStateDir is the real state directory when a live login check is wanted.
// It is opt-in because CI has no account; a missing value skips the test.
func liveStateDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("NETEASE_LIVE_STATE")
	if dir == "" {
		t.Skip("set NETEASE_LIVE_STATE to the signed-in state directory")
	}
	return dir
}

func TestLiveLiked(t *testing.T) {
	c := New(liveStateDir(t))
	if err := c.Load(); err != nil {
		t.Fatalf("load cookies: %v", err)
	}
	songs, err := c.LikedSongs(10)
	if err != nil {
		t.Fatalf("liked: %v", err)
	}
	if len(songs) == 0 {
		t.Fatal("no liked songs")
	}
	t.Logf("liked: %d songs, first %d %q by %v", len(songs), songs[0].ID, songs[0].Name, songs[0].Artists)
	all, err := c.LikedSongs(500)
	if err != nil {
		t.Fatalf("liked (full): %v", err)
	}
	t.Logf("liked (full load): %d songs", len(all))
}

func TestLiveRoam(t *testing.T) {
	c := New(liveStateDir(t))
	if err := c.Load(); err != nil {
		t.Fatalf("load cookies: %v", err)
	}
	songs, err := c.Roam(10)
	if err != nil {
		t.Fatalf("roam: %v", err)
	}
	if len(songs) == 0 {
		t.Fatal("no roam songs")
	}
	t.Logf("roam: %d songs, first %d %q by %v", len(songs), songs[0].ID, songs[0].Name, songs[0].Artists)
}

func TestLiveLyrics(t *testing.T) {
	c := New(liveStateDir(t))
	if err := c.Load(); err != nil {
		t.Fatalf("load cookies: %v", err)
	}
	lines, err := c.Lyrics(496869422) // 打上花火
	if err != nil {
		t.Fatalf("lyrics: %v", err)
	}
	if len(lines) == 0 {
		t.Fatal("no lyric lines")
	}
	t.Logf("lyrics: %d lines, first %.2f %q", len(lines), lines[0].Time, lines[0].Text)
}
