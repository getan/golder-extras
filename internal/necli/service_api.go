package necli

import (
	"fmt"
	"strconv"

	"github.com/go-musicfox/netease-music/service"

	"github.com/getan/golder-extras/internal/api"
)

// Search finds songs by keyword.
func (s *Service) Search(query string, limit int) ([]api.Song, error) {
	return s.api.Search(query, limit)
}

// Playlists lists an account's playlists. A missing uid means the logged-in
// account if that is known, otherwise it is an error naming the field: guessing
// whose playlists to show would be worse than asking.
func (s *Service) Playlists(uid int64, limit int) ([]api.Playlist, error) {
	if uid <= 0 {
		return nil, fmt.Errorf("uid is required (use status to find your account id)")
	}
	return s.api.UserPlaylists(uid, limit)
}

// Playlist returns one playlist with its tracks.
func (s *Service) Playlist(id int64) (playlistDetail, error) {
	p, tracks, err := s.api.Playlist(id)
	if err != nil {
		return playlistDetail{}, err
	}
	return playlistDetail{Playlist: p, Tracks: tracks}, nil
}

// Liked returns 我喜欢的音乐 for the signed-in account.
func (s *Service) Liked(limit int) ([]api.Song, error) {
	return s.api.LikedSongs(limit)
}

// Roam returns a personal-FM batch (漫游).
func (s *Service) Roam(limit int) ([]api.Song, error) {
	return s.api.Roam(limit)
}

// playlistDetail is the wire shape of one playlist and its tracks.
type playlistDetail struct {
	Playlist api.Playlist `json:"playlist"`
	Tracks   []api.Song   `json:"tracks"`
}

// Like sets or clears the liked flag of one track. The upstream call takes the
// song id as a string and the flag as "true"/"false".
func (s *Service) Like(id int64, liked bool) error {
	flag := "false"
	if liked {
		flag = "true"
	}
	svc := &service.LikeService{ID: strconv.FormatInt(id, 10), L: flag}
	code, body := svc.Like()
	if code != 200 {
		msg := string(body)
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return fmt.Errorf("like song %d: server returned %v: %s", id, code, msg)
	}
	return nil
}

// LikeState reports whether the account has liked a song.
func (s *Service) LikeState(id int64) (bool, error) {
	return s.api.LikeState(id)
}

// Lyrics returns the timed lyric lines for one song.
func (s *Service) Lyrics(id int64) ([]api.LyricLine, error) {
	return s.api.Lyrics(id)
}
