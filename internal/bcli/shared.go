package bcli

import (
	"os"
	"path/filepath"
)

// SharedStateDir returns the state directory that the Golder-managed MCP
// extension uses. connect creates the extension's private HOME, and the MCP
// adapter already resolves its state below that HOME. The terminal CLI must use
// the same directory, otherwise `up` and the MCP adapter each start a daemon at
// a different socket.
//
// The second result is false before `connect` has created the extension HOME.
// An explicit --state still wins in the command line.
func SharedStateDir() (string, bool, error) {
	home, err := extensionHome()
	if err != nil {
		return "", false, err
	}
	info, err := os.Stat(home)
	if err != nil || !info.IsDir() {
		return "", false, nil
	}
	return filepath.Join(home, ".local", "state", "golder-bilibili"), true, nil
}
