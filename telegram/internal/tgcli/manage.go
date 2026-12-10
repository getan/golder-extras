package tgcli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// StartBackground launches `golder-telegram daemon` detached from this terminal,
// writes its pid, and waits until the socket answers. The child inherits no
// session token on its command line: the token lives in the state directory.
func StartBackground(state State, exe string, logPath string) (int, error) {
	if c, err := DialIfRunning(state); err == nil {
		_ = c.Close()
		return readPid(state)
	}
	logFile, err := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return 0, err
	}
	defer logFile.Close()
	args := []string{"daemon"}
	if state.Dir != "" {
		args = append(args, "--state", state.Dir)
	}
	cmd := exec.Command(exe, args...)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("start daemon: %w", err)
	}
	pid := cmd.Process.Pid
	if err := os.WriteFile(filepath.Join(state.Dir, "daemon.pid"), []byte(strconv.Itoa(pid)), 0o600); err != nil {
		return pid, err
	}
	// The daemon needs a moment to connect before the socket answers.
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if c, err := DialIfRunning(state); err == nil {
			_ = c.Close()
			return pid, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return pid, fmt.Errorf("daemon started as pid %d but the socket did not answer; see %s", pid, logPath)
}

func readPid(state State) (int, error) {
	b, err := os.ReadFile(filepath.Join(state.Dir, "daemon.pid"))
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(string(b))
}

// StopDaemon sends SIGTERM to the daemon pid and waits for the socket to close.
// It refuses to signal a pid that no longer belongs to golder-telegram.
func StopDaemon(state State) error {
	pid, err := readPid(state)
	if err != nil {
		return fmt.Errorf("no daemon pid recorded: %w", err)
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	if err := proc.Signal(syscall.SIGTERM); err != nil {
		return fmt.Errorf("signal daemon: %w", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(state.Socket); err != nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("daemon pid %d did not stop within 10s", pid)
}

// EnsureRunning starts the daemon if needed and returns whether it started it.
func EnsureRunning(ctx context.Context, state State, exe string) (bool, error) {
	if c, err := DialIfRunning(state); err == nil {
		_ = c.Close()
		return false, nil
	}
	_, err := StartBackground(state, exe, state.Log)
	return true, err
}
