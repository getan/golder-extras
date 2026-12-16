// Command golder-netease is a terminal NetEase Cloud Music player whose running
// instance can also be controlled by Golder over MCP.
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

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/getan/golder-extras/internal/api"
	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/necli"
	"github.com/getan/golder-extras/internal/player"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "golder-netease:", err)
		os.Exit(1)
	}
}

var commands = map[string]bool{
	"up": true, "ui": true, "daemon": true, "login": true, "mcp": true,
	"status": true, "stop": true, "print-config": true, "connect": true,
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
		fmt.Fprintln(out, "golder-netease "+necli.Version)
		return nil
	case "help":
		usage(out)
		return nil
	}

	fs := flag.NewFlagSet("golder-netease "+command, flag.ContinueOnError)
	fs.SetOutput(errOut)
	stateDir := fs.String("state", "", "private state directory (default: ~/.local/state/golder-netease)")
	version := fs.Bool("version", false, "print the version")
	fromCookie := fs.Bool("cookie", false, "log in with a pasted browser cookie instead of a QR code")
	noTUI := fs.Bool("no-tui", false, "keep the line interface instead of the full-screen TUI")
	dryRun := fs.Bool("dry-run", false, "for connect: print the commands instead of running them")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if *version {
		fmt.Fprintln(out, "golder-netease "+necli.Version)
		return nil
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	statePath := *stateDir
	if statePath == "" && command != "connect" && command != "mcp" && command != "print-config" {
		if shared, ok, err := necli.SharedStateDir(); err != nil {
			return err
		} else if ok {
			statePath = shared
		}
	}
	state, err := necli.OpenState(statePath)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch command {
	case "login":
		return necli.LoginCommand(ctx, state, out, *fromCookie)
	case "daemon":
		logFile, err := os.OpenFile(state.Log, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		defer logFile.Close()
		logf := func(format string, a ...any) { fmt.Fprintf(logFile, format+"\n", a...) }
		fmt.Fprintln(out, "golder-netease daemon serving", state.Socket)
		runCtx, shutdown := context.WithCancel(ctx)
		defer shutdown()
		return necli.Daemon{
			State:    state,
			API:      api.New(state.Dir),
			Queue:    necli.NewQueue(),
			Shutdown: shutdown,
		}.Run(runCtx, logf)
	case "mcp":
		return necli.NewMCPServer(state).Run(ctx, &mcp.StdioTransport{})
	case "status":
		var st necli.Status
		if err := necli.CallOnce(ctx, state, "status", nil, &st); err != nil {
			return err
		}
		fmt.Fprintf(out, "backend=%s state=%s position=%.1fs logged_in=%v queue=%d\n",
			st.Backend, st.State, st.Position, st.Account.LoggedIn, st.Queue)
		return nil
	case "stop":
		return daemon.Stop(state)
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
		return necli.RunInteractive(ctx, state, os.Stdin, out, *noTUI)
	case "print-config":
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		fmt.Fprintf(out, `[mcp.servers.netease]
enabled = false
transport = "stdio"
command = %s
args = ["mcp"]
allowed_tools = [
  "netease_status", "netease_search", "netease_liked", "netease_roam",
  "netease_lyrics", "netease_like_state", "netease_playlists",
  "netease_playlist", "netease_play", "netease_pause", "netease_resume",
  "netease_stop", "netease_next", "netease_previous", "netease_seek",
  "netease_set_volume", "netease_queue", "netease_repeat", "netease_like",
]
call_timeout = "60s"
network = false
state_dir = true
`, strconv.Quote(exe))
		return nil
	case "ui":
		return necli.RunInteractive(ctx, state, os.Stdin, out, *noTUI)
	case "connect":
		return necli.ConnectGolder(ctx, state, out, *dryRun)
	default:
		return fmt.Errorf("unknown command %q: use up, ui, daemon, login, mcp, status, stop, connect, print-config, version or help", command)
	}
}

// stateArgs forwards a non-default state directory to the background daemon,
// so `--state X up` and a later `--state X stop` address the same instance.
func stateArgs(dir string) []string {
	if dir == "" {
		return nil
	}
	return []string{"--state", dir}
}

func usage(out io.Writer) {
	fmt.Fprintln(out, `golder-netease -- terminal NetEase Cloud Music player, controllable by Golder over MCP

  golder-netease up           start the daemon in the background, then open the UI
  golder-netease ui           attach the terminal UI to the running daemon
  golder-netease daemon       run the daemon in the foreground
  golder-netease login        sign in by scanning a QR code
  golder-netease login -cookie  sign in with a pasted browser cookie
  golder-netease mcp          MCP stdio adapter for Golder
  golder-netease connect      register this binary with Golder and enable it
  golder-netease status       print player and login state
  golder-netease stop         stop the daemon
  golder-netease print-config print a Golder [mcp.servers.netease] table

up and ui open a full-screen TUI in a real terminal. Four tabs: 1 喜欢
(liked, loaded at startup), 2 漫游 (personal FM, r for a new batch),
3 搜索, 4 队列. j/k or arrows move, enter or a click plays a row, space
pauses, n/p switch tracks, / searches, tab cycles tabs, l or the heart
toggles the like on the playing track in one action. q quits and
stops playback. While playing, the previous/current/next lyric line shows
under the header. Piped input and --no-tui keep the line interface.

Playback uses mpv when it is installed (pause, seek, track-end events) and
falls back to the system player otherwise (play and stop only).`)
	_ = filepath.Join
	_ = player.Which
}
