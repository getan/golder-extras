//go:build live

// This test talks to the real service, so it is behind a build tag: a default
// `go test ./...` must not depend on the network (CI, a sandbox, an offline
// laptop), while a release check still has a way to prove request signing works
// against the live server.
//
// Run with: go test -tags=live ./internal/api -run TestLiveSearch -v
package api

import "testing"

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
