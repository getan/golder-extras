// Package daemon holds the parts of the "instance daemon" pattern that do not
// depend on which provider a program talks to: the private state directory, the
// authenticated local socket, process lifecycle, and the outbound-action
// confirmation gate.
//
// The pattern is shared by golder-telegram and golder-netease (see
// docs/architecture.md). Provider logic does not belong here.
package daemon

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// State is the private on-disk location of one instance.
//
// The session file is a credential: whoever holds it can act as the account. It
// therefore lives under the user's home, never inside a checkout, in an
// owner-only directory reached without following a symlink.
type State struct {
	Dir     string
	Session string
	Socket  string
	Token   string
	Log     string
	PID     string
}

// Options name the files inside the state directory. A program supplies the file
// names it wants; the directory rules are the same for every program.
type Options struct {
	// Env is the environment variable that overrides the default directory,
	// e.g. GOLDER_TELEGRAM_HOME. Empty means no override.
	Env string
	// DefaultDir is the directory under the user's home, relative to it, e.g.
	// ".local/state/golder-telegram".
	DefaultDir string
	// SessionFile is the provider credential file, e.g. "session.json".
	SessionFile string
}

// DefaultDir resolves the state directory.
func DefaultDir(o Options) (string, error) {
	if o.Env != "" {
		if dir := os.Getenv(o.Env); dir != "" {
			return dir, nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, o.DefaultDir), nil
}

// Open resolves the paths and creates the directory as owner-only.
func Open(dir string, o Options) (State, error) {
	if dir == "" {
		var err error
		if dir, err = DefaultDir(o); err != nil {
			return State{}, err
		}
	}
	if err := ensurePrivateDir(dir); err != nil {
		return State{}, err
	}
	session := "session.json"
	if o.SessionFile != "" {
		session = o.SessionFile
	}
	return State{
		Dir:     dir,
		Session: filepath.Join(dir, session),
		Socket:  filepath.Join(dir, "daemon.sock"),
		Token:   filepath.Join(dir, "daemon.token"),
		Log:     filepath.Join(dir, "daemon.log"),
		PID:     filepath.Join(dir, "daemon.pid"),
	}, nil
}

func ensurePrivateDir(dir string) error {
	if info, err := os.Lstat(dir); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symbolic link; refusing to keep credentials there", dir)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		// MkdirAll's own text ("mkdir ...: file exists") names the leaf even
		// when a *parent* is the blocker, which reads as a contradiction: the
		// directory obviously exists, so what is wrong? Find the first path
		// component that exists and is not a directory, and name it. A sandbox
		// HOME with a file at .local/state is exactly how this surfaced.
		if blocker := firstNonDir(dir); blocker != "" {
			return fmt.Errorf("cannot create %s: %s exists and is not a directory; "+
				"remove it or point --state (or $GOLDER_BILIBILI_HOME) somewhere writable",
				dir, blocker)
		}
		return fmt.Errorf("create state directory %s: %w", dir, err)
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

// firstNonDir returns the outermost existing path component of dir that is not
// a directory, or "" when every existing component is one.
//
// Stat, not Lstat: a symlink to a directory is a fine ancestor. macOS's /var is
// a symlink, and blaming it for a file at .local/state was a false report that
// pointed at the operating system instead of the offending file.
func firstNonDir(dir string) string {
	clean := filepath.Clean(dir)
	var parts []string
	for p := clean; p != "." && p != string(filepath.Separator); p = filepath.Dir(p) {
		parts = append(parts, p)
	}
	// Walk from the root down so the report names the outermost blocker.
	for i := len(parts) - 1; i >= 0; i-- {
		if info, err := os.Stat(parts[i]); err == nil && !info.IsDir() {
			return parts[i]
		}
	}
	return ""
}

// HasSession reports whether a login is already stored.
func (s State) HasSession() bool {
	info, err := os.Stat(s.Session)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

// File returns a path inside the state directory. It refuses a name that
// escapes the directory, since callers pass provider-supplied file names.
func (s State) File(name string) string {
	clean := filepath.Base(name)
	if clean == "." || clean == string(filepath.Separator) {
		clean = "file"
	}
	return filepath.Join(s.Dir, clean)
}
