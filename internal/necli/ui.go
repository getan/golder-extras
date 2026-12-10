package necli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// RunUI is the interactive terminal client. It attaches to the daemon and never
// holds the login or the player itself, so closing it leaves the music playing.
func RunUI(ctx context.Context, state State, in io.Reader, out io.Writer) error {
	var st Status
	if err := CallOnce(ctx, state, "status", nil, &st); err != nil {
		return err
	}
	fmt.Fprintln(out, "golder-netease", Version)
	if !st.Account.LoggedIn {
		fmt.Fprintln(out, "not logged in — run `golder-netease login` in another terminal")
	}
	fmt.Fprintf(out, "backend: %s (pause=%v seek=%v)\n",
		st.Backend, st.Caps.Pause, st.Caps.Seek)
	printHelp(out)

	sc := bufio.NewScanner(in)
	for {
		if ctx.Err() != nil {
			return nil
		}
		fmt.Fprint(out, "music> ")
		if !sc.Scan() {
			return sc.Err()
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		switch {
		case line == "/quit" || line == "/q" || line == "quit":
			return nil
		case line == "/help":
			printHelp(out)
		case line == "/status":
			showStatus(ctx, state, out)
		case strings.HasPrefix(line, "/search "):
			search(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/search ")))
		case strings.HasPrefix(line, "/playlist "):
			showPlaylist(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/playlist ")))
		case strings.HasPrefix(line, "/play "):
			act(ctx, state, out, "play_song", idParams{ID: int64(atoi(strings.TrimSpace(strings.TrimPrefix(line, "/play "))))})
		case strings.HasPrefix(line, "/playlist-play "):
			act(ctx, state, out, "play_playlist", idParams{ID: int64(atoi(strings.TrimSpace(strings.TrimPrefix(line, "/playlist-play "))))})
		case line == "/pause":
			act(ctx, state, out, "pause", nil)
		case line == "/resume":
			act(ctx, state, out, "resume", nil)
		case line == "/stop":
			act(ctx, state, out, "stop", nil)
		case line == "/next":
			act(ctx, state, out, "next", nil)
		case line == "/prev":
			act(ctx, state, out, "prev", nil)
		case strings.HasPrefix(line, "/seek "):
			secs, _ := strconv.ParseFloat(strings.TrimSpace(strings.TrimPrefix(line, "/seek ")), 64)
			act(ctx, state, out, "seek", seekParams{Seconds: secs})
		case strings.HasPrefix(line, "/volume "):
			act(ctx, state, out, "volume", volumeParams{Percent: atoi(strings.TrimSpace(strings.TrimPrefix(line, "/volume ")))})
		case line == "/queue":
			showQueue(ctx, state, out)
		case line == "/pending":
			showPending(ctx, state, out)
		case strings.HasPrefix(line, "/approve "):
			answer(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/approve ")), true)
		case strings.HasPrefix(line, "/deny "):
			answer(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/deny ")), false)
		case strings.HasPrefix(line, "/like "):
			act(ctx, state, out, "like", likeParams{SongID: int64(atoi(strings.TrimSpace(strings.TrimPrefix(line, "/like "))))})
		default:
			fmt.Fprintln(out, "unknown command; use /help")
		}
	}
}

func printHelp(out io.Writer) {
	fmt.Fprintln(out, "commands: /search <kw>  /play <song-id>  /playlist <id>  /playlist-play <id>")
	fmt.Fprintln(out, "          /pause  /resume  /stop  /next  /prev  /seek <s>  /volume <0-100>")
	fmt.Fprintln(out, "          /queue  /like <song-id>  /pending  /approve|/deny <id>")
	fmt.Fprintln(out, "          /status  /quit")
}

func showStatus(ctx context.Context, state State, out io.Writer) {
	var st Status
	if err := CallOnce(ctx, state, "status", nil, &st); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	fmt.Fprintf(out, "backend=%s state=%s volume=%d queue=%d logged_in=%v\n",
		st.Backend, st.State, st.Volume, st.Queue, st.Account.LoggedIn)
	if st.Track.Name != "" {
		fmt.Fprintf(out, "playing: %s — %s\n", st.Track.Name, st.Track.Artist)
	}
}

func search(ctx context.Context, state State, out io.Writer, query string) {
	if query == "" {
		fmt.Fprintln(out, "usage: /search <keyword>")
		return
	}
	var songs []struct {
		ID       int64    `json:"id"`
		Name     string   `json:"name"`
		Artists  []string `json:"artists"`
		Album    string   `json:"album"`
		Duration int      `json:"duration_ms"`
	}
	if err := CallOnce(ctx, state, "search", searchParams{Query: query}, &songs); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	if len(songs) == 0 {
		fmt.Fprintln(out, "no matches")
		return
	}
	for _, s := range songs {
		fmt.Fprintf(out, "%-12d %-32s %-20s %s\n", s.ID, clip(s.Name, 32),
			clip(strings.Join(s.Artists, "/"), 20), duration(s.Duration))
	}
}

func showPlaylist(ctx context.Context, state State, out io.Writer, rest string) {
	id := int64(atoi(rest))
	if id == 0 {
		fmt.Fprintln(out, "usage: /playlist <id>")
		return
	}
	var d struct {
		Playlist struct {
			Name  string `json:"name"`
			Count int    `json:"track_count"`
		} `json:"playlist"`
		Tracks []struct {
			ID      int64    `json:"id"`
			Name    string   `json:"name"`
			Artists []string `json:"artists"`
		} `json:"tracks"`
	}
	if err := CallOnce(ctx, state, "playlist", playlistParams{ID: id}, &d); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	fmt.Fprintf(out, "%s (%d tracks)\n", d.Playlist.Name, d.Playlist.Count)
	for _, t := range d.Tracks {
		fmt.Fprintf(out, "  %-12d %-36s %s\n", t.ID, clip(t.Name, 36),
			clip(strings.Join(t.Artists, "/"), 24))
	}
}

func showQueue(ctx context.Context, state State, out io.Writer) {
	var q queueResult
	if err := CallOnce(ctx, state, "queue", nil, &q); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	if len(q.Tracks) == 0 {
		fmt.Fprintln(out, "queue is empty")
		return
	}
	for i, t := range q.Tracks {
		mark := " "
		if i == q.Index {
			mark = "▶"
		}
		fmt.Fprintf(out, "%s %2d. %-32s %s\n", mark, i+1, clip(t.Name, 32), clip(t.Artist, 24))
	}
}

func showPending(ctx context.Context, state State, out io.Writer) {
	var pending []Confirmation
	if err := CallOnce(ctx, state, "confirmations", nil, &pending); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	if len(pending) == 0 {
		fmt.Fprintln(out, "nothing awaiting approval")
		return
	}
	for _, c := range pending {
		fmt.Fprintf(out, "%s  %s → %s  (expires %s)\n", c.ID, c.Kind, c.Summary, c.Expires.Format("15:04:05"))
	}
}

func answer(ctx context.Context, state State, out io.Writer, id string, approve bool) {
	if id == "" {
		fmt.Fprintln(out, "usage: /approve <id> | /deny <id>")
		return
	}
	var res map[string]bool
	if err := CallOnce(ctx, state, "confirm", confirmParams{ID: id, Approve: approve}, &res); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	if approve {
		fmt.Fprintln(out, "approved")
	} else {
		fmt.Fprintln(out, "denied")
	}
}

// act performs one state-changing call and prints a compact result.
func act(ctx context.Context, state State, out io.Writer, method string, params any) {
	var st Status
	if err := CallOnce(ctx, state, method, params, &st); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	if st.Track.Name != "" {
		fmt.Fprintf(out, "%s: %s — %s\n", st.State, st.Track.Name, st.Track.Artist)
		return
	}
	fmt.Fprintf(out, "%s\n", st.State)
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func duration(ms int) string {
	if ms <= 0 {
		return ""
	}
	sec := ms / 1000
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}
