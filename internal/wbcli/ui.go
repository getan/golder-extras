package wbcli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/getan/golder-extras/internal/wbapi"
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
	fmt.Fprintln(out, "微博  golder-weibo", Version)
	if !st.LoggedIn {
		fmt.Fprintln(out, "visitor: 推荐 and 热搜 work; run `golder-weibo login` for a personal session")
	} else {
		fmt.Fprintf(out, "signed in as %s (%s)\n", st.Name, st.UserID)
	}
	fmt.Fprintln(out, "commands: /hot  /search  /status  /quit")

	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64<<10), 64<<10)
	for {
		if ctx.Err() != nil {
			return nil
		}
		fmt.Fprint(out, "weibo> ")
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
			fmt.Fprintf(out, "logged_in=%v user=%s\n", s2.LoggedIn, s2.UserID)
		case "/hot":
			var page wbapi.FeedPage
			if err := CallOnce(ctx, state, "hot", feedParams{Count: 15}, &page); err != nil {
				fmt.Fprintln(out, "error:", err)
				continue
			}
			for _, s2 := range page.Statuses {
				fmt.Fprintf(out, "%-16s %-9s %s\n", clip(s2.UserName, 16),
					wbapi.FormatAgo(s2.CreatedAt), clip(oneLine(s2.Text), 70))
			}
			fmt.Fprintf(out, "next_max_id=%d\n", page.NextMaxID)
		case "/search":
			var words []wbapi.HotWord
			if err := CallOnce(ctx, state, "hot_search", nil, &words); err != nil {
				fmt.Fprintln(out, "error:", err)
				continue
			}
			filter := strings.TrimSpace(arg)
			for _, w := range words {
				if filter != "" && !strings.Contains(w.Word, filter) {
					continue
				}
				fmt.Fprintf(out, "%2d. %s  %s\n", w.Rank, w.Word, heat(w.Heat))
			}
		default:
			fmt.Fprintln(out, "unknown command; use /hot, /search, /status or /quit")
		}
	}
}

func heat(n int64) string {
	if n <= 0 {
		return ""
	}
	if n >= 10000 {
		return fmt.Sprintf("%d万", n/10000)
	}
	return fmt.Sprintf("%d", n)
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

func oneLine(s string) string {
	return clip(strings.Join(strings.Fields(s), " "), 140)
}
