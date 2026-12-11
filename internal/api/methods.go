package api

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/go-musicfox/netease-music/service"
)

// Search finds songs by keyword. type=1 is songs, which is what a player needs;
// playlists have their own lookup.
func (c *Client) Search(keyword string, limit int) ([]Song, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, fmt.Errorf("search needs a keyword")
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	s := &service.SearchService{S: keyword, Type: "1", Limit: strconv.Itoa(limit)}
	code, body := s.Search()
	var w wireSearch
	if err := check(code, body, "search", &w); err != nil {
		return nil, err
	}
	return songsFrom(w), nil
}

func songsFrom(w wireSearch) []Song {
	out := make([]Song, 0, len(w.Result.Songs))
	for _, s := range w.Result.Songs {
		song := Song{ID: s.ID, Name: s.Name, Album: s.AL.Name,
			Duration: s.DT, PicURL: s.AL.PicURL}
		for _, a := range s.AR {
			song.Artists = append(song.Artists, a.Name)
		}
		out = append(out, song)
	}
	return out
}

// Playlist returns one playlist with its tracks, which is the unit a person
// picks from: "play this list" rather than "play this id".
func (c *Client) Playlist(id int64) (Playlist, []Song, error) {
	if id <= 0 {
		return Playlist{}, nil, fmt.Errorf("playlist id is required")
	}
	s := &service.PlaylistDetailService{Id: strconv.FormatInt(id, 10), S: "0"}
	code, body := s.PlaylistDetail()
	var w wirePlaylistDetail
	if err := check(code, body, "playlist", &w); err != nil {
		return Playlist{}, nil, err
	}
	p := Playlist{ID: w.Playlist.ID, Name: w.Playlist.Name,
		TrackCount: w.Playlist.TrackCount, Creator: w.Playlist.Creator.Nickname,
		PicURL: w.Playlist.CoverImgURL}
	tracks := make([]Song, 0, len(w.Playlist.Tracks))
	for _, t := range w.Playlist.Tracks {
		song := Song{ID: t.ID, Name: t.Name, Album: t.AL.Name,
			Duration: t.DT, PicURL: t.AL.PicURL}
		for _, a := range t.AR {
			song.Artists = append(song.Artists, a.Name)
		}
		tracks = append(tracks, song)
	}
	return p, tracks, nil
}

// UserPlaylists lists one account's playlists. uid is separate from the
// logged-in account on purpose: a person can open someone else's public lists.
func (c *Client) UserPlaylists(uid int64, limit int) ([]Playlist, error) {
	if uid <= 0 {
		return nil, fmt.Errorf("uid is required")
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	s := &service.UserPlaylistService{Uid: strconv.FormatInt(uid, 10),
		Limit: strconv.Itoa(limit), Offset: "0"}
	code, body := s.UserPlaylist()
	var w struct {
		Playlist []struct {
			ID         int64  `json:"id"`
			Name       string `json:"name"`
			TrackCount int    `json:"trackCount"`
			CoverImg   string `json:"coverImgUrl"`
			Creator    struct {
				Nickname string `json:"nickname"`
			} `json:"creator"`
		} `json:"playlist"`
	}
	if err := check(code, body, "playlists", &w); err != nil {
		return nil, err
	}
	out := make([]Playlist, 0, len(w.Playlist))
	for _, p := range w.Playlist {
		out = append(out, Playlist{ID: p.ID, Name: p.Name, TrackCount: p.TrackCount,
			Creator: p.Creator.Nickname, PicURL: p.CoverImg})
	}
	return out, nil
}

// SongURL resolves a playable stream. An empty URL is a normal answer: the
// track may be region-locked, VIP-only, or withdrawn, and that is information
// the caller shows rather than an error it retries.
func (c *Client) SongURL(id int64, bitrate int) (PlayURL, error) {
	if id <= 0 {
		return PlayURL{}, fmt.Errorf("song id is required")
	}
	if bitrate <= 0 {
		bitrate = 320000
	}
	s := &service.SongUrlService{ID: strconv.FormatInt(id, 10), Br: strconv.Itoa(bitrate)}
	code, body := s.SongUrl()
	var w wireSongURL
	if err := check(code, body, "song url", &w); err != nil {
		return PlayURL{}, err
	}
	if len(w.Data) == 0 {
		return PlayURL{}, nil
	}
	d := w.Data[0]
	return PlayURL{URL: d.URL, Bitrate: d.BR, Size: d.Size, Type: d.Type}, nil
}

// Song returns one track's metadata.
func (c *Client) Song(id int64) (Song, error) {
	if id <= 0 {
		return Song{}, fmt.Errorf("song id is required")
	}
	// Ids is a bare comma-separated list. SongDetailService wraps it itself,
	// building ids=[...] and c=[{"id":"..."}]; passing "[496869422]" here
	// produced [[496869422]] and the server answered 400 参数错误.
	s := &service.SongDetailService{Ids: strconv.FormatInt(id, 10)}
	code, body := s.SongDetail()
	var w wireSongDetail
	if err := check(code, body, "song detail", &w); err != nil {
		return Song{}, err
	}
	if len(w.Songs) == 0 {
		return Song{}, fmt.Errorf("song %d not found", id)
	}
	s0 := w.Songs[0]
	song := Song{ID: s0.ID, Name: s0.Name, Album: s0.AL.Name, Duration: s0.DT, PicURL: s0.AL.PicURL}
	for _, a := range s0.AR {
		song.Artists = append(song.Artists, a.Name)
	}
	return song, nil
}

// Account reports the current login by asking the provider who is signed in.
//
// It used to infer the answer from "the cookie jar is non-empty", which is true
// even for an expired or revoked session — the same class of mistake as treating
// a success status code as a failure: a local proxy for a remote fact. The
// account endpoint answers {"account":null,"profile":null} when signed out and
// returns both objects when signed in, so it is the fact itself.
//
// A network failure is reported as "not logged in" with an error attached,
// rather than as a login: guessing "probably fine" would be the same mistake in
// the other direction.
func (c *Client) Account() Account {
	if !c.HasCookies() {
		return Account{}
	}
	svc := &service.UserAccountService{}
	code, body := svc.AccountInfo()
	if code != 200 {
		return Account{LoggedIn: true, Error: fmt.Sprintf("account check returned %v", code)}
	}
	var w struct {
		Account *struct {
			ID int64 `json:"id"`
		} `json:"account"`
		Profile *struct {
			UserID   int64  `json:"userId"`
			Nickname string `json:"nickname"`
		} `json:"profile"`
	}
	if err := json.Unmarshal(body, &w); err != nil {
		return Account{LoggedIn: true, Error: "account check: " + err.Error()}
	}
	if w.Account == nil && w.Profile == nil {
		return Account{}
	}
	out := Account{LoggedIn: true}
	if w.Account != nil {
		out.UserID = w.Account.ID
	}
	if w.Profile != nil {
		if out.UserID == 0 {
			out.UserID = w.Profile.UserID
		}
		out.Nickname = w.Profile.Nickname
	}
	return out
}
