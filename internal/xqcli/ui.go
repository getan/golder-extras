package xqcli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"github.com/getan/golder-extras/internal/xqapi"
)

// RunInteractive picks the client that fits the input: a real terminal gets the
// full-screen TUI, everything else (a pipe, a script, --no-tui) keeps the line
// interface.
func RunInteractive(ctx context.Context, state State, in io.Reader, out io.Writer, noTUI bool) error {
	if !noTUI {
		if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
			return RunTUI(ctx, state)
		}
	}
	return RunLineUI(ctx, state, in, out)
}

// RunLineUI is the scriptable client: one command per line, no cursor control.
func RunLineUI(ctx context.Context, state State, in io.Reader, out io.Writer) error {
	var st Status
	if err := CallOnce(ctx, state, "status", nil, &st); err != nil {
		return err
	}
	fmt.Fprintln(out, "golder-xueqiu", Version)
	if !st.LoggedIn {
		fmt.Fprintln(out, "anonymous: quotes work; run `golder-xueqiu login` for 自选/组合/动态")
	}
	printLineHelp(out)

	sc := bufio.NewScanner(in)
	for {
		if ctx.Err() != nil {
			return nil
		}
		fmt.Fprint(out, "xueqiu> ")
		if !sc.Scan() {
			return sc.Err()
		}
		cmd, arg := parseLine(sc.Text())
		if cmd == "" {
			continue
		}
		switch cmd {
		case "/quit", "/q", "quit":
			return nil
		case "/help":
			printLineHelp(out)
		case "/status":
			showLineStatus(ctx, state, out)
		case "/quote":
			showLineQuotes(ctx, state, out, arg)
		case "/search":
			showLineSearch(ctx, state, out, arg)
		case "/kline":
			showLineKline(ctx, state, out, arg)
		case "/watch":
			showLineWatch(ctx, state, out)
		case "/timeline":
			showLineTimeline(ctx, state, out)
		default:
			fmt.Fprintln(out, "unknown command; use /help")
		}
	}
}

func printLineHelp(out io.Writer) {
	fmt.Fprintln(out, "commands: /quote <symbol…>  /search <query>  /kline <symbol> [period] [count]")
	fmt.Fprintln(out, "          /watch           自选 (login required)")
	fmt.Fprintln(out, "          /timeline        动态 (热门 when signed out)")
	fmt.Fprintln(out, "          /status  /quit")
}

func showLineStatus(ctx context.Context, state State, out io.Writer) {
	var st Status
	if err := CallOnce(ctx, state, "status", nil, &st); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	fmt.Fprintf(out, "logged_in=%v has_session=%v user=%s\n", st.LoggedIn, st.HasSession, st.UserID)
}

func showLineQuotes(ctx context.Context, state State, out io.Writer, arg string) {
	symbols := strings.Fields(arg)
	if len(symbols) == 0 {
		fmt.Fprintln(out, "usage: /quote <symbol…>")
		return
	}
	var qs []xqapi.Quote
	if err := CallOnce(ctx, state, "quotes", symbolsParams{Symbols: symbols}, &qs); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	fmt.Fprintf(out, "%-10s %-14s %10s %8s\n", "symbol", "name", "price", "chg%")
	for _, q := range qs {
		fmt.Fprintf(out, "%-10s %-14s %10.3f %8.2f\n", q.Symbol, clip(q.Name, 14), q.Current, q.Percent)
	}
}

func showLineSearch(ctx context.Context, state State, out io.Writer, arg string) {
	if strings.TrimSpace(arg) == "" {
		fmt.Fprintln(out, "usage: /search <query>")
		return
	}
	var hits []xqapi.SymbolHit
	if err := CallOnce(ctx, state, "search", searchParams{Query: arg}, &hits); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	for _, h := range hits {
		fmt.Fprintf(out, "%-10s %s\n", h.Symbol, h.Name)
	}
}

func showLineKline(ctx context.Context, state State, out io.Writer, arg string) {
	fields := strings.Fields(arg)
	if len(fields) == 0 {
		fmt.Fprintln(out, "usage: /kline <symbol> [period] [count]")
		return
	}
	period, count := "day", 20
	if len(fields) > 1 {
		period = fields[1]
	}
	if len(fields) > 2 {
		if n, err := strconv.Atoi(fields[2]); err == nil {
			count = n
		}
	}
	var bars []xqapi.Candle
	if err := CallOnce(ctx, state, "kline",
		klineParams{Symbol: fields[0], Period: period, Count: count}, &bars); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	for _, b := range bars {
		fmt.Fprintf(out, "%s  O %.3f  H %.3f  L %.3f  C %.3f  %+.2f%%\n",
			formatTime(b.Time), b.Open, b.High, b.Low, b.Close, b.Percent)
	}
}

func showLineWatch(ctx context.Context, state State, out io.Writer) {
	var groups []xqapi.WatchGroup
	if err := CallOnce(ctx, state, "watch_groups", nil, &groups); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	if len(groups) == 0 {
		fmt.Fprintln(out, "no 自选 groups (login required)")
		return
	}
	for _, g := range groups {
		fmt.Fprintf(out, "%-6d %-16s %d\n", g.ID, g.Name, g.Count)
	}
}

func showLineTimeline(ctx context.Context, state State, out io.Writer) {
	var feed []xqapi.Status
	if err := CallOnce(ctx, state, "timeline", timelineParams{Limit: 15}, &feed); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	for _, s := range feed {
		fmt.Fprintf(out, "[%d] %s  %s\n    %s\n", s.ID, s.UserName, xqapi.FormatAgo(s.CreatedAt), oneLine(s.Text))
	}
}

// parseLine reads one line as a command word plus its argument.
func parseLine(raw string) (cmd, arg string) {
	line := strings.TrimSpace(raw)
	if line == "" {
		return "", ""
	}
	if i := strings.IndexFunc(line, func(r rune) bool { return r == ' ' || r == '\t' }); i >= 0 {
		return line[:i], strings.TrimSpace(line[i:])
	}
	return line, ""
}

func oneLine(s string) string {
	return clip(strings.Join(strings.Fields(s), " "), 120)
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// padCells pads s with spaces to n display columns. fmt's %-14s counts bytes,
// not columns: a Chinese name is two columns per rune but three bytes, so
// %-14s left CJK names short and long ones pushed the price column right.
func padCells(s string, n int) string {
	w := lipgloss.Width(s)
	if w >= n {
		return clipCells(s, n)
	}
	return s + strings.Repeat(" ", n-w)
}

// clipCells truncates s to at most n display columns, adding … when cut.
func clipCells(s string, n int) string {
	if lipgloss.Width(s) <= n {
		return s
	}
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if w+rw > n-1 {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	return b.String() + "…"
}

func formatTime(ms int64) string {
	if ms <= 0 {
		return "     -     "
	}
	return time.UnixMilli(ms).Format("2006-01-02")
}
