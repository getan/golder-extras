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

// LikedSongs returns the account's "我喜欢的音乐".
//
// It uses the provider's like-id list, not the playlist whose id equals the
// user id: that id is not reserved. On the account this was diagnosed with,
// playlist(uid) was an old 每日歌曲推荐 with 19 tracks, while the like list had
// 426 entries — the wrong list, presented as the right one.
func (c *Client) LikedSongs(limit int) ([]Song, error) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	acct := c.Account()
	if acct.Error != "" {
		return nil, fmt.Errorf("liked songs: %s", acct.Error)
	}
	if !acct.LoggedIn || acct.UserID <= 0 {
		return nil, fmt.Errorf("liked songs: not logged in")
	}
	ids, err := c.likeIDs(acct.UserID)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("liked songs: the account has no liked songs")
	}
	if len(ids) > limit {
		ids = ids[:limit]
	}
	return c.Songs(ids)
}

// likeIDs is the authoritative "我喜欢的音乐" membership: the provider's own
// like-id list. The playlist shaped like it is a derived view that can be
// truncated, so it is not used for the id set.
func (c *Client) likeIDs(uid int64) ([]int64, error) {
	s := &service.LikeListService{UID: strconv.FormatInt(uid, 10)}
	code, body := s.LikeList()
	var w struct {
		IDs  []int64 `json:"ids"`
		Data []int64 `json:"data"`
	}
	if err := check(code, body, "liked list", &w); err != nil {
		return nil, err
	}
	ids := w.IDs
	if len(ids) == 0 {
		ids = w.Data
	}
	return ids, nil
}

// Songs returns metadata for a batch of ids, chunked so one very large liked
// list does not become one oversized request.
func (c *Client) Songs(ids []int64) ([]Song, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	out := make([]Song, 0, len(ids))
	const chunk = 200
	for start := 0; start < len(ids); start += chunk {
		end := start + chunk
		if end > len(ids) {
			end = len(ids)
		}
		parts := make([]string, 0, end-start)
		for _, id := range ids[start:end] {
			if id > 0 {
				parts = append(parts, strconv.FormatInt(id, 10))
			}
		}
		if len(parts) == 0 {
			continue
		}
		s := &service.SongDetailService{Ids: strings.Join(parts, ",")}
		code, body := s.SongDetail()
		var w wireSongDetail
		if err := check(code, body, "song detail", &w); err != nil {
			return nil, err
		}
		for _, s0 := range w.Songs {
			song := Song{ID: s0.ID, Name: s0.Name, Album: s0.AL.Name,
				Duration: s0.DT, PicURL: s0.AL.PicURL}
			for _, a := range s0.AR {
				song.Artists = append(song.Artists, a.Name)
			}
			out = append(out, song)
		}
	}
	return out, nil
}

// Roam returns a batch of personal-FM recommendations: the "漫游" surface.
//
// PersonalFM answers with exactly one song per request (measured: 85ms each),
// so a "batch" means calling it repeatedly until limit songs are collected or
// the provider starts repeating itself. Without this loop 漫游 was a
// one-song list, which is why it looked like it stopped after a few tracks.
//
// The response mixes the newer ar/al/dt field names with the older
// artists/album/duration ones, so both are accepted.
func (c *Client) Roam(limit int) ([]Song, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	out := make([]Song, 0, limit)
	seen := make(map[int64]bool, limit)
	// Bound the loop: a provider that only repeats one song must terminate
	// rather than spin until the limit is reached.
	for calls := 0; len(out) < limit && calls < limit*2+4; calls++ {
		s := &service.PersonalFmService{}
		code, body := s.PersonalFm()
		var w wirePersonalFM
		if err := check(code, body, "roam", &w); err != nil {
			if len(out) > 0 {
				break // a partial batch beats an error once songs are in hand
			}
			return nil, err
		}
		added := 0
		for _, d := range w.Data {
			if d.ID <= 0 || seen[d.ID] {
				continue
			}
			song := Song{ID: d.ID, Name: d.Name, Duration: d.Duration}
			if song.Duration == 0 {
				song.Duration = d.DT
			}
			song.Album = d.Album.Name
			if song.Album == "" {
				song.Album = d.AL.Name
			}
			song.PicURL = d.Album.PicURL
			if song.PicURL == "" {
				song.PicURL = d.AL.PicURL
			}
			for _, a := range d.Artists {
				song.Artists = append(song.Artists, a.Name)
			}
			if len(song.Artists) == 0 {
				for _, a := range d.AR {
					song.Artists = append(song.Artists, a.Name)
				}
			}
			seen[d.ID] = true
			out = append(out, song)
			added++
		}
		if added == 0 {
			break // provider has nothing new; stop instead of asking again
		}
	}
	return out, nil
}

// LikeState reports whether the account has liked this song. A failure is not
// fatal to the UI: the heart simply shows as unknown, and the like action still
// works because the server is the authority on the write.
func (c *Client) LikeState(id int64) (bool, error) {
	if id <= 0 {
		return false, fmt.Errorf("song id is required")
	}
	s := &service.SongLikeCheckService{Ids: "[" + strconv.FormatInt(id, 10) + "]"}
	code, body := s.SongLikeCheck()
	var w struct {
		Data []struct {
			SongID int64 `json:"songId"`
			Liked  bool  `json:"liked"`
		} `json:"data"`
	}
	if err := check(code, body, "like state", &w); err != nil {
		return false, err
	}
	for _, d := range w.Data {
		if d.SongID == id {
			return d.Liked, nil
		}
	}
	return false, nil
}

// Lyrics returns the timed lyric lines for one song. An empty result is a
// normal answer: instrumentals and some catalog entries have no lyrics.
func (c *Client) Lyrics(id int64) ([]LyricLine, error) {
	if id <= 0 {
		return nil, fmt.Errorf("song id is required")
	}
	s := &service.LyricService{ID: strconv.FormatInt(id, 10)}
	code, body := s.Lyric()
	var w struct {
		LRC struct {
			Lyric string `json:"lyric"`
		} `json:"lrc"`
	}
	if err := check(code, body, "lyrics", &w); err != nil {
		return nil, err
	}
	return parseLRC(w.LRC.Lyric), nil
}
