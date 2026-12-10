package necli

import (
	"github.com/getan/golder-extras/internal/daemon"
)

// State is the private on-disk location of this instance.
type State = daemon.State

// StateOptions are the NetEase-specific file names and the environment
// override. The directory rules themselves live in the shared package.
var StateOptions = daemon.Options{
	Env:         "GOLDER_NETEASE_HOME",
	DefaultDir:  ".local/state/golder-netease",
	SessionFile: "cookies.json",
}

// OpenState resolves the state directory.
func OpenState(dir string) (State, error) {
	return daemon.Open(dir, StateOptions)
}
