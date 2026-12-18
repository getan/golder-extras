// Command golder-feishu is a terminal Feishu web messenger viewer whose running
// instance can also be controlled by Golder over MCP.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/getan/golder-extras/internal/browserpane"
	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/feishucli"
)

var commands = map[string]bool{
	"up": true, "ui": true, "daemon": true, "login": true, "mcp": true,
	"status": true, "chats": true, "messages": true, "send": true,
	"pending": true, "approve": true, "deny": true, "dump": true, "stop": true,
	"connect": true, "print-config": true,
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "golder-feishu:", err)
		os.Exit(1)
	}
}

func run(args []string, out, errOut io.Writer) error {
	if len(args) > 0 && args[0] == "__image-preview" {
		if len(args) != 2 {
			return fmt.Errorf("usage: golder-feishu __image-preview <png>")
		}
		return feishucli.PreviewImageFile(args[1], os.Stdin, out)
	}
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
		fmt.Fprintln(out, "golder-feishu "+feishucli.Version)
		return nil
	case "help":
		usage(out)
		return nil
	}

	fs := flag.NewFlagSet("golder-feishu "+command, flag.ContinueOnError)
	fs.SetOutput(errOut)
	stateDir := fs.String("state", "", "private state directory (default: ~/.local/state/golder-feishu)")
	version := fs.Bool("version", false, "print the version")
	chat := fs.Int("chat", 0, "for messages/send: conversation index from `chats`")
	chatName := fs.String("name", "", "for messages/send: conversation name")
	chatID := fs.String("chat-id", "", "for messages/send: stable conversation id from chats/MCP")
	messagesLimit := fs.Int("limit", 0, "for messages: maximum number of messages to return (default 200, max 1000)")
	outPath := fs.String("out", "", "for dump: where to save the page HTML")
	urlFlag := fs.String("url", "", "for login: Feishu tenant messenger URL (saved to the state directory)")
	dryRun := fs.Bool("dry-run", false, "for connect: print the commands instead of running them")
	if err := fs.Parse(reorderFlags(rest)); err != nil {
		return err
	}
	if *version {
		fmt.Fprintln(out, "golder-feishu "+feishucli.Version)
		return nil
	}
	if command == "print-config" {
		return printConfig(out)
	}

	statePath := *stateDir
	if statePath == "" && command != "connect" {
		if shared, ok, err := feishucli.SharedStateDir(); err != nil {
			return err
		} else if ok {
			statePath = shared
		}
	}
	state, err := feishucli.OpenState(statePath)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch command {
	case "login":
		return login(ctx, state, out, *urlFlag)
	case "daemon":
		logFile, err := os.OpenFile(state.Log, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		defer logFile.Close()
		logf := func(format string, a ...any) { fmt.Fprintf(logFile, format+"\n", a...) }
		fmt.Fprintln(out, "golder-feishu daemon serving", state.Socket)
		runCtx, shutdown := context.WithCancel(ctx)
		defer shutdown()
		return feishucli.Daemon{State: state, Shutdown: shutdown}.Run(runCtx, logf)
	case "mcp":
		return feishucli.NewMCPServer(state).Run(ctx, &mcp.StdioTransport{})
	case "status":
		var st feishucli.Status
		if err := feishucli.CallOnce(ctx, state, "status", nil, &st); err != nil {
			return err
		}
		fmt.Fprintf(out, "logged_in=%v browser=%v\n", st.LoggedIn, st.Browser)
		if st.Message != "" {
			fmt.Fprintf(out, "message=%s\n", st.Message)
		}
		if st.BrowserErr != "" {
			fmt.Fprintf(out, "browser_error=%s\n", st.BrowserErr)
		}
		if st.URL != "" {
			fmt.Fprintf(out, "url=%s\n", st.URL)
		}
		if st.Profile != "" {
			fmt.Fprintf(out, "profile=%s\n", st.Profile)
		}
		if st.ChatCount > 0 {
			fmt.Fprintf(out, "last_chats=%d\n", st.ChatCount)
		}
		return nil
	case "chats":
		var res feishucli.ChatListResult
		if err := feishucli.CallOnce(ctx, state, "chats", nil, &res); err != nil {
			return err
		}
		if len(res.Chats) == 0 {
			fmt.Fprintln(out, "no chats")
			return nil
		}
		for _, c := range res.Chats {
			unread := ""
			if c.Unread > 0 {
				unread = fmt.Sprintf(" [%d]", c.Unread)
			}
			fmt.Fprintf(out, "%3d. %s%s  %s\n", c.Index, c.Name, unread, c.Preview)
		}
		return nil
	case "messages":
		idx := *chat
		if arg := strings.TrimSpace(fs.Arg(0)); arg != "" && *chat == 0 {
			fmt.Sscanf(arg, "%d", &idx)
		}
		params := cliChatParams(idx, *chatName, *chatID)
		if *messagesLimit != 0 {
			if *messagesLimit < 0 {
				return fmt.Errorf("limit must be >= 0")
			}
			params["limit"] = *messagesLimit
		}
		var res feishucli.MessagesResult
		if err := feishucli.CallOnce(ctx, state, "messages", params, &res); err != nil {
			return err
		}
		fmt.Fprintf(out, "== %s (#%d) · %d messages ==\n", res.Chat, res.ChatIndex, len(res.Messages))
		for _, m := range res.Messages {
			who := m.Sender
			if who == "" {
				who = "?"
			}
			when := ""
			if m.Time != "" {
				when = " [" + m.Time + "]"
			}
			line := m.Text
			for i := range m.Images {
				if line != "" {
					line += " "
				}
				if len(m.Images) == 1 {
					line += "[图片]"
				} else {
					line += fmt.Sprintf("[图片 %d/%d]", i+1, len(m.Images))
				}
			}
			fmt.Fprintf(out, "%s%s: %s\n", who, when, line)
		}
		return nil
	case "send":
		text := strings.TrimSpace(strings.Join(fs.Args(), " "))
		if text == "" {
			return fmt.Errorf("usage: golder-feishu send [-chat N | -name NAME | -chat-id ID] <text>")
		}
		return sendMessage(ctx, state, out, *chat, *chatName, *chatID, text)
	case "pending":
		return showPending(ctx, state, out)
	case "approve", "deny":
		id := strings.TrimSpace(fs.Arg(0))
		if id == "" {
			return fmt.Errorf("usage: golder-feishu %s <id>", command)
		}
		return answerConfirm(ctx, state, out, id, command == "approve")
	case "dump":
		var res map[string]string
		if err := feishucli.CallOnce(ctx, state, "dump",
			map[string]string{"path": *outPath}, &res); err != nil {
			return err
		}
		fmt.Fprintln(out, "saved", res["path"])
		return nil
	case "stop":
		return daemon.Stop(state)
	case "connect":
		return feishucli.ConnectGolder(ctx, state, out, *dryRun)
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
		return feishucli.RunTUI(ctx, state)
	case "ui":
		return feishucli.RunTUI(ctx, state)
	default:
		return fmt.Errorf("unknown command %q: use up, ui, daemon, login, mcp, status, chats, messages, send, pending, approve, deny, dump, stop, connect, print-config, version or help", command)
	}
}

var (
	loginPollInterval  = 2 * time.Second
	feishuLoginTimeout = 10 * time.Minute
)

// loginPane is the subset of a browserpane.Session used by interactive login.
type loginPane interface {
	Eval(ctx context.Context, script string) (json.RawMessage, error)
	Cookies(ctx context.Context) ([]browserpane.Cookie, error)
	Close(ctx context.Context) error
}

func login(ctx context.Context, state feishucli.State, out io.Writer, rawURL string) error {
	if rawURL = strings.TrimSpace(rawURL); rawURL != "" {
		if err := feishucli.SaveMessengerURL(state, rawURL); err != nil {
			return err
		}
		fmt.Fprintln(out, "messenger URL saved to the state directory")
	}
	messengerURL := feishucli.MessengerURL(state)
	if messengerURL == "" {
		return fmt.Errorf("no messenger URL configured: run `golder-feishu login -url https://<tenant>.feishu.cn/next/messenger/` or set GOLDER_FEISHU_URL")
	}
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
	var st feishucli.Status
	if err := feishucli.CallOnce(ctx, state, "status", nil, &st); err != nil {
		return err
	}
	if st.LoggedIn {
		fmt.Fprintln(out, "已登录飞书。")
		return nil
	}
	if browserpane.Available() {
		handled, err := loginInPane(ctx, out, messengerURL,
			func(ctx context.Context, url string) (loginPane, error) {
				sess, err := browserpane.Open(ctx, browserpane.Options{URL: url, Name: "feishu-login"})
				if err != nil {
					return nil, err
				}
				return sess, nil
			},
			func(ctx context.Context, cookies []browserpane.Cookie) (feishucli.Status, error) {
				return syncFeishuCookies(ctx, state, cookies)
			})
		if handled {
			return err
		}
	}
	return chromeLogin(ctx, state, out)
}

// loginInPane opens a visible browser pane, waits for the messenger login to
// complete, exchanges the pane cookies for a session in the daemon's browser
// and closes the pane. handled is false when the pane could not be opened and
// the caller should fall back to the daemon's standalone Chrome window.
func loginInPane(
	ctx context.Context,
	out io.Writer,
	messengerURL string,
	open func(context.Context, string) (loginPane, error),
	syncCookies func(context.Context, []browserpane.Cookie) (feishucli.Status, error),
) (bool, error) {
	pane, err := open(ctx, messengerURL)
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
	fmt.Fprintln(out, "已在当前工作区打开飞书登录面板，请在面板内完成登录（扫码或账号密码）。")
	fmt.Fprintln(out, "登录完成后会自动检测并同步会话；也可以随时按 Ctrl-C 关闭面板。")
	deadline := time.Now().Add(feishuLoginTimeout)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return true, nil
		case <-time.After(loginPollInterval):
		}
		if !time.Now().Before(deadline) {
			break
		}
		logged, evalErr := feishucli.PaneLoggedIn(ctx, pane.Eval)
		if evalErr != nil {
			if ctx.Err() != nil {
				return true, nil
			}
			continue
		}
		if !logged {
			continue
		}
		cookies, cookiesErr := pane.Cookies(ctx)
		if cookiesErr != nil {
			if ctx.Err() != nil {
				return true, nil
			}
			return true, fmt.Errorf("读取浏览器面板登录 cookie 失败: %w", cookiesErr)
		}
		if len(cookies) == 0 {
			continue
		}
		st, syncErr := syncCookies(ctx, cookies)
		if syncErr != nil {
			if ctx.Err() != nil {
				return true, nil
			}
			return true, fmt.Errorf("同步飞书登录状态到后台浏览器失败: %w", syncErr)
		}
		if st.ImportPending {
			fmt.Fprintln(out, "登录会话已导入，后台浏览器仍在加载，稍后会自动生效。")
			return true, nil
		}
		fmt.Fprintln(out, "已检测到飞书登录状态。")
		fmt.Fprintln(out, "登录会话已同步到后台浏览器。")
		return true, nil
	}
	return true, fmt.Errorf("等待飞书登录超时（10 分钟）；请重新运行 golder-feishu login")
}

func syncFeishuCookies(ctx context.Context, state feishucli.State, cookies []browserpane.Cookie) (feishucli.Status, error) {
	converted := make([]feishucli.BrowserCookie, 0, len(cookies))
	for _, c := range cookies {
		converted = append(converted, feishucli.BrowserCookie{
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
	var st feishucli.Status
	if err := feishucli.CallOnce(ctx, state, "import_cookies", map[string]any{"cookies": converted}, &st); err != nil {
		return st, err
	}
	return st, nil
}

func chromeLogin(ctx context.Context, state feishucli.State, out io.Writer) error {
	var opened feishucli.Status
	if err := feishucli.CallOnce(ctx, state, "login", nil, &opened); err != nil {
		return err
	}
	fmt.Fprintln(out, "浏览器已打开飞书登录页，请在弹出的 Chrome 窗口完成登录（扫码或账号密码）。")
	fmt.Fprintln(out, "登录完成后会自动检测；也可以随时按 Ctrl-C 停止等待。")
	deadline := time.Now().Add(feishuLoginTimeout)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(loginPollInterval):
		}
		var cur feishucli.Status
		if err := feishucli.CallOnce(ctx, state, "status", nil, &cur); err != nil {
			return err
		}
		if cur.LoggedIn {
			fmt.Fprintln(out, "已检测到飞书登录状态。")
			return nil
		}
	}
	return fmt.Errorf("等待飞书登录超时（10 分钟）；请重新运行 golder-feishu login")
}

func cliChatParams(chatIndex int, chatName, chatID string) map[string]any {
	params := map[string]any{"chat_index": chatIndex}
	if v := strings.TrimSpace(chatName); v != "" {
		params["name"] = v
	}
	if v := strings.TrimSpace(chatID); v != "" {
		params["chat_id"] = v
	}
	return params
}

func sendMessage(ctx context.Context, state feishucli.State, out io.Writer, chatIndex int, chatName, chatID, text string) error {
	target := cliChatParams(chatIndex, chatName, chatID)
	first := make(map[string]any, len(target)+1)
	for k, v := range target {
		first[k] = v
	}
	first["text"] = text
	var conf feishucli.Confirmation
	if err := feishucli.CallOnce(ctx, state, "send", first, &conf); err != nil {
		return err
	}
	fmt.Fprintf(out, "待确认发送：\n%s\n票据: %s\n", conf.Summary, conf.ID)
	var ok map[string]bool
	if err := feishucli.CallOnce(ctx, state, "confirm",
		map[string]any{"id": conf.ID, "approve": true}, &ok); err != nil {
		return err
	}
	second := make(map[string]any, len(target)+2)
	for k, v := range target {
		second[k] = v
	}
	second["text"] = text
	second["confirm_id"] = conf.ID
	var sent feishucli.Sent
	if err := feishucli.CallOnce(ctx, state, "send", second, &sent); err != nil {
		return err
	}
	name := sent.Chat
	if name == "" {
		name = strings.TrimSpace(chatName)
	}
	if name == "" {
		if id := strings.TrimSpace(chatID); id != "" {
			name = "id " + id
		} else {
			name = fmt.Sprintf("#%d", sent.ChatIndex)
		}
	}
	fmt.Fprintf(out, "已发送到会话 %s\n", name)
	return nil
}

func showPending(ctx context.Context, state feishucli.State, out io.Writer) error {
	var pending []feishucli.Confirmation
	if err := feishucli.CallOnce(ctx, state, "confirmations", nil, &pending); err != nil {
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

func answerConfirm(ctx context.Context, state feishucli.State, out io.Writer, id string, approve bool) error {
	var ok map[string]bool
	if err := feishucli.CallOnce(ctx, state, "confirm",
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

func stateArgs(dir string) []string {
	if dir == "" {
		return nil
	}
	return []string{"--state", dir}
}

func printConfig(out io.Writer) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	fmt.Fprintf(out, `[mcp.servers.feishu]
enabled = false
transport = "stdio"
command = %q
args = ["mcp"]
allowed_tools = ["feishu_status", "feishu_chats", "feishu_messages", "feishu_send"]
call_timeout = "120s"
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
	fmt.Fprintln(out, `golder-feishu -- terminal Feishu web messenger viewer, controllable by Golder over MCP

  golder-feishu up          start the daemon, then open the TUI
  golder-feishu ui          attach to a running daemon
  golder-feishu login [-url <tenant-url>]  open a browser pane (or Chrome) to log in to Feishu web
  golder-feishu chats       list the visible conversations
  golder-feishu messages [-chat N | -name NAME | -chat-id ID] [-limit N]  print one conversation's messages (loads scrollback history)
  golder-feishu send [-chat N | -name NAME | -chat-id ID] <text>  send a message (confirmed in this CLI)
  golder-feishu pending     list pending confirmation tickets
  golder-feishu approve <id>  approve a ticket returned by MCP feishu_send
  golder-feishu deny <id>   deny a ticket returned by MCP feishu_send
  golder-feishu dump [-out path]  save the current page HTML for selector tuning
  golder-feishu status      session and browser state
  golder-feishu stop        stop the daemon and its browser
  golder-feishu connect     register with Golder as mcp:feishu
  golder-feishu print-config  print a [mcp.servers.feishu] table
  golder-feishu mcp         run the stdio MCP server

The daemon normally runs headless Chrome with a dedicated profile under the
state directory. 'golder-feishu login' opens a workspace browser pane for
signing in (falling back to a visible Chrome window when no pane is available).
The tenant messenger URL is never hard-coded: pass it once with
'golder-feishu login -url https://<tenant>.feishu.cn/next/messenger/' (saved
0600 in the state directory) or set GOLDER_FEISHU_URL.
GOLDER_FEISHU_CHROME overrides the browser binary. TUI: j/k conversations,
/ search, enter open, i input (always-visible composer), r refresh, l login, q exits.
Mouse: click conversations or the input box; wheel scrolls chats/messages.`)
}
