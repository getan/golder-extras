package tgcli

import (
	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/extstate"
)

// State is the private on-disk location of one Telegram instance. The directory
// rules, socket and pid names, and credential layout come from the shared
// daemon package; what is Telegram-specific is only the session file name.
type State struct {
	daemon.State
}

// stateOptions names this program's directory and credential file. Everything
// else — 0700, symlink refusal, the socket and pid paths — is shared, so the
// two programs cannot drift apart on the rules that matter.
var stateOptions = daemon.Options{
	Env:         "GOLDER_TELEGRAM_HOME",
	DefaultDir:  ".local/state/golder-telegram",
	SessionFile: "session.json",
}

// DefaultStateDir resolves the state directory.
func DefaultStateDir() (string, error) { return daemon.DefaultDir(stateOptions) }

// OpenState resolves the state paths and creates the directory as owner-only.
func OpenState(dir string) (State, error) {
	s, err := daemon.Open(dir, stateOptions)
	if err != nil {
		return State{}, err
	}
	return State{State: s}, nil
}

// SharedStateDir reports the state the MCP extension uses after connect.
func SharedStateDir() (string, bool, error) {
	return extstate.SharedStateDir("telegram", stateOptions.DefaultDir)
}
