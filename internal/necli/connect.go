package necli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/extstate"
)

// probeGolderSupportsStateDir reports whether the installed Golder knows the
// `mcp add --state-dir` flag. Golder 1.6.14 and later do; older builds must
// keep working, so the flag is only added when the help text advertises it.
func probeGolderSupportsStateDir(golder string) bool {
	out, err := exec.Command(golder, "mcp", "add", "--help").CombinedOutput()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "--state-dir")
}

// connectSteps builds the Golder commands for one registration.
//
// stateDir asks Golder for the persistent private HOME that state_dir provides.
// That is what lets the MCP adapter share the login and the socket across
// sessions; without it every session gets a throwaway HOME and a fresh login.
func connectSteps(exe, stateDir string, persistent bool) [][]string {
	// The MCP adapter talks to the daemon over the local socket; when the state
	// directory is not the default, the adapter must be told the same one.
	args := []string{"mcp"}
	if stateDir != "" && !persistent && !isDefaultStateDir(stateDir) {
		args = append(args, "--state", stateDir)
	}

	// Remove first: `mcp add` rejects an existing source, and a re-run after an
	// upgrade should replace the old path rather than fail. A missing source is
	// expected on the first run, so its error is not fatal.
	remove := []string{"mcp", "remove", "netease", "--yes"}
	add := []string{"mcp", "add", "netease", "--transport", "stdio"}
	if persistent {
		add = append(add, "--state-dir")
	}
	add = append(add, "--yes", "--", exe)
	add = append(add, args...)
	enable := []string{"mcp", "enable", "netease", "--yes"}
	// Connect once after enabling so Golder persists this server's tool
	// catalog; new sessions advertise those tools from the cached catalog
	// without starting third-party code during discovery.
	connect := []string{"mcp", "connect", "netease"}
	return [][]string{remove, add, enable, connect}
}

// ConnectGolder registers this binary as a Golder MCP source, enables it, and
// discovers its tool catalog for new sessions.
//
// Golder already offers `mcp add` and `mcp enable`, but they require the
// absolute path of a binary the person may have just installed and a second
// command to approve it. Finding our own executable and doing both is exactly
// what this program knows and a person should not have to.
func ConnectGolder(ctx context.Context, state State, out io.Writer, dryRun bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	golder, err := exec.LookPath("golder")
	if err != nil {
		return fmt.Errorf("golder is not on PATH: install it first (https://golder-cli.pages.dev), then run `golder-netease connect`")
	}
	persistent := probeGolderSupportsStateDir(golder)
	steps := connectSteps(exe, state.Dir, persistent)
	if dryRun {
		for _, step := range steps {
			fmt.Fprintln(out, "golder", joinArgs(step))
		}
		if !persistent {
			fmt.Fprintln(out, "# this golder predates --state-dir; the extension gets a throwaway HOME")
		}
		return nil
	}
	for i, step := range steps {
		cmd := exec.CommandContext(ctx, golder, step...)
		cmd.Stdout, cmd.Stderr = out, out
		err := cmd.Run()
		if i == 0 && err != nil {
			continue // nothing registered yet
		}
		if err != nil {
			return fmt.Errorf("golder %s: %w", joinArgs(step), err)
		}
		if i == 1 && persistent {
			if err := seedExtension(state, out); err != nil {
				fmt.Fprintln(out, "warning: could not copy the session into the extension HOME:", err)
			} else if err := startExtensionDaemon(ctx, out); err != nil {
				fmt.Fprintln(out, "warning: could not start the extension daemon:", err)
			}
		}
	}
	fmt.Fprintln(out, "connected: Golder now sees this daemon as mcp:netease (takes effect in new sessions)")
	if persistent {
		fmt.Fprintln(out, "persistent HOME: the extension keeps its login and socket under $GOLDER_HOME/extensions/mcp-netease/home")
	}
	fmt.Fprintln(out, "reinstalling this binary revokes Golder's approval (the fingerprint hashes the executable);")
	fmt.Fprintln(out, "after an upgrade run: golder mcp enable netease --yes")
	return nil
}

func joinArgs(args []string) string {
	out := ""
	for i, a := range args {
		if i > 0 {
			out += " "
		}
		out += a
	}
	return out
}

func isDefaultStateDir(dir string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	return dir == home+"/.local/state/golder-netease"
}

func extensionHome() (string, error) { return extstate.Home("netease") }

func seedExtension(state State, out io.Writer) error {
	home, err := extensionHome()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, StateOptions.DefaultDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := os.ReadFile(state.Session)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintln(out, "no saved session yet; log in, then run connect again")
			return nil
		}
		return err
	}
	dst := filepath.Join(dir, filepath.Base(state.Session))
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		return err
	}
	fmt.Fprintln(out, "session copied into the extension HOME:", dst)
	return nil
}

func startExtensionDaemon(ctx context.Context, out io.Writer) error {
	home, err := extensionHome()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, StateOptions.DefaultDir)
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
