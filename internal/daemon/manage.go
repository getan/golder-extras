package daemon

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

// StartBackground launches `exe daemon` detached from this terminal, writes its
// pid, and waits until the socket answers.
func StartBackground(s State, exe string, extraArgs ...string) (int, error) {
	if c, err := DialIfRunning(s); err == nil {
		_ = c.Close()
		return ReadPID(s)
	}
	logFile, err := os.OpenFile(s.Log, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return 0, err
	}
	defer logFile.Close()
	args := append([]string{"daemon"}, extraArgs...)
	cmd := exec.Command(exe, args...)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("start daemon: %w", err)
	}
	pid := cmd.Process.Pid
	if err := os.WriteFile(s.PID, []byte(strconv.Itoa(pid)), 0o600); err != nil {
		return pid, err
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if c, err := DialIfRunning(s); err == nil {
			_ = c.Close()
			return pid, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return pid, fmt.Errorf("daemon started as pid %d but the socket did not answer; see %s", pid, s.Log)
}

// ReadPID returns the recorded daemon pid.
func ReadPID(s State) (int, error) {
	b, err := os.ReadFile(s.PID)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(string(b))
}

// Stop sends SIGTERM to the daemon pid and waits for the socket to close.
func Stop(s State) error {
	pid, err := ReadPID(s)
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
		if _, err := os.Stat(s.Socket); err != nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("daemon pid %d did not stop within 10s", pid)
}

// EnsureRunning starts the daemon if needed and reports whether it did.
func EnsureRunning(ctx context.Context, s State, exe string, extraArgs ...string) (bool, error) {
	if c, err := DialIfRunning(s); err == nil {
		_ = c.Close()
		return false, nil
	}
	_, err := StartBackground(s, exe, extraArgs...)
	return true, err
}
