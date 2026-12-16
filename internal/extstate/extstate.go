// Package extstate locates the private HOME Golder gives a managed extension.
package extstate

import (
	"os"
	"path/filepath"
)

// Home returns $GOLDER_HOME/extensions/mcp-<id>/home.
func Home(id string) (string, error) {
	base := os.Getenv("GOLDER_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".golder")
	}
	return filepath.Join(base, "extensions", "mcp-"+id, "home"), nil
}

// SharedStateDir returns the extension state once connect created its HOME.
func SharedStateDir(id, defaultDir string) (string, bool, error) {
	home, err := Home(id)
	if err != nil {
		return "", false, err
	}
	info, err := os.Stat(home)
	if err != nil || !info.IsDir() {
		return "", false, nil
	}
	return filepath.Join(home, defaultDir), true, nil
}
