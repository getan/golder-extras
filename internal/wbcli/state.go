// Package wbcli owns the Weibo daemon, terminal UI and MCP adapter.
package wbcli

import "github.com/getan/golder-extras/internal/daemon"

// Version is reported by --version and by MCP initialization.
var Version = "0.1.0-dev"

// State is the private on-disk location of this instance.
type State = daemon.State

// StateOptions are the Weibo-specific file names and the environment override.
var StateOptions = daemon.Options{
	Env:         "GOLDER_WEIBO_HOME",
	DefaultDir:  ".local/state/golder-weibo",
	SessionFile: "cookies.json",
}

// OpenState resolves the state directory.
func OpenState(dir string) (State, error) {
	return daemon.Open(dir, StateOptions)
}
