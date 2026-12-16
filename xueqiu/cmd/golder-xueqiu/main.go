// Command golder-xueqiu is a terminal Xueqiu client whose running instance can
// also be controlled by Golder over MCP.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"rsc.io/qr"

	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/qrtext"
	"github.com/getan/golder-extras/internal/xqapi"
	"github.com/getan/golder-extras/internal/xqcli"
)

type symbolList struct {
	Symbols []string `json:"symbols"`
}

type cookieArg struct {
	Cookie string `json:"cookie"`
}

type hotCubesArg struct {
	Profit string `json:"profit,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

type feedArg struct {
	MaxID  int64  `json:"max_id,omitempty"`
	Limit  int    `json:"limit,omitempty"`
	Source string `json:"source,omitempty"`
}

type statusArg struct {
	ID     int64 `json:"id"`
	UserID int64 `json:"user_id"`
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "golder-xueqiu:", err)
		os.Exit(1)
	}
}

var commands = map[string]bool{
	"up": true, "ui": true, "daemon": true, "login": true, "mcp": true,
	"status": true, "stop": true, "print-config": true, "quote": true,
	"connect": true, "cubes": true, "feed": true, "show": true,
}

func run(args []string, out, errOut io.Writer) error {
	command, rest, picked := "ui", make([]string, 0, len(args)), false
	for _, a := range args {
		if !picked && commands[a] && !strings.HasPrefix(a, "-") {
			command, picked = a, true
			continue
		}
		rest = append(rest, a)
	}
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") && (rest[0] == "version" || rest[0] == "help") {
		command, rest = rest[0], rest[1:]
	}
	switch command {
	case "version":
		fmt.Fprintln(out, "golder-xueqiu "+xqcli.Version)
		return nil
	case "help":
		usage(out)
		return nil
	}

	fs := flag.NewFlagSet("golder-xueqiu "+command, flag.ContinueOnError)
	fs.SetOutput(errOut)
	stateDir := fs.String("state", "", "private state directory (default: ~/.local/state/golder-xueqiu)")
	version := fs.Bool("version", false, "print the version")
	noTUI := fs.Bool("no-tui", false, "keep the line interface instead of the full-screen TUI")
	manualCookie := fs.Bool("cookie", false, "paste a browser cookie instead of scanning a QR code")
	noQR := fs.Bool("no-qr", false, "same as -cookie; for terminals that cannot show a QR code")
	dryRun := fs.Bool("dry-run", false, "for connect: print the commands instead of running them")
	profit := fs.String("profit", "monthly_gain", "for cubes: monthly_gain, daily_gain or annualized_gain_rate")
	limit := fs.Int("limit", 0, "for cubes/feed: how many rows")
	maxID := fs.Int64("max-id", 0, "for feed: load the page after this cursor")
	source := fs.String("source", "", "for feed: following, hot, live (7x24), news, fund, investor, etf")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if *version {
		fmt.Fprintln(out, "golder-xueqiu "+xqcli.Version)
		return nil
	}
	statePath := *stateDir
	if statePath == "" && command != "connect" && command != "mcp" && command != "print-config" {
		if shared, ok, err := xqcli.SharedStateDir(); err != nil {
			return err
		} else if ok {
			statePath = shared
		}
	}
	state, err := xqcli.OpenState(statePath)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch command {
	case "login":
		return login(ctx, state, os.Stdin, out, *manualCookie || *noQR)
	case "daemon":
		logFile, err := os.OpenFile(state.Log, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		defer logFile.Close()
		logf := func(format string, a ...any) { fmt.Fprintf(logFile, format+"\n", a...) }
		fmt.Fprintln(out, "golder-xueqiu daemon serving", state.Socket)
		runCtx, shutdown := context.WithCancel(ctx)
		defer shutdown()
		return xqcli.Daemon{State: state, Shutdown: shutdown}.Run(runCtx, logf)
	case "mcp":
		// Deliberately no daemon start here. Golder runs extensions inside its
		// own sandbox with network denied; a daemon spawned from this process
		// inherits that denial and every provider request fails with
		// "operation not permitted". `connect` starts the daemon outside the
		// sandbox instead, and this adapter only dials its socket.
		return xqcli.NewMCPServer(state).Run(ctx, &mcp.StdioTransport{})
	case "status":
		var st xqcli.Status
		if err := xqcli.CallOnce(ctx, state, "status", nil, &st); err != nil {
			return err
		}
		fmt.Fprintf(out, "logged_in=%v has_session=%v user=%s updated=%s\n",
			st.LoggedIn, st.HasSession, st.UserID, st.UpdatedAt)
		return nil
	case "quote":
		if fs.NArg() == 0 {
			return fmt.Errorf("usage: golder-xueqiu quote <symbol> [symbol…]")
		}
		var qs []xqapi.Quote
		if err := xqcli.CallOnce(ctx, state, "quotes",
			symbolList{Symbols: fs.Args()}, &qs); err != nil {
			return err
		}
		fmt.Fprintf(out, "%-10s %-12s %10s %8s %12s\n", "symbol", "name", "price", "chg%", "amount")
		for _, q := range qs {
			fmt.Fprintf(out, "%-10s %-12s %10.3f %8.2f %12.0f\n",
				q.Symbol, clip(q.Name, 12), q.Current, q.Percent, q.Amount)
		}
		return nil
	case "cubes":
		var list []xqapi.HotCube
		if err := xqcli.CallOnce(ctx, state, "hot_cubes",
			hotCubesArg{Profit: *profit, Limit: *limit}, &list); err != nil {
			return err
		}
		fmt.Fprintf(out, "%-8s %-18s %8s %8s %8s %8s\n", "symbol", "name", "daily%", "month%", "total%", "followers")
		for _, c := range list {
			fmt.Fprintf(out, "%-8s %-18s %8.2f %8.2f %8.2f %8d\n",
				c.Symbol, clip(c.Name, 18), c.DailyGain, c.MonthlyGain, c.TotalGain, c.Followers)
		}
		return nil
	case "feed":
		var page xqapi.FeedPage
		if err := xqcli.CallOnce(ctx, state, "timeline_page",
			feedArg{MaxID: *maxID, Limit: *limit, Source: *source}, &page); err != nil {
			return err
		}
		for _, s := range page.Statuses {
			fmt.Fprintf(out, "[%d] %s  %s\n    %s\n", s.ID, s.UserName,
				xqapi.FormatAgo(s.CreatedAt), oneLine(s.Text))
		}
		fmt.Fprintf(out, "next_max_id=%d\n", page.NextMaxID)
		return nil
	case "show":
		if fs.NArg() == 0 {
			return fmt.Errorf("usage: golder-xueqiu show <user_id>/<status_id>  (or the post URL)")
		}
		userID, id, err := parsePostRef(fs.Arg(0))
		if err != nil {
			return err
		}
		var s xqapi.Status
		if err := xqcli.CallOnce(ctx, state, "status_show",
			statusArg{ID: id, UserID: userID}, &s); err != nil {
			return err
		}
		fmt.Fprintf(out, "%s  %s\n", s.UserName, xqapi.FormatAgo(s.CreatedAt))
		fmt.Fprintln(out, s.Text)
		return nil
	case "stop":
		return daemon.Stop(state)
	case "connect":
		return xqcli.ConnectGolder(ctx, state, out, *dryRun)
	case "print-config":
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		fmt.Fprintf(out, `[mcp.servers.xueqiu]
enabled = false
transport = "stdio"
command = %q
args = ["mcp"]
allowed_tools = [
  "xueqiu_status", "xueqiu_quote", "xueqiu_quotes", "xueqiu_kline",
  "xueqiu_search", "xueqiu_watchlist", "xueqiu_watch_items", "xueqiu_cube",
  "xueqiu_holdings", "xueqiu_timeline", "xueqiu_post_text", "xueqiu_post", "xueqiu_comment",
  "xueqiu_like",
]
call_timeout = "60s"
network = false
state_dir = true
`, exe)
		return nil
	case "up":
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		started, err := daemon.EnsureRunning(ctx, state, exe, stateArgs(state.Dir)...)
		if err != nil {
			return err
		}
		if started {
			fmt.Fprintln(out, "daemon started")
		}
		return xqcli.RunInteractive(ctx, state, os.Stdin, out, *noTUI)
	case "ui":
		return xqcli.RunInteractive(ctx, state, os.Stdin, out, *noTUI)
	default:
		return fmt.Errorf("unknown command %q: use up, ui, daemon, login, mcp, status, quote, stop, print-config, version or help", command)
	}
}

// login signs in with the same QR code the web page shows. The app on the
// phone confirms it, and the session cookie lands in the terminal's jar; no
// password ever reaches this program. --cookie keeps the old paste path for a
// terminal that cannot show a code.
func login(ctx context.Context, state xqcli.State, in io.Reader, out io.Writer, manual bool) error {
	if manual {
		return loginWithCookie(ctx, state, in, out)
	}
	q, err := xqapi.NewQRLogin()
	if err != nil {
		return err
	}
	scanURL, err := q.Generate(ctx)
	if err != nil {
		return fmt.Errorf("%w (if this persists, retry with --cookie)", err)
	}
	code, err := q.Code(scanURL)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "雪球登录：用雪球 App 扫描下面的二维码，并在手机上确认。")
	fmt.Fprintln(out)
	if err := qrtext.Write(out, scanURL, qr.L); err != nil {
		return err
	}
	fmt.Fprintf(out, "\n（二维码较宽时可放大终端，或直接用手机打开 %s）\n\n", scanURL)

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	deadline := time.NewTimer(5 * time.Minute)
	defer deadline.Stop()
	last := xqapi.QRState(-1)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("二维码已过期，请重新运行 login")
		case <-ticker.C:
		}
		st, err := q.Poll(ctx, code)
		if err != nil {
			return err
		}
		if st != last {
			fmt.Fprintln(out, st.String())
			last = st
		}
		switch st {
		case xqapi.QRCancelled:
			return fmt.Errorf("已在手机端取消登录")
		case xqapi.QRExpired:
			return fmt.Errorf("二维码已过期，请重新运行 login")
		case xqapi.QRLoggedIn:
			cookie := q.Cookie()
			if !strings.Contains(cookie, "xq_a_token=") {
				return fmt.Errorf("登录成功，但没有收到会话 cookie")
			}
			return saveSession(ctx, state, cookie, out)
		}
	}
}

func loginWithCookie(ctx context.Context, state xqcli.State, in io.Reader, out io.Writer) error {
	fmt.Fprintln(out, "Xueqiu login: paste the cookie from a signed-in browser.")
	fmt.Fprintln(out, "  xueqiu.com → DevTools → Application/Storage → Cookies → copy all as `k=v; k=v`")
	fmt.Fprint(out, "cookie: ")
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64<<10), 64<<10)
	if !sc.Scan() {
		return fmt.Errorf("no cookie entered")
	}
	cookie := strings.TrimSpace(sc.Text())
	if !strings.Contains(cookie, "xq_a_token=") {
		return fmt.Errorf("the cookie must contain xq_a_token=…")
	}
	return saveSession(ctx, state, cookie, out)
}

// saveSession hands the cookie to the daemon when it is running, so the live
// client picks it up without a restart; otherwise a daemon is started for the
// same reason.
func saveSession(ctx context.Context, state xqcli.State, cookie string, out io.Writer) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// Save through the daemon when it is running, so the live client picks the
	// new cookie up without a restart; otherwise write it directly.
	var st xqcli.Status
	if err := xqcli.CallOnce(ctx, state, "set_cookie",
		cookieArg{Cookie: cookie}, &st); err == nil {
		fmt.Fprintf(out, "signed in (user %s)\n", st.UserID)
		return nil
	}
	if _, err := daemon.EnsureRunning(ctx, state, exe, stateArgs(state.Dir)...); err != nil {
		return err
	}
	if err := xqcli.CallOnce(ctx, state, "set_cookie",
		cookieArg{Cookie: cookie}, &st); err != nil {
		return err
	}
	fmt.Fprintf(out, "signed in (user %s)\n", st.UserID)
	return nil
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// oneLine collapses whitespace so a multi-line post fits one table row.
func oneLine(s string) string {
	return clip(strings.Join(strings.Fields(s), " "), 120)
}

// parsePostRef accepts "userID/statusID" and a post URL such as
// https://xueqiu.com/1566609429/420845489, because that is what a browser
// shows and what a person is likely to copy.
func parsePostRef(ref string) (userID, statusID int64, err error) {
	ref = strings.TrimRight(strings.TrimSpace(ref), "/")
	if i := strings.Index(ref, "?"); i >= 0 {
		ref = ref[:i]
	}
	parts := strings.Split(ref, "/")
	if len(parts) < 2 {
		return 0, 0, fmt.Errorf("want <user_id>/<status_id> or a post URL, got %q", ref)
	}
	userID, err = strconv.ParseInt(parts[len(parts)-2], 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("user id in %q is not a number", ref)
	}
	statusID, err = strconv.ParseInt(parts[len(parts)-1], 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("status id in %q is not a number", ref)
	}
	if userID <= 0 || statusID <= 0 {
		return 0, 0, fmt.Errorf("ids in %q must be positive", ref)
	}
	return userID, statusID, nil
}

func stateArgs(dir string) []string {
	if dir == "" {
		return nil
	}
	return []string{"--state", dir}
}

func usage(out io.Writer) {
	fmt.Fprintln(out, `golder-xueqiu -- terminal Xueqiu client, controllable by Golder over MCP

  golder-xueqiu login          scan a QR code with the 雪球 App
  golder-xueqiu login --cookie paste xq_a_token=… instead
  golder-xueqiu up             start the daemon, then open the UI
  golder-xueqiu ui             attach to a running daemon
  golder-xueqiu daemon         run the daemon in the foreground
  golder-xueqiu quote S…       print quotes and exit
  golder-xueqiu cubes          discover 组合广场 (--profit, --limit)
  golder-xueqiu feed           print one page of 动态 and its next cursor
                               (--source following|hot|live|news|fund|investor|etf)
  golder-xueqiu show U/ID      print one 动态's full text (user/status)

Flags such as --state go before positional arguments:
  golder-xueqiu quote --state DIR 600000 00700
  golder-xueqiu status         session state
  golder-xueqiu stop           stop the daemon
  golder-xueqiu connect        register with Golder as mcp:xueqiu and enable it
  golder-xueqiu mcp            MCP stdio adapter
  golder-xueqiu print-config   print a [mcp.servers.xueqiu] table

An anonymous session (no login) can read quotes; 自选, 组合, K-line, search and
the dynamic feed need a signed-in cookie.`)
}
