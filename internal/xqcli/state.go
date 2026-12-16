// Package xqcli owns the Xueqiu daemon, terminal UI and MCP adapter.
package xqcli

import (
	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/extstate"
)

// Version is reported by --version and by MCP initialization.
var Version = "0.1.0-dev"

// State is the private on-disk location of this instance.
type State = daemon.State

// StateOptions are the Xueqiu-specific file names and the environment override.
var StateOptions = daemon.Options{
	Env:         "GOLDER_XUEQIU_HOME",
	DefaultDir:  ".local/state/golder-xueqiu",
	SessionFile: "cookies.json",
}

// OpenState resolves the state directory.
func OpenState(dir string) (State, error) {
	return daemon.Open(dir, StateOptions)
}

// SharedStateDir reports the state the MCP extension uses after connect.
func SharedStateDir() (string, bool, error) {
	return extstate.SharedStateDir("xueqiu", StateOptions.DefaultDir)
}
