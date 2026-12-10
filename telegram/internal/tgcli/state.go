// Package tgcli owns the Telegram session, daemon, terminal client and MCP
// adapter.
package tgcli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// State is the private on-disk location of one user's Telegram instance.
//
// The session file is a credential: whoever holds it can read and send that
// account's messages. It therefore lives under the user's home, never inside a
// checkout, in an owner-only directory reached without following a symlink.
type State struct {
	Dir     string
	Session string
	Socket  string
	Token   string
	Log     string
}

// DefaultStateDir resolves the state directory. GOLDER_TELEGRAM_HOME exists for
// tests and for a person who keeps state on another volume.
func DefaultStateDir() (string, error) {
	if dir := os.Getenv("GOLDER_TELEGRAM_HOME"); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".local", "state", "golder-telegram"), nil
}

// OpenState resolves the state paths and creates the directory as owner-only.
func OpenState(dir string) (State, error) {
	if dir == "" {
		var err error
		if dir, err = DefaultStateDir(); err != nil {
			return State{}, err
		}
	}
	if err := ensurePrivateDir(dir); err != nil {
		return State{}, err
	}
	return State{
		Dir:     dir,
		Session: filepath.Join(dir, "session.json"),
		Socket:  filepath.Join(dir, "daemon.sock"),
		Token:   filepath.Join(dir, "daemon.token"),
		Log:     filepath.Join(dir, "daemon.log"),
	}, nil
}

func ensurePrivateDir(dir string) error {
	if info, err := os.Lstat(dir); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symbolic link; refusing to keep a Telegram session there", dir)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("state path is not a directory")
	}
	if info.Mode().Perm() != 0o700 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("state directory must be owner-only: %w", err)
		}
	}
	return nil
}

// HasSession reports whether a login is already stored.
func (s State) HasSession() bool {
	info, err := os.Stat(s.Session)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}
