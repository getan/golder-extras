package bcli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/getan/golder-extras/internal/daemon"
)

const mcpID = "bilibili"

// probeStateDir reports whether the installed Golder knows --state-dir.
func probeStateDir(golder string) bool {
	out, err := exec.Command(golder, "mcp", "add", "--help").CombinedOutput()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "--state-dir")
}

// connectSteps builds the Golder commands. With --state-dir the extension runs
// inside its own sandboxed HOME, so pointing it at the user's state directory
// would be denied; ConnectGolder seeds the extension HOME instead.
func connectSteps(exe, stateDir string, persistent bool) [][]string {
	args := []string{"mcp"}
	if stateDir != "" && !persistent && !isDefaultStateDir(stateDir) {
		args = append(args, "--state", stateDir)
	}
	remove := []string{"mcp", "remove", mcpID, "--yes"}
	add := []string{"mcp", "add", mcpID, "--transport", "stdio"}
	if persistent {
		add = append(add, "--state-dir")
	}
	add = append(add, "--yes", "--", exe)
	add = append(add, args...)
	enable := []string{"mcp", "enable", mcpID, "--yes"}
	// Connect once after enabling so Golder persists this server's tool
	// catalog; new sessions advertise those tools from the cached catalog
	// without starting third-party code during discovery.
	connect := []string{"mcp", "connect", mcpID}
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
		return fmt.Errorf("golder is not on PATH: install it first, then run `golder-bilibili connect`")
	}
	persistent := probeStateDir(golder)
	steps := connectSteps(exe, state.Dir, persistent)
	if dryRun {
		for _, step := range steps {
			fmt.Fprintln(out, "golder", strings.Join(step, " "))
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
	fmt.Fprintln(out, "connected: Golder now sees this daemon as mcp:bilibili (takes effect in new sessions)")
	return nil
}

// extensionHome is where Golder keeps this extension's private HOME.
func extensionHome() (string, error) {
	base := os.Getenv("GOLDER_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".golder")
	}
	return filepath.Join(base, "extensions", "mcp-"+mcpID, "home"), nil
}

// seedExtension copies the session, because the sandboxed extension cannot read
// the user's state directory. It also creates the extension HOME even when no
// cookie exists yet, so the CLI can discover the shared state directory before
// the first MCP launch.
func seedExtension(state State, out io.Writer) error {
	home, err := extensionHome()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".local", "state", "golder-bilibili")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := os.ReadFile(state.Session)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintln(out, "no saved session yet; the extension starts as a visitor, which still plays 480P")
			return nil
		}
		return err
	}
	dst := filepath.Join(dir, "cookies.json")
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		return err
	}
	fmt.Fprintln(out, "session copied into the extension HOME:", dst)
	return nil
}

func isDefaultStateDir(dir string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	return dir == filepath.Join(home, ".local", "state", "golder-bilibili")
}

func startExtensionDaemon(ctx context.Context, out io.Writer) error {
	home, err := extensionHome()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".local", "state", "golder-bilibili")
	st, err := OpenState(dir)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	started, err := daemon.EnsureRunning(ctx, st, exe, "--state", dir)
	if err != nil {
		return err
	}
	if started {
		fmt.Fprintln(out, "extension daemon started:", st.Socket)
	}
	return nil
}
