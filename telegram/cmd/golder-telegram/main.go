// Command golder-telegram is a terminal Telegram client whose running instance
// can also be controlled by Golder over MCP.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/getan/golder-extras/telegram/internal/tgcli"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "golder-telegram:", err)
		os.Exit(1)
	}
}

var commands = map[string]bool{
	"up": true, "ui": true, "daemon": true, "login": true, "mcp": true,
	"status": true, "stop": true, "print-config": true,
}

func run(args []string, out, errOut io.Writer) error {
	// The subcommand may appear before or after global flags: `--state X stop`
	// and `stop --state X` mean the same thing.
	command, rest, picked := "ui", make([]string, 0, len(args)), false
	for i, a := range args {
		if !picked && commands[a] && !strings.HasPrefix(a, "-") {
			command, picked = a, true
			continue
		}
		if !picked && i > 0 && commands[a] {
			return fmt.Errorf("unexpected arguments: %s", strings.Join(args, " "))
		}
		rest = append(rest, a)
	}
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") && (rest[0] == "version" || rest[0] == "help") {
		command = rest[0]
		rest = rest[1:]
	}
	switch command {
	case "version":
		fmt.Fprintln(out, "golder-telegram "+tgcli.Version)
		return nil
	case "help":
		usage(out)
		return nil
	}
	fs := flag.NewFlagSet("golder-telegram "+command, flag.ContinueOnError)
	fs.SetOutput(errOut)
	stateDir := fs.String("state", "", "private state directory (default: ~/.local/state/golder-telegram)")
	version := fs.Bool("version", false, "print the version")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if *version {
		fmt.Fprintln(out, "golder-telegram "+tgcli.Version)
		return nil
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	state, err := tgcli.OpenState(*stateDir)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch command {
	case "daemon":
		id, hash, err := credentials()
		if err != nil {
			return err
		}
		logFile, err := tgcli.OpenDaemonLog(state)
		if err != nil {
			return err
		}
		defer logFile.Close()
		logf := func(format string, a ...any) { fmt.Fprintf(logFile, format+"\n", a...) }
		fmt.Fprintln(out, "golder-telegram daemon serving", state.Socket)
		return tgcli.Daemon{State: state, AppID: id, AppHash: hash}.Run(ctx, logf)
	case "login":
		return tgcli.LoginCommand(ctx, state, out)
	case "mcp":
		return tgcli.NewMCPServer(state).Run(ctx, &mcp.StdioTransport{})
	case "status":
		var st tgcli.Status
		if err := tgcli.CallOnce(ctx, state, "status", nil, &st); err != nil {
			return err
		}
		fmt.Fprintf(out, "authorized=%t user=%s username=%s\n", st.Authorized, st.UserName, st.Username)
		return nil
	case "print-config":
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		fmt.Fprintf(out, `[mcp.servers.telegram]
enabled = false
transport = "stdio"
command = %s
args = ["mcp"]
allowed_tools = ["telegram_status", "telegram_list_chats", "telegram_read", "telegram_send"]
call_timeout = "60s"
network = false
state_dir = true
`, strconv.Quote(exe))
		return nil
	case "up":
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if _, err := tgcli.EnsureRunning(ctx, state, exe); err != nil {
			return err
		}
		return tgcli.RunUI(ctx, state, os.Stdin, out)
	case "stop":
		return tgcli.StopDaemon(state)
	case "ui":
		return tgcli.RunUI(ctx, state, os.Stdin, out)
	default:
		return fmt.Errorf("unknown command %q: use daemon, login, mcp, status, ui, print-config, version or help", command)
	}
}

func usage(out io.Writer) {
	fmt.Fprintln(out, `golder-telegram -- terminal Telegram client, controllable by Golder over MCP

  golder-telegram up          start the daemon in the background, then open the UI
  golder-telegram ui          attach the terminal UI to the running daemon
  golder-telegram daemon      run the session daemon in the foreground
  golder-telegram login       scan a QR code to sign in (stop the daemon first)
  golder-telegram mcp         MCP stdio adapter for Golder
  golder-telegram status      print the signed-in account
  golder-telegram print-config  print a Golder [mcp.servers.telegram] table

Environment: GOLDER_TELEGRAM_API_ID, GOLDER_TELEGRAM_API_HASH (from my.telegram.org)`)
}

func credentials() (int, string, error) {
	raw, hash := os.Getenv("GOLDER_TELEGRAM_API_ID"), os.Getenv("GOLDER_TELEGRAM_API_HASH")
	if raw == "" || hash == "" {
		return 0, "", errors.New("set GOLDER_TELEGRAM_API_ID and GOLDER_TELEGRAM_API_HASH (register an application at my.telegram.org)")
	}
	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 {
		return 0, "", fmt.Errorf("GOLDER_TELEGRAM_API_ID %q is not a positive number", raw)
	}
	return id, hash, nil
}
