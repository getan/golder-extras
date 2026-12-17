package bcli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/getan/golder-extras/internal/bapi"
)

// RunInteractive picks the client that fits the input: a real terminal gets the
// full-screen TUI, everything else keeps the line interface.
func RunInteractive(ctx context.Context, state State, in io.Reader, out io.Writer, noTUI bool) error {
	if !noTUI {
		if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
			return RunTUI(ctx, state)
		}
	}
	return RunLineUI(ctx, state, in, out)
}

// RunLineUI is the scriptable client: one command per line.
func RunLineUI(ctx context.Context, state State, in io.Reader, out io.Writer) error {
	var st Status
	if err := CallOnce(ctx, state, "status", nil, &st); err != nil {
		return err
	}
	fmt.Fprintln(out, "哔哩哔哩  golder-bilibili", Version)
	if st.LoggedIn {
		fmt.Fprintf(out, "signed in as %s (%d)\n", st.Name, st.Mid)
	} else if st.Unknown {
		fmt.Fprintln(out, "identity unknown: nav could not be read; a saved session may still be valid")
	} else {
		fmt.Fprintln(out, "visitor: 480P; run `golder-bilibili login` for 1080P")
	}
	fmt.Fprintln(out, "commands: /hot  /search <kw>  /play <bvid>  /post <text>  /pending  /approve|/deny <id>  /status  /quit")

	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64<<10), 64<<10)
	for {
		if ctx.Err() != nil {
			return nil
		}
		fmt.Fprint(out, "bili> ")
		if !sc.Scan() {
			return sc.Err()
		}
		cmd, arg := parseLine(sc.Text())
		switch cmd {
		case "", "/":
			continue
		case "/quit", "/q", "quit":
			return nil
		case "/status":
			var s2 Status
			if err := CallOnce(ctx, state, "status", nil, &s2); err != nil {
				fmt.Fprintln(out, "error:", err)
				continue
			}
			fmt.Fprintf(out, "logged_in=%v\n", s2.LoggedIn)
			if s2.Now != nil {
				fmt.Fprintf(out, "now: %s (%dp)\n", s2.Now.Title, s2.Now.Height)
			}
		case "/hot":
			var got []bapi.Video
			if err := CallOnce(ctx, state, "popular", map[string]int{"count": 15}, &got); err != nil {
				fmt.Fprintln(out, "error:", err)
				continue
			}
			for _, v := range got {
				fmt.Fprintf(out, "%s  %-8s %-14s %s\n", v.ID,
					bapi.FormatDuration(v.Duration), clip(v.Owner, 14), clip(v.Title, 60))
			}
		case "/search":
			kw := strings.TrimSpace(arg)
			if kw == "" {
				fmt.Fprintln(out, "usage: /search <keyword>")
				continue
			}
			var got []bapi.Video
			if err := CallOnce(ctx, state, "search", map[string]any{"query": kw, "count": 15}, &got); err != nil {
				fmt.Fprintln(out, "error:", err)
				continue
			}
			for _, v := range got {
				fmt.Fprintf(out, "%s  %-8s %-14s %s\n", v.ID,
					bapi.FormatDuration(v.Duration), clip(v.Owner, 14), clip(v.Title, 60))
			}
		case "/play":
			bvid := strings.TrimSpace(arg)
			if bvid == "" {
				fmt.Fprintln(out, "usage: /play <bvid>")
				continue
			}
			var res Resolution
			if err := CallOnce(ctx, state, "play", map[string]string{"bvid": bvid}, &res); err != nil {
				fmt.Fprintln(out, "error:", err)
				continue
			}
			fmt.Fprintf(out, "playing: %s (%dp)\n", res.Now.Title, res.Now.Height)
		case "/post":
			text := strings.TrimSpace(arg)
			if text == "" {
				fmt.Fprintln(out, "usage: /post <text>")
				continue
			}
			var conf Confirmation
			if err := CallOnce(ctx, state, "post", postParams{Text: text}, &conf); err != nil {
				fmt.Fprintln(out, "error:", err)
				continue
			}
			fmt.Fprintf(out, "ticket %s: %s\n", conf.ID, conf.Summary)
			var ok map[string]bool
			if err := CallOnce(ctx, state, "confirm",
				confirmParams{ID: conf.ID, Approve: true}, &ok); err != nil {
				fmt.Fprintln(out, "error:", err)
				continue
			}
			var posted bapi.DynamicPost
			if err := CallOnce(ctx, state, "post",
				postParams{Text: text, ConfirmID: conf.ID}, &posted); err != nil {
				fmt.Fprintln(out, "error:", err)
				continue
			}
			fmt.Fprintf(out, "posted: %s\n", posted.URL)
		case "/pending":
			var pending []Confirmation
			if err := CallOnce(ctx, state, "confirmations", nil, &pending); err != nil {
				fmt.Fprintln(out, "error:", err)
				continue
			}
			if len(pending) == 0 {
				fmt.Fprintln(out, "no pending confirmations")
				continue
			}
			for _, c := range pending {
				fmt.Fprintf(out, "%s  %s\n", c.ID, c.Summary)
			}
		case "/approve", "/deny":
			id := strings.TrimSpace(arg)
			if id == "" {
				fmt.Fprintf(out, "usage: %s <id>\n", cmd)
				continue
			}
			var ok map[string]bool
			if err := CallOnce(ctx, state, "confirm",
				confirmParams{ID: id, Approve: cmd == "/approve"}, &ok); err != nil {
				fmt.Fprintln(out, "error:", err)
				continue
			}
			if cmd == "/approve" {
				fmt.Fprintln(out, "approved")
			} else {
				fmt.Fprintln(out, "denied")
			}
		default:
			fmt.Fprintln(out, "unknown command; use /hot, /search, /play, /post, /pending, /approve, /deny, /status or /quit")
		}
	}
}

func parseLine(raw string) (cmd, arg string) {
	line := strings.TrimSpace(raw)
	if line == "" {
		return "", ""
	}
	if i := strings.IndexAny(line, " \t"); i >= 0 {
		return line[:i], strings.TrimSpace(line[i:])
	}
	return line, ""
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
