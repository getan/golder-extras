package feishucli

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

const mcpID = "feishu"

// probeStateDir reports whether the installed Golder knows --state-dir.
func probeStateDir(golder string) bool {
	out, err := exec.Command(golder, "mcp", "add", "--help").CombinedOutput()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "--state-dir")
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

// SharedStateDir returns the state directory that the Golder-managed MCP
// extension uses after connect has created its private HOME. The CLI must use
// the same directory or the TUI and MCP adapter would start different daemons.
func SharedStateDir() (string, bool, error) {
	home, err := extensionHome()
	if err != nil {
		return "", false, err
	}
	info, err := os.Stat(home)
	if err != nil || !info.IsDir() {
		return "", false, nil
	}
	return filepath.Join(home, ".local", "state", "golder-feishu"), true, nil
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
		return fmt.Errorf("golder is not on PATH: install it first, then run `golder-feishu connect`")
	}
	persistent := probeStateDir(golder)
	targetDir := state.Dir
	if persistent {
		home, err := extensionHome()
		if err != nil {
			return err
		}
		targetDir = filepath.Join(home, ".local", "state", "golder-feishu")
		if err := os.MkdirAll(targetDir, 0o700); err != nil {
			return err
		}
		if state.Dir != "" && state.Dir != targetDir {
			if err := seedMessengerURL(state.Dir, targetDir); err != nil {
				return err
			}
		}
	}

	steps := connectSteps(exe, targetDir, persistent)
	if dryRun {
		for _, step := range steps {
			fmt.Fprintln(out, "golder", strings.Join(step, " "))
		}
		return nil
	}

	st, err := OpenState(targetDir)
	if err != nil {
		return err
	}
	if _, err := daemon.EnsureRunning(ctx, st, exe, "--state", st.Dir); err != nil {
		return fmt.Errorf("start Feishu daemon: %w", err)
	}
	for i, step := range steps {
		cmd := exec.CommandContext(ctx, golder, step...)
		cmd.Stdout, cmd.Stderr = out, out
		if err := cmd.Run(); err != nil && i != 0 {
			return fmt.Errorf("golder %s: %w", strings.Join(step, " "), err)
		}
	}
	fmt.Fprintln(out, "connected: Golder now sees this daemon as mcp:feishu (takes effect in new sessions)")
	return nil
}

// connectSteps builds the Golder commands for one registration.
func connectSteps(exe, targetDir string, persistent bool) [][]string {
	mcpArgs := []string{"mcp"}
	if !persistent && targetDir != "" {
		mcpArgs = append(mcpArgs, "--state", targetDir)
	}
	remove := []string{"mcp", "remove", mcpID, "--yes"}
	add := []string{"mcp", "add", mcpID, "--transport", "stdio"}
	if persistent {
		add = append(add, "--state-dir")
	}
	add = append(add, "--yes", "--", exe)
	add = append(add, mcpArgs...)
	enable := []string{"mcp", "enable", mcpID, "--yes"}
	connect := []string{"mcp", "connect", mcpID}
	return [][]string{remove, add, enable, connect}
}

// seedMessengerURL copies a configured messenger_url file into the extension's
// private state directory, so a tenant URL configured before connect keeps
// working after the CLI switches to the shared extension state. A missing
// source is not an error.
func seedMessengerURL(srcDir, dstDir string) error {
	if srcDir == "" || dstDir == "" || srcDir == dstDir {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(srcDir, messengerURLFile))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if strings.TrimSpace(string(b)) == "" {
		return nil
	}
	return os.WriteFile(filepath.Join(dstDir, messengerURLFile), b, 0o600)
}
