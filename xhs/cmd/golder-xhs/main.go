// Command golder-xhs is a terminal Xiaohongshu viewer whose running instance
// can also be controlled by Golder over MCP.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/getan/golder-extras/internal/browserpane"
	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/xhscli"
)

var commands = map[string]bool{
	"up": true, "ui": true, "daemon": true, "login": true, "mcp": true,
	"status": true, "home": true, "search": true, "note": true, "open": true,
	"post": true, "pending": true, "approve": true, "deny": true, "stop": true,
	"connect": true, "print-config": true,
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "golder-xhs:", err)
		os.Exit(1)
	}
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
		fmt.Fprintln(out, "golder-xhs "+xhscli.Version)
		return nil
	case "help":
		usage(out)
		return nil
	}

	fs := flag.NewFlagSet("golder-xhs "+command, flag.ContinueOnError)
	fs.SetOutput(errOut)
	stateDir := fs.String("state", "", "private state directory (default: ~/.local/state/golder-xhs)")
	version := fs.Bool("version", false, "print the version")
	limit := fs.Int("limit", 0, "for home/search: how many notes (1-50, default 20)")
	title := fs.String("title", "", "for post: note title (<=20 chars)")
	media := fs.String("media", "", "for post: comma-separated image files (jpg/png/webp) or one video (mp4/mov)")
	dryRun := fs.Bool("dry-run", false, "for connect: print the commands instead of running them")
	if err := fs.Parse(reorderFlags(rest)); err != nil {
		return err
	}
	if *version {
		fmt.Fprintln(out, "golder-xhs "+xhscli.Version)
		return nil
	}
	if command == "print-config" {
		return printConfig(out)
	}

	statePath := *stateDir
	if statePath == "" && command != "connect" {
		if shared, ok, err := xhscli.SharedStateDir(); err != nil {
			return err
		} else if ok {
			statePath = shared
		}
	}
	state, err := xhscli.OpenState(statePath)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch command {
	case "login":
		return login(ctx, state, out)
	case "daemon":
		logFile, err := os.OpenFile(state.Log, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		defer logFile.Close()
		logf := func(format string, a ...any) { fmt.Fprintf(logFile, format+"\n", a...) }
		fmt.Fprintln(out, "golder-xhs daemon serving", state.Socket)
		runCtx, shutdown := context.WithCancel(ctx)
		defer shutdown()
		return xhscli.Daemon{State: state, Shutdown: shutdown}.Run(runCtx, logf)
	case "mcp":
		return xhscli.NewMCPServer(state).Run(ctx, &mcp.StdioTransport{})
	case "status":
		var st xhscli.Status
		if err := xhscli.CallOnce(ctx, state, "status", nil, &st); err != nil {
			return err
		}
		fmt.Fprintf(out, "logged_in=%v browser=%v\n", st.LoggedIn, st.Browser)
		if st.Message != "" {
			fmt.Fprintf(out, "message=%s\n", st.Message)
		}
		if st.BrowserErr != "" {
			fmt.Fprintf(out, "browser_error=%s\n", st.BrowserErr)
		}
		if st.Profile != "" {
			fmt.Fprintf(out, "profile=%s\n", st.Profile)
		}
		if st.NoteCount > 0 {
			fmt.Fprintf(out, "last_notes=%d\n", st.NoteCount)
		}
		return nil
	case "home":
		var res xhscli.FeedResult
		if err := xhscli.CallOnce(ctx, state, "home", map[string]any{"limit": *limit}, &res); err != nil {
			return err
		}
		printNotes(out, res)
		return nil
	case "search":
		keyword := strings.TrimSpace(strings.Join(fs.Args(), " "))
		if keyword == "" {
			return fmt.Errorf("usage: golder-xhs search <keyword>")
		}
		var res xhscli.FeedResult
		if err := xhscli.CallOnce(ctx, state, "search",
			map[string]any{"keyword": keyword, "limit": *limit}, &res); err != nil {
			return err
		}
		printNotes(out, res)
		return nil
	case "note":
		url := strings.TrimSpace(fs.Arg(0))
		if url == "" {
			return fmt.Errorf("usage: golder-xhs note <url>")
		}
		var note xhscli.Note
		if err := xhscli.CallOnce(ctx, state, "note", map[string]string{"url": url}, &note); err != nil {
			return err
		}
		printNotes(out, xhscli.FeedResult{Notes: []xhscli.Note{note}})
		return nil
	case "open":
		url := strings.TrimSpace(fs.Arg(0))
		if url == "" {
			return fmt.Errorf("usage: golder-xhs open <url>")
		}
		var st xhscli.Status
		if err := xhscli.CallOnce(ctx, state, "open", map[string]string{"url": url}, &st); err != nil {
			return err
		}
		fmt.Fprintln(out, "opened", url)
		return nil
	case "post":
		desc := strings.TrimSpace(strings.Join(fs.Args(), " "))
		mediaPaths := splitMedia(*media)
		if strings.TrimSpace(*title) == "" || len(mediaPaths) == 0 {
			return fmt.Errorf("usage: golder-xhs post -title <title> -media a.jpg,b.png [desc]")
		}
		return postNote(ctx, state, out, *title, desc, mediaPaths)
	case "pending":
		return showPending(ctx, state, out)
	case "approve", "deny":
		id := strings.TrimSpace(fs.Arg(0))
		if id == "" {
			return fmt.Errorf("usage: golder-xhs %s <id>", command)
		}
		return answerConfirm(ctx, state, out, id, command == "approve")
	case "stop":
		return daemon.Stop(state)
	case "connect":
		return xhscli.ConnectGolder(ctx, state, out, *dryRun)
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
		return xhscli.RunTUI(ctx, state)
	case "ui":
		return xhscli.RunTUI(ctx, state)
	default:
		return fmt.Errorf("unknown command %q: use up, ui, daemon, login, mcp, status, home, search, open, post, pending, approve, deny, stop, connect, print-config, version or help", command)
	}
}

const (
	xhsLoginURL   = "https://www.xiaohongshu.com/login"
	xhsAuthCookie = "web_session"
)

var (
	loginPollInterval = 2 * time.Second
	xhsLoginTimeout   = 10 * time.Minute
)

// loginPane is the subset of a browserpane.Session used by interactive login.
type loginPane interface {
	Cookies(ctx context.Context) ([]browserpane.Cookie, error)
	Eval(ctx context.Context, script string) (json.RawMessage, error)
	Close(ctx context.Context) error
}

func login(ctx context.Context, state xhscli.State, out io.Writer) error {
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
	var st xhscli.Status
	if err := xhscli.CallOnce(ctx, state, "status", nil, &st); err != nil {
		return err
	}
	if st.LoggedIn {
		fmt.Fprintln(out, "已登录小红书。")
		return nil
	}
	if browserpane.Available() {
		profileDir := loginProfileDir(state)
		handled, err := loginInPane(ctx, out,
			func(ctx context.Context, url string) (loginPane, error) {
				if err := os.MkdirAll(profileDir, 0o700); err != nil {
					return nil, fmt.Errorf("create XHS login profile: %w", err)
				}
				sess, err := browserpane.Open(ctx, browserpane.Options{
					URL:        url,
					Name:       "xhs-login",
					ProfileDir: profileDir,
				})
				if err != nil {
					return nil, err
				}
				return sess, nil
			},
			func(ctx context.Context, cookies []browserpane.Cookie) (xhscli.Status, error) {
				return syncXhsCookies(ctx, state, cookies)
			})
		if handled {
			return err
		}
	}
	return chromeLogin(ctx, state, out)
}

func loginProfileDir(state xhscli.State) string {
	return filepath.Join(state.Dir, "chrome-login-profile")
}

// loginInPane opens a visible browser pane, waits for Xiaohongshu's
// web_session cookie, imports the cookies into the daemon's browser and closes
// the pane. handled is false when the pane cannot be opened and the caller
// should fall back to a standalone Chrome window.
func loginInPane(
	ctx context.Context,
	out io.Writer,
	open func(context.Context, string) (loginPane, error),
	syncCookies func(context.Context, []browserpane.Cookie) (xhscli.Status, error),
) (bool, error) {
	pane, err := open(ctx, xhsLoginURL)
	if err != nil {
		if ctx.Err() != nil {
			return true, nil
		}
		fmt.Fprintf(out, "无法打开浏览器面板（%v），改用独立 Chrome 窗口。\n", err)
		return false, nil
	}
	defer func() {
		if closeErr := pane.Close(context.Background()); closeErr != nil {
			fmt.Fprintf(out, "关闭浏览器面板时出错: %v\n", closeErr)
		}
	}()
	fmt.Fprintln(out, "已在当前工作区打开小红书登录面板，请在面板内完成登录（扫码或手机号）。")
	fmt.Fprintln(out, "登录完成后会自动检测并同步会话；也可以随时按 Ctrl-C 关闭面板。")
	deadline := time.Now().Add(xhsLoginTimeout)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return true, nil
		case <-time.After(loginPollInterval):
		}
		if !time.Now().Before(deadline) {
			break
		}
		cookies, cookiesErr := pane.Cookies(ctx)
		if cookiesErr != nil {
			if ctx.Err() != nil {
				return true, nil
			}
			continue
		}
		if !hasPaneCookie(cookies, xhsAuthCookie) {
			continue
		}
		probe, probeErr := pane.Eval(ctx, xhscli.LoggedInProbeJS)
		if probeErr != nil {
			if ctx.Err() != nil {
				return true, nil
			}
			continue
		}
		if !xhscli.ParseLoggedInProbe(probe) {
			continue
		}
		st, syncErr := syncCookies(ctx, cookies)
		if syncErr != nil {
			if ctx.Err() != nil {
				return true, nil
			}
			return true, fmt.Errorf("同步小红书登录状态到后台浏览器失败: %w", syncErr)
		}
		if st.ImportPending {
			fmt.Fprintln(out, "登录会话已导入，后台浏览器仍在加载，稍后会自动生效。")
			return true, nil
		}
		if !st.LoggedIn {
			continue
		}
		fmt.Fprintln(out, "已检测到小红书登录状态。")
		fmt.Fprintln(out, "登录会话已同步到后台浏览器。")
		return true, nil
	}
	return true, fmt.Errorf("等待小红书登录超时（10 分钟）；请重新运行 golder-xhs login")
}

func hasPaneCookie(cookies []browserpane.Cookie, name string) bool {
	for _, c := range cookies {
		if c.Name == name && c.Value != "" {
			return true
		}
	}
	return false
}

func browserCookiesFromPane(cookies []browserpane.Cookie) []xhscli.BrowserCookie {
	converted := make([]xhscli.BrowserCookie, 0, len(cookies))
	for _, c := range cookies {
		converted = append(converted, xhscli.BrowserCookie{
			Name:     c.Name,
			Value:    c.Value,
			Domain:   c.Domain,
			Path:     c.Path,
			Expires:  c.Expires,
			HTTPOnly: c.HTTPOnly,
			Secure:   c.Secure,
			Session:  c.Session,
			SameSite: c.SameSite,
		})
	}
	return converted
}

func syncXhsCookies(ctx context.Context, state xhscli.State, cookies []browserpane.Cookie) (xhscli.Status, error) {
	var st xhscli.Status
	if err := xhscli.CallOnce(ctx, state, "import_cookies",
		map[string]any{"cookies": browserCookiesFromPane(cookies)}, &st); err != nil {
		return st, err
	}
	return st, nil
}

func chromeLogin(ctx context.Context, state xhscli.State, out io.Writer) error {
	var opened xhscli.Status
	if err := xhscli.CallOnce(ctx, state, "login", nil, &opened); err != nil {
		return err
	}
	fmt.Fprintln(out, "浏览器已打开小红书登录页，请在弹出的 Chrome 窗口完成登录（扫码或手机号）。")
	fmt.Fprintln(out, "登录完成后会自动检测；也可以随时按 Ctrl-C 停止等待。")
	deadline := time.Now().Add(xhsLoginTimeout)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(loginPollInterval):
		}
		var cur xhscli.Status
		if err := xhscli.CallOnce(ctx, state, "status", nil, &cur); err != nil {
			return err
		}
		if cur.LoggedIn {
			fmt.Fprintln(out, "已检测到小红书登录状态。")
			return nil
		}
	}
	return fmt.Errorf("等待小红书登录超时（10 分钟）；请重新运行 golder-xhs login")
}

func printNotes(out io.Writer, res xhscli.FeedResult) {
	if len(res.Notes) == 0 {
		fmt.Fprintln(out, "no notes")
		return
	}
	for i, n := range res.Notes {
		kind := ""
		if n.Type == "video" {
			kind = " [视频]"
		}
		fmt.Fprintf(out, "%2d. %s%s  ♥%d ★%d 💬%d\n", i+1, n.Author, kind, n.Likes, n.Collects, n.Comments)
		if n.Title != "" {
			fmt.Fprintf(out, "    %s\n", n.Title)
		}
		for _, line := range strings.Split(n.Desc, "\n") {
			if strings.TrimSpace(line) != "" {
				fmt.Fprintf(out, "    %s\n", line)
			}
		}
		if len(n.Tags) > 0 {
			fmt.Fprintf(out, "    #%s\n", strings.Join(n.Tags, " #"))
		}
		fmt.Fprintf(out, "    %s\n", n.URL)
	}
}

func stateArgs(dir string) []string {
	if dir == "" {
		return nil
	}
	return []string{"--state", dir}
}

func splitMedia(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func postNote(ctx context.Context, state xhscli.State, out io.Writer, title, desc string, media []string) error {
	var conf xhscli.Confirmation
	if err := xhscli.CallOnce(ctx, state, "post",
		map[string]any{"title": title, "desc": desc, "media": media}, &conf); err != nil {
		return err
	}
	fmt.Fprintf(out, "待确认发布：\n%s\n票据: %s\n", conf.Summary, conf.ID)
	var ok map[string]bool
	if err := xhscli.CallOnce(ctx, state, "confirm",
		map[string]any{"id": conf.ID, "approve": true}, &ok); err != nil {
		return err
	}
	var posted xhscli.Posted
	if err := xhscli.CallOnce(ctx, state, "post",
		map[string]any{"title": title, "desc": desc, "media": media, "confirm_id": conf.ID}, &posted); err != nil {
		return err
	}
	if posted.URL != "" {
		fmt.Fprintf(out, "已发布笔记: %s\n", posted.URL)
	} else {
		fmt.Fprintf(out, "已发布笔记: %s\n", posted.Title)
	}
	return nil
}

func showPending(ctx context.Context, state xhscli.State, out io.Writer) error {
	var pending []xhscli.Confirmation
	if err := xhscli.CallOnce(ctx, state, "confirmations", nil, &pending); err != nil {
		return err
	}
	if len(pending) == 0 {
		fmt.Fprintln(out, "no pending confirmations")
		return nil
	}
	for _, conf := range pending {
		fmt.Fprintf(out, "%s  expires=%s\n%s\n", conf.ID, conf.Expires.Format(time.RFC3339), conf.Summary)
	}
	return nil
}

func answerConfirm(ctx context.Context, state xhscli.State, out io.Writer, id string, approve bool) error {
	var ok map[string]bool
	if err := xhscli.CallOnce(ctx, state, "confirm",
		map[string]any{"id": id, "approve": approve}, &ok); err != nil {
		return err
	}
	if approve {
		fmt.Fprintln(out, "approved")
	} else {
		fmt.Fprintln(out, "denied")
	}
	return nil
}

func printConfig(out io.Writer) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	fmt.Fprintf(out, `[mcp.servers.xhs]
enabled = false
transport = "stdio"
command = %q
args = ["mcp"]
allowed_tools = ["xhs_status", "xhs_home", "xhs_search", "xhs_post"]
call_timeout = "180s"
network = true
state_dir = true
`, exe)
	return nil
}

func reorderFlags(args []string) []string {
	boolFlags := map[string]bool{
		"-version": true, "--version": true,
		"-dry-run": true, "--dry-run": true,
	}
	var flags, positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" {
			positional = append(positional, a)
			continue
		}
		flags = append(flags, a)
		if strings.Contains(a, "=") || boolFlags[a] {
			continue
		}
		if i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	return append(flags, positional...)
}

func usage(out io.Writer) {
	fmt.Fprintln(out, `golder-xhs -- terminal Xiaohongshu viewer, controllable by Golder over MCP

  golder-xhs up            start the daemon, then open the TUI
  golder-xhs ui            attach to a running daemon
  golder-xhs login         log in to Xiaohongshu in a workspace browser pane
  golder-xhs home          print the explore/homefeed notes
  golder-xhs search <kw>   search notes by keyword
	  golder-xhs note <url>    fetch one note's full text from its detail page
  golder-xhs open <url>    open one note in the browser
  golder-xhs post -title <title> -media a.jpg,b.png [desc]
                           publish an image or video note (confirmed in this CLI)
  golder-xhs pending       list pending confirmation tickets
  golder-xhs approve <id>  approve a ticket returned by MCP xhs_post
  golder-xhs deny <id>     deny a ticket returned by MCP xhs_post
  golder-xhs status        session and browser state
  golder-xhs stop          stop the daemon and its browser
  golder-xhs connect       register with Golder as mcp:xhs
  golder-xhs print-config  print a [mcp.servers.xhs] table
  golder-xhs mcp           run the stdio MCP server

The daemon runs headless Chrome with a dedicated profile under the state directory.
Run golder-xhs login once to open a disposable workspace browser pane (falling
back to a headed Chrome window when no pane is available), then golder-xhs up
renders the explore feed from the page state and API responses captured while the real page scrolls.
TUI: r refresh, / search, enter shows the selected note detail, l login, j/k move, q exits.`)
}
