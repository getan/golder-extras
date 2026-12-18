// Command golder-x is a terminal X home-timeline viewer whose running instance
// can also be controlled by Golder over MCP.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/getan/golder-extras/internal/browserpane"
	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/xcli"
)

var commands = map[string]bool{
	"up": true, "ui": true, "daemon": true, "login": true, "mcp": true,
	"status": true, "home": true, "open": true, "post": true, "reply": true,
	"pending": true, "approve": true, "deny": true, "stop": true,
	"connect": true, "print-config": true,
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "golder-x:", err)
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
		fmt.Fprintln(out, "golder-x "+xcli.Version)
		return nil
	case "help":
		usage(out)
		return nil
	}

	fs := flag.NewFlagSet("golder-x "+command, flag.ContinueOnError)
	fs.SetOutput(errOut)
	stateDir := fs.String("state", "", "private state directory (default: ~/.local/state/golder-x)")
	version := fs.Bool("version", false, "print the version")
	limit := fs.Int("limit", 0, "for home: how many posts (1-50, default 20)")
	media := fs.String("media", "", "for post/reply: comma-separated image/video files to attach")
	dryRun := fs.Bool("dry-run", false, "for connect: print the commands instead of running them")
	if err := fs.Parse(reorderFlags(rest)); err != nil {
		return err
	}
	if *version {
		fmt.Fprintln(out, "golder-x "+xcli.Version)
		return nil
	}
	if command == "print-config" {
		return printConfig(out)
	}

	statePath := *stateDir
	if statePath == "" && command != "connect" {
		if shared, ok, err := xcli.SharedStateDir(); err != nil {
			return err
		} else if ok {
			statePath = shared
		}
	}
	state, err := xcli.OpenState(statePath)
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
		fmt.Fprintln(out, "golder-x daemon serving", state.Socket)
		runCtx, shutdown := context.WithCancel(ctx)
		defer shutdown()
		return xcli.Daemon{State: state, Shutdown: shutdown}.Run(runCtx, logf)
	case "mcp":
		return xcli.NewMCPServer(state).Run(ctx, &mcp.StdioTransport{})
	case "status":
		var st xcli.Status
		if err := xcli.CallOnce(ctx, state, "prepare", nil, &st); err != nil {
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
		if st.PostCount > 0 {
			fmt.Fprintf(out, "last_posts=%d\n", st.PostCount)
		}
		return nil
	case "home":
		var res xcli.HomeResult
		if err := xcli.CallOnce(ctx, state, "home",
			map[string]any{"limit": *limit, "tab": "for-you"}, &res); err != nil {
			return err
		}
		printPosts(out, res)
		return nil
	case "open":
		url := strings.TrimSpace(fs.Arg(0))
		if url == "" {
			return fmt.Errorf("usage: golder-x open <url>")
		}
		var st xcli.Status
		if err := xcli.CallOnce(ctx, state, "open", map[string]string{"url": url}, &st); err != nil {
			return err
		}
		fmt.Fprintln(out, "opened", url)
		return nil
	case "post":
		text := strings.TrimSpace(strings.Join(fs.Args(), " "))
		mediaPaths := splitMedia(*media)
		if text == "" && len(mediaPaths) == 0 {
			return fmt.Errorf("usage: golder-x post <text> [-media file1,file2]")
		}
		return postText(ctx, state, out, text, mediaPaths)
	case "reply":
		args := fs.Args()
		if len(args) == 0 {
			return fmt.Errorf("usage: golder-x reply <url> <text> [-media file1,file2]")
		}
		targetURL := strings.TrimSpace(args[0])
		text := strings.TrimSpace(strings.Join(args[1:], " "))
		mediaPaths := splitMedia(*media)
		if targetURL == "" || (text == "" && len(mediaPaths) == 0) {
			return fmt.Errorf("usage: golder-x reply <url> <text> [-media file1,file2]")
		}
		return replyText(ctx, state, out, targetURL, text, mediaPaths)
	case "pending":
		return showPending(ctx, state, out)
	case "approve", "deny":
		id := strings.TrimSpace(fs.Arg(0))
		if id == "" {
			return fmt.Errorf("usage: golder-x %s <id>", command)
		}
		return answerConfirm(ctx, state, out, id, command == "approve")
	case "stop":
		return daemon.Stop(state)
	case "connect":
		return xcli.ConnectGolder(ctx, state, out, *dryRun)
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
		return xcli.RunTUI(ctx, state)
	case "ui":
		return xcli.RunTUI(ctx, state)
	default:
		return fmt.Errorf("unknown command %q: use up, ui, daemon, login, mcp, status, home, open, post, pending, approve, deny, stop, connect, print-config, version or help", command)
	}
}

const (
	xLoginURL   = "https://x.com/login"
	xAuthCookie = "auth_token"
)

var (
	loginPollInterval = 2 * time.Second
	xLoginTimeout     = 10 * time.Minute
)

// loginPane is the subset of a browserpane.Session used by interactive login.
type loginPane interface {
	Cookies(ctx context.Context) ([]browserpane.Cookie, error)
	Close(ctx context.Context) error
}

func login(ctx context.Context, state xcli.State, out io.Writer) error {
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
	var st xcli.Status
	if err := xcli.CallOnce(ctx, state, "prepare", nil, &st); err != nil {
		return err
	}
	if st.LoggedIn {
		fmt.Fprintln(out, "已登录 X。")
		return nil
	}
	if wait := loginCooldownRemaining(state); wait > 0 {
		return fmt.Errorf("登录尝试过于频繁，请等待 %s 后再试（避免频繁登录触发 X 风控）", wait.Round(time.Second))
	}
	if err := recordLoginAttempt(state); err != nil {
		fmt.Fprintf(out, "记录登录冷却时间失败: %v\n", err)
	}
	if browserpane.Available() {
		profileDir := loginProfileDir(state)
		handled, err := loginInPane(ctx, out,
			func(ctx context.Context, url string) (loginPane, error) {
				if err := os.MkdirAll(profileDir, 0o700); err != nil {
					return nil, fmt.Errorf("create X login profile: %w", err)
				}
				chromePath, _ := xcli.ChromeBinary()
				sess, err := browserpane.Open(ctx, browserpane.Options{
					URL:        url,
					Name:       "x-login",
					Chrome:     chromePath,
					Proxy:      xcli.ChromeProxy(),
					ChromeArgs: xcli.ChromePrivacyArgs(),
					ProfileDir: profileDir,
				})
				if err != nil {
					return nil, err
				}
				return sess, nil
			},
			func(ctx context.Context, cookies []browserpane.Cookie) (xcli.Status, error) {
				return syncXCookies(ctx, state, cookies)
			})
		if handled {
			return err
		}
	}
	return chromeLogin(ctx, state, out)
}

func loginProfileDir(state xcli.State) string {
	return filepath.Join(state.Dir, "chrome-login-profile")
}

func loginCooldownPath(state xcli.State) string {
	return filepath.Join(state.Dir, "login-cooldown")
}

func loginCooldown() time.Duration {
	if raw := strings.TrimSpace(os.Getenv("GOLDER_X_LOGIN_COOLDOWN")); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d >= 0 {
			return d
		}
	}
	return 2 * time.Minute
}

func loginCooldownRemaining(state xcli.State) time.Duration {
	raw, err := os.ReadFile(loginCooldownPath(state))
	if err != nil {
		return 0
	}
	sec, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		return 0
	}
	cooldown := loginCooldown()
	if cooldown <= 0 {
		return 0
	}
	elapsed := time.Since(time.Unix(sec, 0))
	if elapsed < 0 {
		elapsed = 0
	}
	if elapsed < cooldown {
		return cooldown - elapsed
	}
	return 0
}

func recordLoginAttempt(state xcli.State) error {
	if err := os.MkdirAll(state.Dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(loginCooldownPath(state), []byte(strconv.FormatInt(time.Now().Unix(), 10)), 0o600)
}

// loginInPane opens a visible browser pane, waits for X's auth_token cookie,
// imports the cookies into the daemon's browser and closes the pane. handled is
// false when the pane cannot be opened and the caller should fall back to a
// standalone Chrome window.
func loginInPane(
	ctx context.Context,
	out io.Writer,
	open func(context.Context, string) (loginPane, error),
	syncCookies func(context.Context, []browserpane.Cookie) (xcli.Status, error),
) (bool, error) {
	pane, err := open(ctx, xLoginURL)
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
	fmt.Fprintln(out, "已在当前工作区打开 X 登录面板，请在面板内完成登录（包括 2FA）。")
	fmt.Fprintln(out, "登录完成后会自动检测并同步会话；也可以随时按 Ctrl-C 关闭面板。")
	deadline := time.Now().Add(xLoginTimeout)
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
		if !hasPaneCookie(cookies, xAuthCookie) {
			continue
		}
		st, syncErr := syncCookies(ctx, cookies)
		if syncErr != nil {
			if ctx.Err() != nil {
				return true, nil
			}
			return true, fmt.Errorf("同步 X 登录状态到后台浏览器失败: %w", syncErr)
		}
		if st.ImportPending {
			fmt.Fprintln(out, "登录会话已导入，后台浏览器仍在加载，稍后会自动生效。")
			return true, nil
		}
		fmt.Fprintln(out, "已检测到 X 登录状态。")
		fmt.Fprintln(out, "登录会话已同步到后台浏览器。")
		return true, nil
	}
	return true, fmt.Errorf("等待 X 登录超时（10 分钟）；请重新运行 golder-x login")
}

func hasPaneCookie(cookies []browserpane.Cookie, name string) bool {
	for _, c := range cookies {
		if c.Name == name && c.Value != "" {
			return true
		}
	}
	return false
}

func browserCookiesFromPane(cookies []browserpane.Cookie) []xcli.BrowserCookie {
	converted := make([]xcli.BrowserCookie, 0, len(cookies))
	for _, c := range cookies {
		converted = append(converted, xcli.BrowserCookie{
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

func syncXCookies(ctx context.Context, state xcli.State, cookies []browserpane.Cookie) (xcli.Status, error) {
	var st xcli.Status
	if err := xcli.CallOnce(ctx, state, "import_cookies",
		map[string]any{"cookies": browserCookiesFromPane(cookies)}, &st); err != nil {
		return st, err
	}
	return st, nil
}

func chromeLogin(ctx context.Context, state xcli.State, out io.Writer) error {
	var opened xcli.Status
	if err := xcli.CallOnce(ctx, state, "login", nil, &opened); err != nil {
		return err
	}
	fmt.Fprintln(out, "浏览器已打开 X 登录页，请在弹出的 Chrome 窗口完成登录（包括 2FA）。")
	fmt.Fprintln(out, "登录完成后会自动检测；也可以随时按 Ctrl-C 停止等待。")
	deadline := time.Now().Add(xLoginTimeout)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(loginPollInterval):
		}
		var cur xcli.Status
		if err := xcli.CallOnce(ctx, state, "status", nil, &cur); err != nil {
			return err
		}
		if cur.LoggedIn {
			fmt.Fprintln(out, "已检测到 X 登录状态。")
			return nil
		}
	}
	return fmt.Errorf("等待 X 登录超时（10 分钟）；请重新运行 golder-x login")
}

func printPosts(out io.Writer, res xcli.HomeResult) {
	if len(res.Posts) == 0 {
		fmt.Fprintln(out, "no posts")
		return
	}
	for i, p := range res.Posts {
		when := ""
		if !p.CreatedAt.IsZero() {
			when = " · " + p.CreatedAt.Local().Format("2006-01-02 15:04")
		}
		who := p.Author
		if p.Handle != "" {
			who += " (@" + p.Handle + ")"
		}
		prefix := ""
		if p.Repost && p.RepostedBy != "" {
			prefix = "↻ @" + p.RepostedBy + " 转推 "
		}
		fmt.Fprintf(out, "%2d. %s%s%s\n", i+1, prefix, who, when)
		for _, line := range strings.Split(p.Text, "\n") {
			fmt.Fprintf(out, "    %s\n", line)
		}
		for _, md := range p.Media {
			fmt.Fprintf(out, "    [%s] %s\n", md.Type, md.URL)
		}
		fmt.Fprintf(out, "    %s  ♥%d ↻%d 💬%d\n", p.URL, p.Likes, p.Reposts, p.Replies)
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

func postText(ctx context.Context, state xcli.State, out io.Writer, text string, media []string) error {
	var conf xcli.Confirmation
	if err := xcli.CallOnce(ctx, state, "post",
		map[string]any{"text": text, "media": media}, &conf); err != nil {
		return err
	}
	fmt.Fprintf(out, "待确认发布：\n%s\n票据: %s\n", conf.Summary, conf.ID)
	var ok map[string]bool
	if err := xcli.CallOnce(ctx, state, "confirm",
		map[string]any{"id": conf.ID, "approve": true}, &ok); err != nil {
		return err
	}
	var posted xcli.Posted
	if err := xcli.CallOnce(ctx, state, "post",
		map[string]any{"text": text, "media": media, "confirm_id": conf.ID}, &posted); err != nil {
		return err
	}
	fmt.Fprintf(out, "已发布: %s\n", posted.URL)
	return nil
}

func replyText(ctx context.Context, state xcli.State, out io.Writer, targetURL, text string, media []string) error {
	var conf xcli.Confirmation
	if err := xcli.CallOnce(ctx, state, "reply",
		map[string]any{"url": targetURL, "text": text, "media": media}, &conf); err != nil {
		return err
	}
	fmt.Fprintf(out, "待确认评论：\n%s\n票据: %s\n", conf.Summary, conf.ID)
	var ok map[string]bool
	if err := xcli.CallOnce(ctx, state, "confirm",
		map[string]any{"id": conf.ID, "approve": true}, &ok); err != nil {
		return err
	}
	var posted xcli.Posted
	if err := xcli.CallOnce(ctx, state, "reply",
		map[string]any{"url": targetURL, "text": text, "media": media, "confirm_id": conf.ID}, &posted); err != nil {
		return err
	}
	fmt.Fprintf(out, "已评论: %s\n", posted.URL)
	return nil
}

func showPending(ctx context.Context, state xcli.State, out io.Writer) error {
	var pending []xcli.Confirmation
	if err := xcli.CallOnce(ctx, state, "confirmations", nil, &pending); err != nil {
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

func answerConfirm(ctx context.Context, state xcli.State, out io.Writer, id string, approve bool) error {
	var ok map[string]bool
	if err := xcli.CallOnce(ctx, state, "confirm",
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
	fmt.Fprintf(out, `[mcp.servers.x]
enabled = false
transport = "stdio"
command = %q
args = ["mcp"]
allowed_tools = ["x_status", "x_home", "x_post", "x_reply"]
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
	fmt.Fprintln(out, `golder-x -- terminal X home timeline viewer, controllable by Golder over MCP

  golder-x up            start the daemon, then open the TUI
  golder-x ui            attach to a running daemon
  golder-x login         log in to X in a workspace browser pane
  golder-x home          print the For You timeline
  golder-x open <url>    open one X post in the browser
  golder-x post <text> [-media a.jpg,b.mp4]  publish a post (confirmed in this CLI)
  golder-x reply <url> <text> [-media a.jpg,b.mp4]  reply to a post (confirmed in this CLI)
  golder-x pending       list pending confirmation tickets
  golder-x approve <id>  approve a ticket returned by MCP x_post/x_reply
  golder-x deny <id>     deny a ticket returned by MCP x_post/x_reply
  golder-x status        session and browser state
  golder-x stop          stop the daemon and its browser
  golder-x connect       register with Golder as mcp:x
  golder-x print-config  print a [mcp.servers.x] table
  golder-x mcp           run the stdio MCP server

The daemon runs headless Chrome with a dedicated profile under the state directory.
Run golder-x login once to open a disposable workspace browser pane (falling back
to a headed Chrome window when no pane is available), then golder-x up renders
the For You timeline from GraphQL responses captured while the real page scrolls.
TUI: r refresh, l login, enter opens the selected post, c replies, p posts, j/k move, q exits.`)
}
