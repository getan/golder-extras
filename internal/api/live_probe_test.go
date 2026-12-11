//go:build live

package api

import (
	"testing"
)

// TestLiveProbeLiked is a diagnostic: it compares the playlist shaped like the
// liked list against the authoritative like-id list.
func TestLiveProbeLiked(t *testing.T) {
	c := New(liveStateDir(t))
	if err := c.Load(); err != nil {
		t.Fatalf("load: %v", err)
	}
	acct := c.Account()
	t.Logf("account: loggedIn=%v uid=%d nick=%q err=%q", acct.LoggedIn, acct.UserID, acct.Nickname, acct.Error)
	if !acct.LoggedIn {
		t.Fatal("not logged in")
	}
	if p, tracks, err := c.Playlist(acct.UserID); err == nil {
		t.Logf("playlist(uid): id=%d name=%q trackCount=%d len(tracks)=%d", p.ID, p.Name, p.TrackCount, len(tracks))
		for i, s := range tracks {
			if i >= 5 {
				break
			}
			t.Logf("  playlist[%d] %d %q by %v", i, s.ID, s.Name, s.Artists)
		}
	} else {
		t.Logf("playlist(uid): err=%v", err)
	}
	ids, err := c.likeIDs(acct.UserID)
	if err != nil {
		t.Fatalf("like ids: %v", err)
	}
	t.Logf("like-id list: %d ids", len(ids))
	for i, id := range ids {
		if i >= 5 {
			break
		}
		t.Logf("  likeID[%d] %d", i, id)
	}
	songs, err := c.Songs(ids[:min(10, len(ids))])
	if err != nil {
		t.Fatalf("songs: %v", err)
	}
	for i, s := range songs {
		if i >= 5 {
			break
		}
		t.Logf("  liked[%d] %d %q by %v", i, s.ID, s.Name, s.Artists)
	}
}
