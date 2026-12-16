// Command golder-weibo is a terminal Weibo client whose running instance can
// also be controlled by Golder over MCP.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"rsc.io/qr"

	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/qrtext"
	"github.com/getan/golder-extras/internal/wbapi"
	"github.com/getan/golder-extras/internal/wbcli"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "golder-weibo:", err)
		os.Exit(1)
	}
}

var commands = map[string]bool{
	"up": true, "ui": true, "daemon": true, "login": true, "mcp": true,
	"status": true, "stop": true, "connect": true, "print-config": true,
	"hot": true, "search": true,
}

type feedArg struct {
	Count int   `json:"count,omitempty"`
	MaxID int64 `json:"max_id,omitempty"`
}

type cookieArg struct {
	Cookie string `json:"cookie"`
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
		fmt.Fprintln(out, "golder-weibo "+wbcli.Version)
		return nil
	case "help":
		usage(out)
		return nil
	}

	fs := flag.NewFlagSet("golder-weibo "+command, flag.ContinueOnError)
	fs.SetOutput(errOut)
	stateDir := fs.String("state", "", "private state directory (default: ~/.local/state/golder-weibo)")
	version := fs.Bool("version", false, "print the version")
	noTUI := fs.Bool("no-tui", false, "keep the line interface instead of the full-screen TUI")
	cookie := fs.String("cookie", "", "for login: paste a browser cookie instead of scanning")
	limit := fs.Int("limit", 0, "for hot: how many posts")
	maxID := fs.Int64("max-id", 0, "for hot: continue after this cursor")
	dryRun := fs.Bool("dry-run", false, "for connect: print the commands instead of running them")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if *version {
		fmt.Fprintln(out, "golder-weibo "+wbcli.Version)
		return nil
	}
	statePath := *stateDir
	if statePath == "" && command != "connect" && command != "mcp" && command != "print-config" {
		if shared, ok, err := wbcli.SharedStateDir(); err != nil {
			return err
		} else if ok {
			statePath = shared
		}
	}
	state, err := wbcli.OpenState(statePath)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch command {
	case "login":
		if *cookie != "" {
			return saveSession(ctx, state, *cookie, out)
		}
		return login(ctx, state, out)
	case "daemon":
		logFile, err := os.OpenFile(state.Log, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		defer logFile.Close()
		logf := func(format string, a ...any) { fmt.Fprintf(logFile, format+"\n", a...) }
		fmt.Fprintln(out, "golder-weibo daemon serving", state.Socket)
		runCtx, shutdown := context.WithCancel(ctx)
		defer shutdown()
		return wbcli.Daemon{State: state, Shutdown: shutdown}.Run(runCtx, logf)
	case "mcp":
		return wbcli.NewMCPServer(state).Run(ctx, &mcp.StdioTransport{})
	case "status":
		var st wbcli.Status
		if err := wbcli.CallOnce(ctx, state, "status", nil, &st); err != nil {
			return err
		}
		fmt.Fprintf(out, "logged_in=%v visitor=%v user=%s\n", st.LoggedIn, st.Visitor, st.UserID)
		return nil
	case "hot":
		var page wbapi.FeedPage
		if err := wbcli.CallOnce(ctx, state, "hot", feedArg{Count: *limit, MaxID: *maxID}, &page); err != nil {
			return err
		}
		for _, s := range page.Statuses {
			fmt.Fprintf(out, "[%d] %s  %s\n    %s\n", s.ID, s.UserName,
				wbapi.FormatAgo(s.CreatedAt), oneLine(s.Text))
		}
		fmt.Fprintf(out, "next_max_id=%d\n", page.NextMaxID)
		return nil
	case "search":
		var words []wbapi.HotWord
		if err := wbcli.CallOnce(ctx, state, "hot_search", nil, &words); err != nil {
			return err
		}
		filter := strings.TrimSpace(fs.Arg(0))
		for _, w := range words {
			if filter != "" && !strings.Contains(w.Word, filter) {
				continue
			}
			fmt.Fprintf(out, "%2d. %s  %s %s\n", w.Rank, w.Word, heat(w.Heat), w.Label)
		}
		return nil
	case "stop":
		return daemon.Stop(state)
	case "connect":
		return wbcli.ConnectGolder(ctx, state, out, *dryRun)
	case "print-config":
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		fmt.Fprintf(out, `[mcp.servers.weibo]
enabled = false
transport = "stdio"
command = %q
args = ["mcp"]
allowed_tools = ["weibo_status", "weibo_hot", "weibo_hot_search"]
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
		return wbcli.RunInteractive(ctx, state, os.Stdin, out, *noTUI)
	case "ui":
		return wbcli.RunInteractive(ctx, state, os.Stdin, out, *noTUI)
	default:
		return fmt.Errorf("unknown command %q: use up, ui, daemon, login, mcp, status, hot, search, stop, connect, print-config, version or help", command)
	}
}

// login draws the same 扫码登录 the web page uses, polls its state, and stores
// the session cookie the server issues on confirmation.
func login(ctx context.Context, state wbcli.State, out io.Writer) error {
	q, err := wbapi.NewQRLogin()
	if err != nil {
		return err
	}
	qrid, payload, err := q.Generate(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "微博登录：用微博 App 扫描下面的二维码，并在手机上确认。")
	fmt.Fprintln(out)
	if err := qrtext.Write(out, payload, qr.L); err != nil {
		return err
	}
	fmt.Fprintf(out, "\n（也可用手机打开 %s）\n\n", payload)

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	deadline := time.NewTimer(3 * time.Minute)
	defer deadline.Stop()
	last := wbapi.QRState(-1)
	for {
		select {
		case <-ctx.Done():
			// Ctrl-C is the person declining to scan, not an error to print.
			return nil
		case <-deadline.C:
			return fmt.Errorf("二维码已过期，请重新运行 login")
		case <-ticker.C:
		}
		st, err := q.Poll(ctx, qrid)
		if err != nil {
			return err
		}
		if st != last {
			fmt.Fprintln(out, st.String())
			last = st
		}
		switch st {
		case wbapi.QRCancelled:
			return fmt.Errorf("已在手机端取消登录")
		case wbapi.QRExpired:
			return fmt.Errorf("二维码已过期，请重新运行 login")
		case wbapi.QRConfirmed:
			ck := q.Cookie()
			if !strings.Contains(ck, "SUB=") {
				// One more beat: the callback can set SUB on a redirect the
				// jar sees a moment after the check answer.
				time.Sleep(500 * time.Millisecond)
				ck = q.Cookie()
			}
			if !strings.Contains(ck, "SUB=") {
				return fmt.Errorf("登录确认了，但没有收到会话 cookie；请重试")
			}
			return saveSession(ctx, state, ck, out)
		}
	}
}

// saveSession hands the cookie to the daemon when it is running, so the live
// client picks it up without a restart; otherwise a daemon is started.
func saveSession(ctx context.Context, state wbcli.State, cookie string, out io.Writer) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	var st wbcli.Status
	if err := wbcli.CallOnce(ctx, state, "set_cookie", cookieArg{Cookie: cookie}, &st); err != nil {
		if _, err := daemon.EnsureRunning(ctx, state, exe, stateArgs(state.Dir)...); err != nil {
			return err
		}
		if err := wbcli.CallOnce(ctx, state, "set_cookie", cookieArg{Cookie: cookie}, &st); err != nil {
			return err
		}
	}
	// A SUB in the jar is not proof that weibo.com accepted it: the QR flow
	// can hand back a passport session that weibo.com still treats as a
	// visitor (ok:-100, SSO bridge 6102). Say so instead of "signed in ()".
	if st.LoggedIn && st.Name != "" {
		fmt.Fprintf(out, "signed in (%s)\n", st.Name)
		return nil
	}
	fmt.Fprintf(out, "已收到会话 cookie（字段：%s），但 weibo.com 仍未认可它（仍未登录）。\n", cookieNames(cookie))
	fmt.Fprintln(out, "推荐/热搜作为访客仍可使用；个人会话请改用浏览器 cookie：")
	fmt.Fprintln(out, "  golder-weibo login --cookie '从浏览器复制的完整 Cookie 请求头'")
	return fmt.Errorf("weibo: 会话 cookie 未被 weibo.com 认可，未建立个人会话")
}

// cookieNames lists the field names of a cookie string without printing the
// values, so a failed login report says which cookies actually arrived.
func cookieNames(raw string) string {
	seen := map[string]bool{}
	var names []string
	for _, part := range strings.Split(raw, ";") {
		name, _, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && name != "" && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

func heat(n int64) string {
	if n >= 10000 {
		return fmt.Sprintf("%d万", n/10000)
	}
	if n <= 0 {
		return ""
	}
	return fmt.Sprintf("%d", n)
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

func stateArgs(dir string) []string {
	if dir == "" {
		return nil
	}
	return []string{"--state", dir}
}

func usage(out io.Writer) {
	fmt.Fprintln(out, `golder-weibo -- terminal Weibo client, controllable by Golder over MCP

  golder-weibo login          scan a QR code with the Weibo app
  golder-weibo login --cookie paste a browser cookie instead
  golder-weibo up             start the daemon, then open the UI
  golder-weibo ui             attach to a running daemon
  golder-weibo daemon         run the daemon in the foreground
  golder-weibo hot            print one page of 推荐 and its next cursor
  golder-weibo search [kw]    print 热搜, optionally filtered
  golder-weibo status         session state
  golder-weibo stop           stop the daemon
  golder-weibo connect        register with Golder as mcp:weibo and enable it
  golder-weibo print-config   print a [mcp.servers.weibo] table

Tabs: 1 推荐 (the home feed) and 2 热搜. A visitor session can read both; the
QR login adds a personal session for future personal endpoints.`)
}
