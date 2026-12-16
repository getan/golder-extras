package necli

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"

	"github.com/getan/golder-extras/internal/api"
	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/player"
)

// Run connects the API, starts the player, and serves the local socket until
// ctx is cancelled.
//
// The mutex serializes calls: "next" both resolves a URL and starts playback,
// and two of those interleaved would leave the queue and the player disagreeing
// about which track is current.
func (d Daemon) Run(ctx context.Context, logf func(string, ...any)) error {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if err := d.API.Load(); err != nil {
		return err
	}
	p, err := player.New(ctx, "")
	if err != nil {
		return err
	}
	d.Player = p
	defer func() { _ = p.Close() }()
	if d.Queue == nil {
		d.Queue = NewQueue()
	}
	if d.Confirm == nil {
		d.Confirm = NewConfirmer()
	}
	if d.Repeat == nil {
		d.Repeat = &repeatState{mode: loadRepeat(d.State.Dir)}
	}
	svc := NewService(d.API, d.Player, d.Queue)
	logf("player backend: %s", player.Which(p))

	var mu sync.Mutex
	go d.autoAdvance(ctx, svc, p, &mu, logf)
	return daemon.Serve(ctx, d.State, func(ctx context.Context, req daemon.Request) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		return d.handle(ctx, svc, req)
	})
}

func (d Daemon) handle(ctx context.Context, svc *Service, req daemon.Request) (any, error) {
	switch req.Method {
	case "status":
		st, err := svc.Status(ctx)
		st.Repeat = d.Repeat.get()
		return st, err
	case "player_status":
		// Local only: the TUI polls this once a second, and Status would ask
		// the provider who is signed in on every poll.
		ps := svc.PlayerStatus()
		ps.Repeat = d.Repeat.get()
		return ps, nil
	case "repeat":
		var p repeatParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		if p.Mode != "" {
			m := RepeatMode(p.Mode)
			if !m.valid() {
				return nil, fmt.Errorf("unknown repeat mode %q", p.Mode)
			}
			d.Repeat.set(m)
			if err := saveRepeat(d.State.Dir, m); err != nil {
				return nil, err
			}
		}
		return map[string]string{"mode": string(d.Repeat.get())}, nil
	case "search":
		var p searchParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Search(p.Query, p.Limit)
	case "liked":
		var p searchParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Liked(p.Limit)
	case "roam":
		var p searchParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Roam(p.Limit)
	case "roam_reroll":
		// 换一批: the person asked for a different batch, not more of this
		// one. Fetch a fresh batch and restart the endless queue from it, so
		// the list on screen and the music being played agree.
		return d.roamReroll(ctx, svc)
	case "playlists":
		var p playlistsParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Playlists(p.UID, p.Limit)
	case "playlist":
		var p playlistParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Playlist(p.ID)
	case "play_song":
		var p idParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.PlaySong(ctx, p.ID)
	case "play_list":
		var p playListParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return d.playList(ctx, svc, p)
	case "play_queue":
		var p idParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return d.playQueueEntry(ctx, svc, p.ID)
	case "play_playlist":
		var p idParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.PlayPlaylist(ctx, p.ID)
	case "pause":
		if err := d.Player.Pause(ctx); err != nil {
			return nil, err
		}
		return svc.Status(ctx)
	case "resume":
		if err := d.Player.Resume(ctx); err != nil {
			return nil, err
		}
		return svc.Status(ctx)
	case "stop":
		if err := d.Player.Stop(ctx); err != nil {
			return nil, err
		}
		return svc.Status(ctx)
	case "shutdown":
		if err := d.Player.Stop(ctx); err != nil {
			return nil, err
		}
		if d.Shutdown != nil {
			d.Shutdown()
		}
		return map[string]bool{"ok": true}, nil
	case "next":
		return d.step(ctx, svc, +1)
	case "prev":
		return d.step(ctx, svc, -1)
	case "seek":
		var p seekParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		if err := d.Player.Seek(ctx, p.Seconds); err != nil {
			return nil, err
		}
		return svc.Status(ctx)
	case "volume":
		var p volumeParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		if err := d.Player.SetVolume(ctx, p.Percent); err != nil {
			return nil, err
		}
		return svc.Status(ctx)
	case "queue":
		idx, cur := d.Queue.Position()
		return queueResult{Tracks: d.Queue.Snapshot(), Index: idx, Current: cur}, nil
	case "like":
		var p likeParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return d.like(svc, p)
	case "like_current":
		// The TUI asks for "like what is playing" without knowing the id; the
		// daemon knows it, and the same confirmation gate still applies.
		var p likeParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		track, _, _, _ := d.Player.Snapshot()
		if track.ID == 0 {
			return nil, fmt.Errorf("nothing is playing")
		}
		p.SongID = track.ID
		return d.like(svc, p)
	case "like_state":
		var p idParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		liked, err := svc.LikeState(p.ID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"song_id": p.ID, "liked": liked}, nil
	case "lyrics":
		var p idParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		return svc.Lyrics(p.ID)
	case "confirmations":
		out := d.Confirm.Pending()
		if out == nil {
			out = []Confirmation{}
		}
		return out, nil
	case "confirm":
		var p confirmParams
		if err := daemon.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		if p.Approve {
			if !d.Confirm.Approve(p.ID) {
				return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ID)
			}
		} else if !d.Confirm.Deny(p.ID) {
			return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ID)
		}
		return map[string]bool{"ok": true}, nil
	default:
		return nil, fmt.Errorf("unknown method %q", req.Method)
	}
}

// autoAdvance starts the next track when the player says one ended on its own.
// It runs outside the request mutex so a long network resolve cannot block
// status polls; it takes the mutex only when it starts playback.
func (d Daemon) autoAdvance(ctx context.Context, svc *Service, p player.Player, mu *sync.Mutex, logf func(string, ...any)) {
	events := p.Events()
	if events == nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			if ev.Kind != player.EventEnded {
				continue
			}
			mu.Lock()
			mode := d.Repeat.get()
			// Personal FM answers with only a handful of songs per call. When a
			// provider-fed queue reaches its end, ask for another batch and
			// append it; otherwise 漫游 stops after eight tracks or loops them.
			if mode == RepeatLoop {
				d.refillEndless(ctx, svc, logf)
			}
			// A queue entry can be unplayable (region, VIP, withdrawn). One bad
			// entry must not leave the player stopped: walk to the next
			// candidate, bounded by the queue length so a fully unplayable
			// queue terminates with one clear log line.
			started := false
			for attempt, limit := 0, d.Queue.Len(); attempt < limit; attempt++ {
				var next *player.Track
				switch {
				case mode == RepeatOne && attempt == 0:
					next = d.Queue.Current()
				case mode == RepeatShuffle:
					next = d.Queue.ShuffleNext(func(n int) int { return rand.IntN(n) })
				default:
					// Prefer the appended tail; wrap only when the refill had
					// nothing new (the endpoint repeats itself).
					if d.Queue.Endless() {
						if t := d.Queue.Next(); t != nil {
							next = t
							break
						}
					}
					next = d.Queue.WrapNext()
				}
				if next == nil {
					break
				}
				track := *next
				if track.URL == "" {
					u, err := svc.api.SongURL(track.ID, 0)
					if err != nil || u.URL == "" {
						logf("auto-advance: skip %q: no playable stream", track.Name)
						continue
					}
					track.URL = u.URL
				}
				if err := p.Play(ctx, track); err != nil {
					logf("auto-advance: play %q: %v", track.Name, err)
					continue
				}
				started = true
				break
			}
			if !started {
				logf("auto-advance: no playable track in the queue")
			}
			mu.Unlock()
		}
	}
}

// refillEndless asks the provider for another batch and appends it to a
// provider-fed queue. Personal FM is a stream, not a fixed list: each call
// answers a handful of songs, so "play on" means fetching the next handful
// rather than looping what we already have. URLs are resolved lazily by the
// caller, so this stays one cheap request.
func (d Daemon) refillEndless(ctx context.Context, svc *Service, logf func(string, ...any)) {
	// Only at the tail: a manual "next" in the middle of the list must not
	// quietly append songs the person has not asked for yet.
	if !d.Queue.Endless() || !d.Queue.AtEnd() {
		return
	}
	// PersonalFM is one song per call; ask for a small handful so playback
	// always has a runway without a long pause when the queue runs dry.
	songs, err := svc.Roam(6)
	if err != nil || len(songs) == 0 {
		logf("roam refill: %v", err)
		return
	}
	tracks := make([]player.Track, 0, len(songs))
	for _, s := range songs {
		tracks = append(tracks, player.Track{ID: s.ID, Name: s.Name,
			Artist: strings.Join(s.Artists, " / ")})
	}
	if added, _ := d.Queue.Append(tracks); added == 0 {
		logf("roam refill: provider repeated itself (%d songs)", len(songs))
	}
}

// roamReroll replaces the endless queue with a freshly drawn batch and starts
// it. It is the explicit "换一批" action: unlike refillEndless it discards
// what is queued, because the person asked for different songs, not more of
// the same run.
func (d Daemon) roamReroll(ctx context.Context, svc *Service) (any, error) {
	// Ask for a full batch; Roam loops the one-song-per-call endpoint itself.
	songs, err := svc.Roam(20)
	if err != nil {
		return nil, err
	}
	if len(songs) == 0 {
		return nil, fmt.Errorf("漫游没有返回可播放的歌曲")
	}
	tracks := make([]player.Track, 0, len(songs))
	for _, s := range songs {
		tracks = append(tracks, player.Track{ID: s.ID, Name: s.Name,
			Artist: strings.Join(s.Artists, " / ")})
	}
	// Resolve the first track before touching the queue: a failed resolve must
	// leave the current music playing rather than stopping it.
	u, err := svc.api.SongURL(tracks[0].ID, 0)
	if err != nil || u.URL == "" {
		return nil, fmt.Errorf("漫游第一批歌曲无法解析播放地址（可能受版权限制）；请再试一次")
	}
	d.Queue.Replace(tracks)
	d.Queue.SetEndless(true)
	first := tracks[0]
	first.URL = u.URL
	if err := d.Player.Play(ctx, first); err != nil {
		return nil, err
	}
	return svc.Status(ctx)
}

// playQueueEntry starts the queue entry with this id and moves the queue cursor
// to it. The UI's queue view plays by clicking a row, and "next" only means
// something if the cursor moved with the person rather than staying behind.
func (d Daemon) playQueueEntry(ctx context.Context, svc *Service, id int64) (any, error) {
	tracks := d.Queue.Snapshot()
	idx := -1
	for i, t := range tracks {
		if t.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, fmt.Errorf("song %d is not in the queue", id)
	}
	t := d.Queue.Jump(idx)
	if t == nil {
		return nil, fmt.Errorf("song %d is not in the queue", id)
	}
	if err := d.Player.Play(ctx, *t); err != nil {
		u, rerr := svc.api.SongURL(t.ID, 0)
		if rerr != nil || u.URL == "" {
			return nil, err
		}
		fresh := *t
		fresh.URL = u.URL
		if err := d.Player.Play(ctx, fresh); err != nil {
			return nil, err
		}
	}
	return svc.Status(ctx)
}

// playListStart resolves the clicked entry. start_id wins over start: an index
// can drift when the provider list and the queue differ, and silently playing
// a different song is worse than failing.
func playListStart(tracks []playListItem, start int, startID int64) (int, error) {
	if len(tracks) == 0 {
		return 0, fmt.Errorf("the list is empty")
	}
	if startID > 0 {
		for i, it := range tracks {
			if it.ID == startID {
				return i, nil
			}
		}
		return 0, fmt.Errorf("track %d is not in the list", startID)
	}
	if start < 0 || start >= len(tracks) {
		return 0, nil
	}
	return start, nil
}

// playList replaces the queue with the list the person is looking at and starts
// at the clicked row. The clicked track's stream is resolved before the queue
// is touched, so an unplayable row reports its own reason instead of leaving a
// new queue behind and the old song playing.
func (d Daemon) playList(ctx context.Context, svc *Service, p playListParams) (any, error) {
	start, err := playListStart(p.Tracks, p.Start, p.StartID)
	if err != nil {
		return nil, err
	}
	clicked := p.Tracks[start]
	u, err := svc.api.SongURL(clicked.ID, 0)
	if err != nil || u.URL == "" {
		return nil, fmt.Errorf("no playable stream for %q (region, VIP, or withdrawn)", clicked.Name)
	}
	tracks := make([]player.Track, 0, len(p.Tracks))
	for _, it := range p.Tracks {
		tracks = append(tracks, player.Track{ID: it.ID, Name: it.Name, Artist: it.Artist})
	}
	d.Queue.Replace(tracks)
	d.Queue.SetEndless(p.Endless)
	t := d.Queue.Jump(start)
	if t == nil {
		return nil, fmt.Errorf("the list is empty")
	}
	first := *t
	first.URL = u.URL
	if err := d.Player.Play(ctx, first); err != nil {
		return nil, err
	}
	return svc.Status(ctx)
}

// step moves the queue one track and starts it.
func (d Daemon) step(ctx context.Context, svc *Service, dir int) (any, error) {
	mode := d.Repeat.get()
	var t *player.Track
	if dir > 0 {
		if mode == RepeatShuffle {
			t = d.Queue.ShuffleNext(func(n int) int { return rand.IntN(n) })
		} else {
			t = d.Queue.Next()
			// Pressing next on the last row used to fail with "no next track"
			// even when autoplay would have refilled the queue a moment later.
			// 漫游 is a stream: fetching the next batch here is what makes the
			// button behave like the autoplay it sits beside.
			if t == nil && d.Queue.Endless() && d.Queue.AtEnd() {
				d.refillEndless(ctx, svc, func(string, ...any) {})
				t = d.Queue.Next()
			}
		}
	} else {
		if mode == RepeatShuffle {
			t = d.Queue.PrevPlayed()
		}
		if t == nil {
			t = d.Queue.Prev()
		}
	}
	if t == nil {
		return nil, fmt.Errorf("no %s track in the queue", map[int]string{1: "next", -1: "previous"}[dir])
	}
	// The queued URL may have expired since the playlist was resolved; a
	// failure is answered by resolving that track once, not by giving up.
	if err := d.Player.Play(ctx, *t); err != nil {
		u, rerr := svc.api.SongURL(t.ID, 0)
		if rerr != nil || u.URL == "" {
			return nil, err
		}
		fresh := *t
		fresh.URL = u.URL
		if err := d.Player.Play(ctx, fresh); err != nil {
			return nil, err
		}
	}
	return svc.Status(ctx)
}

// like applies a like after the person approves it in the terminal. A like is
// visible to other people, so it goes through the shared gate rather than
// firing straight from an agent call.
func (d Daemon) like(svc *Service, p likeParams) (any, error) {
	if p.SongID == 0 {
		return nil, fmt.Errorf("song id is required")
	}
	liked := true
	if p.Liked != nil {
		liked = *p.Liked
	}
	verb := "like"
	if !liked {
		verb = "unlike"
	}
	if p.ConfirmID == "" {
		conf, err := d.Confirm.Request(verb, p.SongID, fmt.Sprintf("%s song %d", verb, p.SongID))
		if err != nil {
			return nil, err
		}
		return conf, nil
	}
	approved, ok := d.Confirm.Consume(p.ConfirmID)
	if !ok {
		return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ConfirmID)
	}
	if approved.Target != p.SongID {
		return nil, fmt.Errorf("confirmation %s was for song %d", p.ConfirmID, approved.Target)
	}
	if err := svc.Like(approved.Target, liked); err != nil {
		return nil, err
	}
	return map[string]any{"song_id": approved.Target, "liked": liked}, nil
}

// --- parameter and result types (the wire shape) ---

type searchParams struct {
	Query string `json:"query"`
	Limit int    `json:"limit,omitempty"`
}

type playlistsParams struct {
	UID   int64 `json:"uid"`
	Limit int   `json:"limit,omitempty"`
}

type playlistParams struct {
	ID int64 `json:"id"`
}

type idParams struct {
	ID int64 `json:"id"`
}

type seekParams struct {
	Seconds float64 `json:"seconds"`
}

type volumeParams struct {
	Percent int `json:"percent"`
}

// playListParams is "play this whole visible list, starting here": the TUI's
// click-a-row semantic on the liked/roam/search views. Entries carry their
// labels so the daemon does not have to fetch metadata for every row: only the
// starting track needs a stream URL now, and later tracks resolve on demand.
type playListParams struct {
	Tracks []playListItem `json:"tracks"`
	Start  int            `json:"start"`
	// StartID is the clicked track's id. It is the authoritative anchor: the
	// provider list the UI shows and the queue the daemon builds can differ
	// (unplayable entries are dropped), so an index alone points at the wrong
	// song. Start remains as a fallback for callers that only have an index.
	StartID int64 `json:"start_id,omitempty"`
	// Endless marks a provider-refilled list: personal FM answers with a small
	// batch, so at the end of the queue the daemon asks for another batch
	// instead of wrapping to the first song. Without this, 漫游 stopped after
	// the handful of songs one PersonalFm call returns.
	Endless bool `json:"endless,omitempty"`
}

type playListItem struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Artist string `json:"artist"`
}

type likeParams struct {
	SongID    int64  `json:"song_id"`
	ConfirmID string `json:"confirm_id,omitempty"`
	// Liked is nil for a like (the MCP tool's semantics) and false for an
	// unlike, which only the terminal UI asks for.
	Liked *bool `json:"liked,omitempty"`
}

type confirmParams struct {
	ID      string `json:"id"`
	Approve bool   `json:"approve"`
}

type queueResult struct {
	Tracks  []player.Track `json:"tracks"`
	Index   int            `json:"index"`
	Current int64          `json:"current"`
}

// CallOnce dials the daemon, performs one call, and closes.
func CallOnce(ctx context.Context, s State, method string, params, out any) error {
	return daemon.CallOnce(ctx, s, method, params, out)
}

// rawParams lets the MCP adapter pass a decoded struct without re-marshaling.
func rawParams(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

var _ = strings.TrimSpace
var _ = api.Account{}
