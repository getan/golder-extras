// Command golder-bili is a terminal Bilibili viewer whose running instance can
// also be controlled by Golder over MCP.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"rsc.io/qr"

	"github.com/getan/golder-extras/internal/bapi"
	"github.com/getan/golder-extras/internal/bcli"
	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/qrtext"
)

var commands = map[string]bool{
	"up": true, "ui": true, "daemon": true, "login": true, "mcp": true,
	"status": true, "doctor": true, "stop": true, "connect": true, "print-config": true,
	"popular": true, "recommend": true, "search": true, "play": true,
	"pause": true, "resume": true, "seek": true, "volume": true, "halt": true,
	"post": true, "pending": true, "approve": true, "deny": true,
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "golder-bili:", err)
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
		fmt.Fprintln(out, "golder-bili "+bcli.Version)
		return nil
	case "help":
		usage(out)
		return nil
	}

	fs := flag.NewFlagSet("golder-bili "+command, flag.ContinueOnError)
	fs.SetOutput(errOut)
	stateDir := fs.String("state", "", "private state directory (default: ~/.local/state/golder-bilibili)")
	version := fs.Bool("version", false, "print the version")
	noTUI := fs.Bool("no-tui", false, "keep the line interface instead of the full-screen TUI")
	cookie := fs.String("cookie", "", "for login: paste a browser cookie instead of scanning")
	limit := fs.Int("limit", 0, "for popular/recommend/search: how many rows")
	page := fs.String("page", "", "for play: which part (number or title)")
	quality := fs.String("quality", "", "for play: video quality (360p|480p|720p|1080p)")
	media := fs.String("media", "", "for post: comma-separated image files to attach")
	dryRun := fs.Bool("dry-run", false, "for connect: print the commands instead of running them")
	if err := fs.Parse(reorderFlags(rest)); err != nil {
		return err
	}
	if *version {
		fmt.Fprintln(out, "golder-bili "+bcli.Version)
		return nil
	}
	statePath := *stateDir
	if statePath == "" && command != "connect" && command != "mcp" && command != "print-config" {
		if shared, ok, err := bcli.SharedStateDir(); err != nil {
			return err
		} else if ok {
			statePath = shared
		}
	}
	state, err := bcli.OpenState(statePath)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch command {
	case "login":
		return login(ctx, state, out, *cookie)
	case "daemon":
		logFile, err := os.OpenFile(state.Log, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		defer logFile.Close()
		logf := func(format string, a ...any) { fmt.Fprintf(logFile, format+"\n", a...) }
		fmt.Fprintln(out, "golder-bili daemon serving", state.Socket)
		runCtx, shutdown := context.WithCancel(ctx)
		defer shutdown()
		return bcli.Daemon{State: state, Shutdown: shutdown}.Run(runCtx, logf)
	case "mcp":
		return bcli.NewMCPServer(state).Run(ctx, &mcp.StdioTransport{})
	case "status":
		var st bcli.Status
		if err := bcli.CallOnce(ctx, state, "status", nil, &st); err != nil {
			return err
		}
		fmt.Fprintf(out, "logged_in=%v visitor=%v\n", st.LoggedIn, st.Visitor)
		if st.Unknown {
			fmt.Fprintln(out, "identity unknown: nav could not be read; the saved session is still on disk")
		}
		if st.Now != nil {
			fmt.Fprintf(out, "now: %s (%dp) %s\n", st.Now.Title, st.Now.Height, st.Now.Bvid)
		}
		if st.Playback != nil {
			fmt.Fprintf(out, "playback: %s %.0fs/%.0fs volume=%d\n",
				st.Playback.State, st.Playback.Position, st.Playback.Duration, st.Playback.Volume)
		}
		if st.PlayerError != "" {
			fmt.Fprintf(out, "player_error: %s\n", st.PlayerError)
		}
		return nil
	case "doctor":
		return doctor(ctx, state, out)
	case "popular":
		var got []bapi.Video
		if err := bcli.CallOnce(ctx, state, "popular", map[string]int{"count": *limit}, &got); err != nil {
			return err
		}
		printVideos(out, got)
		return nil
	case "recommend":
		var got []bapi.Video
		if err := bcli.CallOnce(ctx, state, "recommend", map[string]int{"count": *limit, "page": 1}, &got); err != nil {
			return err
		}
		printVideos(out, got)
		return nil
	case "search":
		kw := strings.TrimSpace(fs.Arg(0))
		if kw == "" {
			return fmt.Errorf("usage: golder-bili search <keyword>")
		}
		var got []bapi.Video
		if err := bcli.CallOnce(ctx, state, "search",
			map[string]any{"query": kw, "count": *limit}, &got); err != nil {
			return err
		}
		printVideos(out, got)
		return nil
	case "play":
		bvid := strings.TrimSpace(fs.Arg(0))
		if bvid == "" {
			return fmt.Errorf("usage: golder-bili play <bvid> [--page N] [--quality 720p]")
		}
		qn, err := bcli.ParseQuality(*quality)
		if err != nil {
			return err
		}
		params := map[string]any{"bvid": bvid, "page": *page}
		if qn > 0 {
			params["quality"] = qn
		}
		if bcli.ForegroundRequested() {
			// In-terminal renderer (GOLDER_BILI_VO=tct|kitty): the terminal
			// owns the frames, so this process runs mpv attached to the tty.
			var res bcli.Resolution
			if err := bcli.CallOnce(ctx, state, "resolve",
				params, &res); err != nil {
				return err
			}
			fmt.Fprintf(out, "playing: %s (%dp)\n", res.Now.Title, res.Now.Height)
			cmd, err := bcli.PlayCommand(res.Stream, bcli.TitleFor(res.Now))
			if err != nil {
				return err
			}
			cmd.Stdout, cmd.Stderr = out, errOut
			return cmd.Run()
		}
		// Background player: the daemon's mpv opens its own window, so this
		// returns at once and the pane stays usable.
		var res bcli.Resolution
		if err := bcli.CallOnce(ctx, state, "play",
			params, &res); err != nil {
			return err
		}
		fmt.Fprintf(out, "playing: %s (%dp)\n", res.Now.Title, res.Now.Height)
		return nil
	case "pause", "resume", "halt":
		method := command
		if command == "halt" {
			method = "stop"
		}
		var st bcli.Status
		if err := bcli.CallOnce(ctx, state, method, nil, &st); err != nil {
			return err
		}
		fmt.Fprintln(out, method)
		return nil
	case "seek":
		arg := strings.TrimSpace(fs.Arg(0))
		sec, err := strconv.ParseFloat(arg, 64)
		if err != nil {
			return fmt.Errorf("usage: golder-bili seek <seconds>")
		}
		var st bcli.Status
		if err := bcli.CallOnce(ctx, state, "seek", map[string]float64{"seconds": sec}, &st); err != nil {
			return err
		}
		fmt.Fprintf(out, "seek: %.0fs\n", sec)
		return nil
	case "volume":
		arg := strings.TrimSpace(fs.Arg(0))
		pct, err := strconv.Atoi(arg)
		if err != nil {
			return fmt.Errorf("usage: golder-bili volume <0-100>")
		}
		var st bcli.Status
		if err := bcli.CallOnce(ctx, state, "volume", map[string]int{"percent": pct}, &st); err != nil {
			return err
		}
		fmt.Fprintf(out, "volume: %d%%\n", pct)
		return nil
	case "post":
		text := strings.TrimSpace(strings.Join(fs.Args(), " "))
		mediaPaths := splitMedia(*media)
		if text == "" && len(mediaPaths) == 0 {
			return fmt.Errorf("usage: golder-bili post <text> [-media a.jpg,b.png]")
		}
		return postText(ctx, state, out, text, mediaPaths)
	case "pending":
		return showPending(ctx, state, out)
	case "approve", "deny":
		id := strings.TrimSpace(fs.Arg(0))
		if id == "" {
			return fmt.Errorf("usage: golder-bili %s <id>", command)
		}
		return answerConfirm(ctx, state, out, id, command == "approve")
	case "stop":
		return daemon.Stop(state)
	case "connect":
		return bcli.ConnectGolder(ctx, state, out, *dryRun)
	case "print-config":
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		fmt.Fprintf(out, `[mcp.servers.bilibili]
enabled = false
transport = "stdio"
command = %q
args = ["mcp"]
allowed_tools = ["bili_status", "bili_popular", "bili_search", "bili_info", "bili_post",
  "bili_play", "bili_pause", "bili_resume", "bili_stop", "bili_seek", "bili_set_volume"]
call_timeout = "180s"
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
		return bcli.RunInteractive(ctx, state, os.Stdin, out, *noTUI)
	case "ui":
		return bcli.RunInteractive(ctx, state, os.Stdin, out, *noTUI)
	default:
		return fmt.Errorf("unknown command %q: use up, ui, daemon, login, mcp, status, doctor, popular, recommend, search, play, pause, resume, seek, volume, halt, post, pending, approve, deny, stop, connect, print-config, version or help", command)
	}
}

// doctor explains why a play did or did not show a picture: the playback path
// the UI chose, whether mpv is installed, what the daemon answers, and the
// last play failure.
func doctor(ctx context.Context, state bcli.State, out io.Writer) error {
	fmt.Fprintf(out, "version=%s\n", bcli.Version)
	fmt.Fprintf(out, "state=%s\n", state.Dir)
	fmt.Fprintf(out, "mode=%s (GOLDER_BILI_VO=%q)\n", bcli.PlaybackMode(), os.Getenv("GOLDER_BILI_VO"))
	if p, err := exec.LookPath("mpv"); err != nil {
		fmt.Fprintf(out, "mpv=NOT FOUND: %v\n", err)
	} else {
		fmt.Fprintf(out, "mpv=%s\n", p)
		vctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		if b, err := exec.CommandContext(vctx, p, "--version").Output(); err != nil {
			fmt.Fprintf(out, "mpv_version=ERROR: %v\n", err)
		} else {
			line, _, _ := strings.Cut(string(b), "\n")
			fmt.Fprintf(out, "mpv_version=%s\n", strings.TrimSpace(line))
		}
		cancel()
	}
	for _, k := range []string{"DISPLAY", "WAYLAND_DISPLAY", "TERM_PROGRAM", "TERM"} {
		fmt.Fprintf(out, "%s=%q\n", k, os.Getenv(k))
	}
	var ver string
	if err := bcli.CallOnce(ctx, state, "version", nil, &ver); err != nil {
		fmt.Fprintf(out, "daemon=unreachable: %v\n", err)
	} else {
		fmt.Fprintf(out, "daemon_version=%s\n", ver)
	}
	var st bcli.Status
	if err := bcli.CallOnce(ctx, state, "status", nil, &st); err != nil {
		printDaemonLog(state, out)
		return nil
	}
	if st.Now != nil {
		fmt.Fprintf(out, "now=%s (%s)\n", st.Now.Title, st.Now.Bvid)
	}
	if st.Playback != nil {
		fmt.Fprintf(out, "playback=%s %.0fs/%.0fs volume=%d\n",
			st.Playback.State, st.Playback.Position, st.Playback.Duration, st.Playback.Volume)
	}
	if st.PlayerError != "" {
		fmt.Fprintf(out, "last_play_error=%s\n", st.PlayerError)
	}
	printDaemonLog(state, out)
	return nil
}

// printDaemonLog shows the tail of the daemon log: it is where play failures
// land when the daemon itself is gone (q stops it on exit).
func printDaemonLog(state bcli.State, out io.Writer) {
	b, err := os.ReadFile(state.Log)
	if err != nil {
		fmt.Fprintf(out, "daemon_log=unreadable: %v\n", err)
		return
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > 20 {
		lines = lines[len(lines)-20:]
	}
	fmt.Fprintln(out, "daemon_log_tail:")
	for _, l := range lines {
		if len(l) > 240 {
			l = l[:240] + "…"
		}
		fmt.Fprintf(out, "  %s\n", l)
	}
}

// login draws the QR and polls until the phone confirms, then verifies the
// identity before saying anything about success.
func login(ctx context.Context, state bcli.State, out io.Writer, paste string) error {
	if paste != "" {
		return saveSession(ctx, state, paste, out)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// The daemon owns the jar; login hands the cookie to it so the running
	// client picks the session up without a restart.
	started, err := daemon.EnsureRunning(ctx, state, exe, stateArgs(state.Dir)...)
	if err != nil {
		return err
	}
	if started {
		fmt.Fprintln(out, "daemon started")
	}
	// The QR endpoints need a client, not the daemon's session: the code is
	// drawn here and the resulting cookie is sent to the daemon.
	c := bapi.New(state.Dir)
	if err := c.Load(ctx); err != nil {
		return err
	}
	// A login is bound to the visitor identity it was issued to (buvid3 and
	// the fingerprint the site set for this jar). Pin those before the code is
	// drawn, so the scanned session belongs to the same jar that will use it.
	if !c.HasVisitor() {
		if err := c.BootstrapVisitor(ctx); err != nil {
			return err
		}
	}
	q := c.NewQRLogin()
	key, payload, err := q.Generate(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "哔哩哔哩登录：用 B 站 App 扫码，并在手机上确认。")
	fmt.Fprintln(out)
	if err := qrtext.Write(out, payload, qr.L); err != nil {
		return err
	}
	fmt.Fprintf(out, "\n（也可用手机打开 %s）\n\n", payload)

	deadline := time.NewTimer(3 * time.Minute)
	defer deadline.Stop()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	last := bapi.QRState(-1)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-deadline.C:
			return fmt.Errorf("二维码已过期，请重新运行 login")
		case <-ticker.C:
		}
		st, err := q.Poll(ctx, key)
		if err != nil {
			return err
		}
		if st != last {
			fmt.Fprintln(out, st.String())
			last = st
		}
		if st == bapi.QRExpired {
			return fmt.Errorf("二维码已过期，请重新运行 login")
		}
		if st == bapi.QRConfirmed {
			// Persist first. The cookie is the credential; losing it because the
			// daemon handoff failed would force another scan for no reason.
			if err := c.Save(); err != nil {
				return fmt.Errorf("save the session: %w", err)
			}
			return saveSession(ctx, state, c.CookieString(), out)
		}
	}
}

// saveSession hands the cookie to the daemon and reports the verified identity.
func saveSession(ctx context.Context, state bcli.State, cookie string, out io.Writer) error {
	var st bcli.Status
	if err := bcli.CallOnce(ctx, state, "set_cookie", map[string]string{"cookie": cookie}, &st); err != nil {
		return fmt.Errorf("the session was saved to %s, but the daemon did not accept it yet: %w", state.Session, err)
	}
	if !st.LoggedIn {
		return fmt.Errorf("the session was saved to %s but the daemon still sees a visitor; "+
			"restart it with `golder-bilibili restart`", state.Session)
	}
	fmt.Fprintf(out, "signed in as %s (%d)\n", st.Name, st.Mid)
	return nil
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

func postText(ctx context.Context, state bcli.State, out io.Writer, text string, media []string) error {
	var conf bcli.Confirmation
	if err := bcli.CallOnce(ctx, state, "post",
		map[string]any{"text": text, "media": media}, &conf); err != nil {
		return err
	}
	fmt.Fprintf(out, "待确认发布：\n%s\n票据: %s\n", conf.Summary, conf.ID)
	var ok map[string]bool
	if err := bcli.CallOnce(ctx, state, "confirm",
		map[string]any{"id": conf.ID, "approve": true}, &ok); err != nil {
		return err
	}
	var posted bapi.DynamicPost
	if err := bcli.CallOnce(ctx, state, "post",
		map[string]any{"text": text, "media": media, "confirm_id": conf.ID}, &posted); err != nil {
		return err
	}
	fmt.Fprintf(out, "已发布动态: %s\n", posted.URL)
	return nil
}

func showPending(ctx context.Context, state bcli.State, out io.Writer) error {
	var pending []bcli.Confirmation
	if err := bcli.CallOnce(ctx, state, "confirmations", nil, &pending); err != nil {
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

func answerConfirm(ctx context.Context, state bcli.State, out io.Writer, id string, approve bool) error {
	var ok map[string]bool
	if err := bcli.CallOnce(ctx, state, "confirm",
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

func printVideos(out io.Writer, got []bapi.Video) {
	for _, v := range got {
		fmt.Fprintf(out, "%s  %-8s %-14s %s\n", v.ID, bapi.FormatDuration(v.Duration),
			clip(v.Owner, 14), bapi.CleanText(v.Title))
	}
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

// reorderFlags moves flags ahead of positional arguments.
//
// Go's flag package stops at the first non-flag token, so
// `search 原神 --state X` silently ignored --state and dialed the default
// socket. Splitting the tokens ourselves keeps both orders working, which is
// what a person typing a command expects.
func reorderFlags(args []string) []string {
	boolFlags := map[string]bool{
		"-version": true, "--version": true,
		"-no-tui": true, "--no-tui": true,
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
		// A value-taking flag owns the next token.
		if i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	return append(flags, positional...)
}

func usage(out io.Writer) {
	fmt.Fprintln(out, `golder-bili -- terminal Bilibili viewer, controllable by Golder over MCP

  golder-bili up            start the daemon, then open the UI
  golder-bili ui            attach to a running daemon
  golder-bili login         scan a QR code with the Bilibili app
  golder-bili login -cookie paste a browser cookie instead
  golder-bili popular       print 综合热门
  golder-bili recommend     print the home recommendation feed
  golder-bili search <kw>   search videos
  golder-bili play <bvid>   resolve and play one video
  golder-bili pause|resume  control the background player
  golder-bili seek <sec>    move to a position in the video
  golder-bili volume <0-100> set the player volume
  golder-bili halt          stop playback (the daemon stays up)
  golder-bili post <text> [-media a.jpg,b.png]  publish a 动态 (confirmed in this CLI)
  golder-bili pending       list pending confirmation tickets
  golder-bili approve <id>  approve a ticket returned by MCP bili_post
  golder-bili deny <id>     deny a ticket returned by MCP bili_post
  golder-bili status        session and playback state
  golder-bili doctor        diagnose playback (mode, mpv, daemon version)
  golder-bili stop          stop the daemon
  golder-bili connect       register with Golder as mcp:bilibili
  golder-bili print-config  print a [mcp.servers.bilibili] table

Playback runs in the daemon's mpv window (its own gpu output), so the pane
that launched it stays usable: press Enter on another row to switch videos.
Set GOLDER_BILI_VO=tct or kitty to watch inside the terminal instead; with
that set, Enter never opens a window (the UI header shows 内嵌 tct/kitty).
A visitor session plays 480P; logging in raises the ceiling to what the
account allows.`)
}
