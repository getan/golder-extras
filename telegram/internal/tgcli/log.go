package tgcli

import (
	"io"
	"os"
)

// OpenDaemonLog opens the daemon log 0600, appending. It is separate from the
// session and never holds message contents.
func OpenDaemonLog(state State) (io.WriteCloser, error) {
	return os.OpenFile(state.Log, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
}
