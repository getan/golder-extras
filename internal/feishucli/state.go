// Package feishucli owns the Feishu web messenger TUI daemon, terminal UI and
// MCP adapter.
package feishucli

import "github.com/getan/golder-extras/internal/daemon"

// Version is reported by --version and by MCP initialization.
var Version = "0.1.0-dev"

// State is the private on-disk location of this instance.
type State = daemon.State

// StateOptions name the Feishu-specific files and the environment override.
var StateOptions = daemon.Options{
	Env:         "GOLDER_FEISHU_HOME",
	DefaultDir:  ".local/state/golder-feishu",
	SessionFile: "session.json",
}

// OpenState resolves the state directory.
func OpenState(dir string) (State, error) {
	return daemon.Open(dir, StateOptions)
}
