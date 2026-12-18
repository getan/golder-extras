package xqcli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/getan/golder-extras/internal/daemon"
)

// probeGolderSupportsStateDir reports whether the installed Golder knows the
// `mcp add --state-dir` flag (1.6.14 and later). Older builds must keep
// working, so the flag is only added when the help text advertises it.
func probeGolderSupportsStateDir(golder string) bool {
	out, err := exec.Command(golder, "mcp", "add", "--help").CombinedOutput()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "--state-dir")
}

// connectSteps builds the Golder commands for one registration.
//
// With --state-dir, Golder runs the extension inside a private HOME under
// $GOLDER_HOME and confines it there. The adapter must therefore use its own
// state directory inside that HOME: pointing --state at the user's directory
// is denied at startup, and the MCP handshake only sees EOF. ConnectGolder
// copies the user's session cookie into the private HOME instead.
func connectSteps(exe, stateDir string, persistent bool) [][]string {
	args := []string{"mcp"}
	// Without a persistent HOME the extension inherits the user's HOME, so only
	// an explicit non-default directory has to be forwarded.
	if stateDir != "" && !persistent && !isDefaultStateDir(stateDir) {
		args = append(args, "--state", stateDir)
	}

	// Remove first: `mcp add` rejects an existing source, and a re-run after an
	// upgrade should replace the old path rather than fail. A missing source is
	// expected on the first run, so its error is not fatal.
	remove := []string{"mcp", "remove", "xueqiu", "--yes"}
	add := []string{"mcp", "add", "xueqiu", "--transport", "stdio"}
	if persistent {
		add = append(add, "--state-dir")
	}
	add = append(add, "--yes", "--", exe)
	add = append(add, args...)
	enable := []string{"mcp", "enable", "xueqiu", "--yes"}
	// Connect once after enabling so Golder persists this server's tool
	// catalog; new sessions advertise those tools from the cached catalog
	// without starting third-party code during discovery.
	connect := []string{"mcp", "connect", "xueqiu"}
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
		return fmt.Errorf("golder is not on PATH: install it first (https://golder-cli.pages.dev), then run `golder-xueqiu connect`")
	}
	persistent := probeGolderSupportsStateDir(golder)
	steps := connectSteps(exe, state.Dir, persistent)
	if dryRun {
		for _, step := range steps {
			fmt.Fprintln(out, "golder", strings.Join(step, " "))
		}
		if persistent {
			fmt.Fprintln(out, "# then copy the current login into $GOLDER_HOME/extensions/mcp-xueqiu/home")
		} else {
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
			return fmt.Errorf("golder %s: %w", strings.Join(step, " "), err)
		}
		// Seed after the source exists but before it is enabled, so the first
		// launch already sees the session.
		if i == 1 && persistent {
			if err := seedExtensionCookie(state, out); err != nil {
				fmt.Fprintln(out, "warning: could not copy the login into the extension HOME:", err)
			} else if err := startExtensionDaemon(ctx, out); err != nil {
				fmt.Fprintln(out, "warning: could not start the extension daemon:", err)
			}
		}
	}
	fmt.Fprintln(out, "connected: Golder now sees this daemon as mcp:xueqiu (takes effect in new sessions)")
	if persistent {
		fmt.Fprintln(out, "persistent HOME: the extension keeps its own login and socket under $GOLDER_HOME/extensions/mcp-xueqiu/home")
	}
	fmt.Fprintln(out, "reinstalling this binary revokes Golder's approval (the fingerprint hashes the executable);")
	fmt.Fprintln(out, "after an upgrade run: golder mcp enable xueqiu --yes")
	fmt.Fprintln(out, "after a new `login`, re-run connect to copy the fresh cookie into the extension")
	return nil
}

// extensionHome is the private HOME Golder gives this extension.
func extensionHome() (string, error) {
	base := os.Getenv("GOLDER_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".golder")
	}
	return filepath.Join(base, "extensions", "mcp-xueqiu", "home"), nil
}

// seedExtensionCookie copies the signed-in session into the extension's own
// state directory. The extension cannot read the user's state directory, so
// this is how one login serves both the terminal and Golder.
func seedExtensionCookie(state State, out io.Writer) error {
	b, err := os.ReadFile(state.Session)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintln(out, "no saved login to copy; run `golder-xueqiu login`, then `connect` again")
			return nil
		}
		return err
	}
	if !strings.Contains(string(b), "xq_a_token=") {
		return fmt.Errorf("the saved session has no xq_a_token")
	}
	home, err := extensionHome()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".local", "state", "golder-xueqiu")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	// A daemon left from an earlier registration keeps the old cookie in
	// memory; stop it so the next call loads the seeded one.
	stopExtensionDaemon(dir)
	dst := filepath.Join(dir, "cookies.json")
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(dst, 0o600); err != nil {
		return err
	}
	fmt.Fprintln(out, "login copied into the extension HOME:", dst)
	return nil
}

// stopExtensionDaemon terminates a daemon recorded in the extension state
// directory, if any, and waits briefly for its socket to disappear.
func stopExtensionDaemon(dir string) {
	b, err := os.ReadFile(filepath.Join(dir, "daemon.pid"))
	if err != nil {
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	_ = proc.Signal(syscall.SIGTERM)
	sock := filepath.Join(dir, "daemon.sock")
	for i := 0; i < 20; i++ {
		if _, err := os.Stat(sock); err != nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// startExtensionDaemon launches a daemon in the extension's own state
// directory from *this* process, which runs in the person's shell and has
// network access. Inside Golder's sandbox the adapter has no network, so the
// daemon must live outside it; the adapter then only dials the local socket.
func startExtensionDaemon(ctx context.Context, out io.Writer) error {
	home, err := extensionHome()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".local", "state", "golder-xueqiu")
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

func isDefaultStateDir(dir string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	return dir == filepath.Join(home, ".local", "state", "golder-xueqiu")
}
