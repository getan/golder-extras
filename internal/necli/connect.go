package necli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
)

// ConnectGolder registers this binary as a Golder MCP source and enables it.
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
	// The MCP adapter talks to the daemon over the local socket; when the state
	// directory is not the default, the adapter must be told the same one.
	args := []string{"mcp"}
	if state.Dir != "" && !isDefaultStateDir(state.Dir) {
		args = append(args, "--state", state.Dir)
	}

	// Remove first: `mcp add` rejects an existing source, and a re-run after an
	// upgrade should replace the old path rather than fail. A missing source is
	// expected on the first run, so its error is not fatal.
	remove := []string{"mcp", "remove", "netease", "--yes"}
	add := append([]string{"mcp", "add", "netease", "--transport", "stdio", "--yes", "--", exe}, args...)
	enable := []string{"mcp", "enable", "netease", "--yes"}

	steps := [][]string{remove, add, enable}
	if dryRun {
		for _, step := range steps {
			fmt.Fprintln(out, "golder", joinArgs(step))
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
	}
	fmt.Fprintln(out, "connected: Golder now sees this daemon as mcp:netease (takes effect in new sessions)")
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
