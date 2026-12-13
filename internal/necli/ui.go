package necli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/term"
)

// RunUI is the interactive terminal client. It attaches to the daemon and never
// holds the login or the player itself, so closing it leaves the music playing.
func RunUI(ctx context.Context, state State, in io.Reader, out io.Writer) error {
	var st Status
	if err := CallOnce(ctx, state, "status", nil, &st); err != nil {
		return err
	}
	// Same header shape as the TUI and the other programs: the app name first,
	// so a terminal or a log clearly says which program it is.
	fmt.Fprintf(out, "云音乐  golder-netease %s\n", Version)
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
		cmd, arg := parseCommand(sc.Text())
		if cmd == "" {
			continue
		}
		switch cmd {
		case "/quit", "/q", "quit":
			return nil
		case "/help":
			printHelp(out)
		case "/status":
			showStatus(ctx, state, out)
		case "/search":
			search(ctx, state, out, arg)
		case "/playlist":
			showPlaylist(ctx, state, out, arg)
		case "/play":
			id := int64(atoi(arg))
			if id == 0 {
				fmt.Fprintln(out, "usage: /play <song-id>")
				continue
			}
			act(ctx, state, out, "play_song", idParams{ID: id})
		case "/playlist-play":
			id := int64(atoi(arg))
			if id == 0 {
				fmt.Fprintln(out, "usage: /playlist-play <id>")
				continue
			}
			act(ctx, state, out, "play_playlist", idParams{ID: id})
		case "/pause":
			act(ctx, state, out, "pause", nil)
		case "/resume":
			act(ctx, state, out, "resume", nil)
		case "/stop":
			act(ctx, state, out, "stop", nil)
		case "/next":
			act(ctx, state, out, "next", nil)
		case "/prev":
			act(ctx, state, out, "prev", nil)
		case "/seek":
			if arg == "" {
				fmt.Fprintln(out, "usage: /seek <seconds>")
				continue
			}
			secs, _ := strconv.ParseFloat(arg, 64)
			act(ctx, state, out, "seek", seekParams{Seconds: secs})
		case "/volume":
			if arg == "" {
				fmt.Fprintln(out, "usage: /volume <0-100>")
				continue
			}
			act(ctx, state, out, "volume", volumeParams{Percent: atoi(arg)})
		case "/queue":
			showQueue(ctx, state, out)
		case "/pending":
			showPending(ctx, state, out)
		case "/approve":
			answer(ctx, state, out, arg, true)
		case "/deny":
			answer(ctx, state, out, arg, false)
		case "/like":
			id := int64(atoi(arg))
			if id == 0 {
				fmt.Fprintln(out, "usage: /like <song-id>")
				continue
			}
			act(ctx, state, out, "like", likeParams{SongID: id})
		default:
			fmt.Fprintln(out, "unknown command; use /help")
		}
	}
}

// RunInteractive picks the client that fits the input. A real terminal gets the
// full-screen TUI; a pipe, a script or --no-tui keeps the line UI, which is the
// same surface the tests and the docs have always used.
func RunInteractive(ctx context.Context, state State, in io.Reader, out io.Writer, noTUI bool) error {
	if !noTUI {
		if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
			return RunTUI(ctx, state)
		}
	}
	return RunUI(ctx, state, in, out)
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

// parseCommand reads one terminal line as a command word plus its argument.
//
// Matching uses the command word alone, never the space after it: `/pause`,
// `/pause ` and `  /pause  ` are one command. Argument commands take whatever
// follows the first run of space, so `/search 打上 花火` keeps the inner space.
func parseCommand(raw string) (cmd, arg string) {
	line := normalizeLine(raw)
	if line == "" {
		return "", ""
	}
	if i := strings.IndexFunc(line, unicode.IsSpace); i >= 0 {
		return line[:i], strings.TrimSpace(line[i:])
	}
	return line, ""
}

// normalizeLine removes what the layer between a person and this parser adds:
// ANSI escapes from a bracketed paste, zero-width characters (some input
// methods emit them), and a full-width solidus, which a Chinese input method
// produces for the same key as "/". Without the fold, `／pause` is a
// perfectly typed command that the parser calls unknown.
func normalizeLine(s string) string {
	s = stripANSI(s)
	s = strings.Map(func(r rune) rune {
		switch r {
		case '\u200b', '\u200c', '\u200d', '\ufeff': // zero-width space/joiners, BOM
			return -1
		case '\uff0f': // ／
			return '/'
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// stripANSI drops CSI escape sequences (ESC [ ... final byte), which are what
// a bracketed paste or a line-editing prompt leaves in otherwise plain input.
func stripANSI(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && ((s[j] >= '0' && s[j] <= '9') || s[j] == ';') {
				j++
			}
			if j < len(s) {
				j++ // the final byte that ends the sequence
			}
			i = j
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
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
