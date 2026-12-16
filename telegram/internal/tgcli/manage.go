package tgcli

import (
	"context"

	"github.com/getan/golder-extras/internal/daemon"
)

// StartBackground launches the daemon detached from this terminal.
func StartBackground(state State, exe string, _ string) (int, error) {
	return daemon.StartBackground(state.State, exe)
}

// StopDaemon sends SIGTERM to the daemon and waits for the socket to close.
func StopDaemon(state State) error { return daemon.Stop(state.State) }

// EnsureRunning starts the daemon if needed and reports whether it did.
func EnsureRunning(ctx context.Context, state State, exe string, extraArgs ...string) (bool, error) {
	return daemon.EnsureRunning(ctx, state.State, exe, extraArgs...)
}
