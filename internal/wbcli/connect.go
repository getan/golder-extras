package wbcli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// probeStateDir reports whether the installed Golder knows the
// `mcp add --state-dir` flag (1.6.14 and later).
func probeStateDir(golder string) bool {
	out, err := exec.Command(golder, "mcp", "add", "--help").CombinedOutput()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "--state-dir")
}

// connectSteps builds the Golder commands. With --state-dir the extension runs
// inside its own sandboxed HOME, so it must not be pointed at the user's state
// directory: that path is denied and the handshake fails with EOF. The adapter
// therefore uses its own directory, and ConnectGolder seeds it with the session.
func connectSteps(exe, stateDir string, persistent bool) [][]string {
	args := []string{"mcp"}
	if stateDir != "" && !persistent && !isDefaultStateDir(stateDir) {
		args = append(args, "--state", stateDir)
	}
	remove := []string{"mcp", "remove", "weibo", "--yes"}
	add := []string{"mcp", "add", "weibo", "--transport", "stdio"}
	if persistent {
		add = append(add, "--state-dir")
	}
	add = append(add, "--yes", "--", exe)
	add = append(add, args...)
	enable := []string{"mcp", "enable", "weibo", "--yes"}
	// Connect once after enabling so Golder persists this server's tool
	// catalog; new sessions advertise those tools from the cached catalog
	// without starting third-party code during discovery.
	connect := []string{"mcp", "connect", "weibo"}
	return [][]string{remove, add, enable, connect}
}

// ConnectGolder registers this binary as a Golder MCP source, enables it, and
// discovers its tool catalog for new sessions.
func ConnectGolder(ctx context.Context, state State, out io.Writer, dryRun bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	golder, err := exec.LookPath("golder")
	if err != nil {
		return fmt.Errorf("golder is not on PATH: install it first, then run `golder-weibo connect`")
	}
	persistent := probeStateDir(golder)
	steps := connectSteps(exe, state.Dir, persistent)
	if dryRun {
		for _, step := range steps {
			fmt.Fprintln(out, "golder", strings.Join(step, " "))
		}
		if persistent {
			fmt.Fprintln(out, "# then copy the current visitor/login session into $GOLDER_HOME/extensions/mcp-weibo/home")
		}
		return nil
	}
	for i, step := range steps {
		cmd := exec.CommandContext(ctx, golder, step...)
		cmd.Stdout, cmd.Stderr = out, out
		if err := cmd.Run(); err != nil && i != 0 {
			return fmt.Errorf("golder %s: %w", strings.Join(step, " "), err)
		}
		if i == 1 && persistent {
			if err := seedExtension(state, out); err != nil {
				fmt.Fprintln(out, "warning: could not copy the session into the extension HOME:", err)
			} else if err := startExtensionDaemon(ctx, out); err != nil {
				fmt.Fprintln(out, "warning: could not start the extension daemon:", err)
			}
		}
	}
	fmt.Fprintln(out, "connected: Golder now sees this daemon as mcp:weibo (takes effect in new sessions)")
	fmt.Fprintln(out, "after a new `login`, re-run connect to copy the fresh session into the extension")
	return nil
}

func extensionHome() (string, error) {
	base := os.Getenv("GOLDER_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".golder")
	}
	return filepath.Join(base, "extensions", "mcp-weibo", "home"), nil
}

// seedExtension copies the session into the extension's private state. The
// extension cannot read the user's directory, so this is how one visitor or
// login session serves both the terminal and Golder.
func seedExtension(state State, out io.Writer) error {
	b, err := os.ReadFile(state.Session)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintln(out, "no saved session to copy; run `golder-weibo up` once, then connect")
			return nil
		}
		return err
	}
	home, err := extensionHome()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".local", "state", "golder-weibo")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	dst := filepath.Join(dir, "cookies.json")
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		return err
	}
	fmt.Fprintln(out, "session copied into the extension HOME:", dst)
	return nil
}

// startExtensionDaemon launches a daemon in the extension's own directory from
// this process, which runs outside Golder's sandbox and therefore has network.
func startExtensionDaemon(ctx context.Context, out io.Writer) error {
	home, err := extensionHome()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".local", "state", "golder-weibo")
	st, err := OpenState(dir)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	started, err := daemonRunning(ctx, st, exe, "--state", dir)
	if err != nil {
		return err
	}
	if started {
		fmt.Fprintln(out, "extension daemon started:", st.Socket)
	}
	return nil
}

func isDefaultStateDir(dir string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	return dir == filepath.Join(home, ".local", "state", "golder-weibo")
}
