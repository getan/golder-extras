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
	"strings"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/xqapi"
	"github.com/getan/golder-extras/internal/xqcli"
)

type symbolList struct {
	Symbols []string `json:"symbols"`
}

type cookieArg struct {
	Cookie string `json:"cookie"`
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
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if *version {
		fmt.Fprintln(out, "golder-xueqiu "+xqcli.Version)
		return nil
	}
	state, err := xqcli.OpenState(*stateDir)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch command {
	case "login":
		return login(ctx, state, os.Stdin, out)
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
	case "stop":
		return daemon.Stop(state)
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
  "xueqiu_holdings", "xueqiu_timeline", "xueqiu_post", "xueqiu_comment",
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
		started, err := daemon.EnsureRunning(ctx, state, exe, stateArgs(*stateDir)...)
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

// login asks for the session cookie a signed-in browser holds. There is no
// account password flow on purpose: Xueqiu has no API-key mechanism, and a
// pasted cookie is the same credential the web client uses, without storing a
// password.
func login(ctx context.Context, state xqcli.State, in io.Reader, out io.Writer) error {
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
	if _, err := daemon.EnsureRunning(ctx, state, exe); err != nil {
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

func stateArgs(dir string) []string {
	if dir == "" {
		return nil
	}
	return []string{"--state", dir}
}

func usage(out io.Writer) {
	fmt.Fprintln(out, `golder-xueqiu -- terminal Xueqiu client, controllable by Golder over MCP

  golder-xueqiu login          paste a browser cookie (xq_a_token)
  golder-xueqiu up             start the daemon, then open the UI
  golder-xueqiu ui             attach to a running daemon
  golder-xueqiu daemon         run the daemon in the foreground
  golder-xueqiu quote S…       print quotes and exit

Flags such as --state go before positional arguments:
  golder-xueqiu quote --state DIR 600000 00700
  golder-xueqiu status         session state
  golder-xueqiu stop           stop the daemon
  golder-xueqiu mcp            MCP stdio adapter
  golder-xueqiu print-config   print a [mcp.servers.xueqiu] table

An anonymous session (no login) can read quotes; 自选, 组合, K-line, search and
the dynamic feed need a signed-in cookie.`)
}
