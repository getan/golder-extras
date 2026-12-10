package tgcli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/term"
)

// APICredentials are the Telegram *application* id and hash: they identify the
// client application, not the account. Every Telegram client needs a pair, and
// the person registers one once at my.telegram.org. They are not secret in the
// way a password is — the session file is what can act as the account — but they
// are still kept owner-only and never baked into a release binary.
type APICredentials struct {
	ID   int    `json:"api_id"`
	Hash string `json:"api_hash"`
}

const (
	// envAppID/envAppHash win over the stored pair, for a systemd unit, a CI
	// job, or a second account whose application is different.
	envAppID   = "GOLDER_TELEGRAM_API_ID"
	envAppHash = "GOLDER_TELEGRAM_API_HASH"
	// credsFile lives beside the session so one directory holds everything a
	// single install needs, and removing it removes the login with it.
	credsFile = "api.json"
)

func (s State) credentialsPath() string { return filepath.Join(s.Dir, credsFile) }

// ReadCredentials resolves the application id and hash, in this order:
//
//  1. the two environment variables, which win over anything stored;
//  2. the credentials file written on first login.
//
// It never prompts. Prompting belongs to the one command that runs with a
// terminal (`login`), so the daemon and the MCP adapter can call this safely
// with no stdin at all.
func ReadCredentials(s State) (APICredentials, error) {
	rawID, rawHash := os.Getenv(envAppID), os.Getenv(envAppHash)
	if rawID != "" && rawHash != "" {
		id, err := strconv.Atoi(rawID)
		if err != nil || id <= 0 {
			return APICredentials{}, fmt.Errorf("%s %q is not a positive number", envAppID, rawID)
		}
		return APICredentials{ID: id, Hash: rawHash}, nil
	}
	b, err := os.ReadFile(s.credentialsPath())
	if err == nil {
		var c APICredentials
		if err := json.Unmarshal(b, &c); err != nil {
			return APICredentials{}, fmt.Errorf("read %s: %w", s.credentialsPath(), err)
		}
		if c.ID > 0 && c.Hash != "" {
			return c, nil
		}
	}
	return APICredentials{}, fmt.Errorf("no Telegram application credentials yet: run `golder-telegram login` once, or set %s and %s", envAppID, envAppHash)
}

// saveCredentials writes the pair 0600 next to the session. It refuses to
// follow a symlink: this file decides which application the client presents as,
// and a link would let another program swap it.
func saveCredentials(s State, c APICredentials) error {
	path := s.credentialsPath()
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symbolic link; refusing to write credentials there", path)
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// promptCredentials asks for the pair once, with an explanation of what it is
// and where to get it. Input is read from in/out rather than the global
// terminal so the flow is testable; the hash is read without echo when stdin is
// a terminal.
func promptCredentials(in io.Reader, out io.Writer) (APICredentials, error) {
	interactive := false
	if f, ok := in.(*os.File); ok {
		interactive = term.IsTerminal(int(f.Fd()))
	}
	fmt.Fprintln(out, "Telegram needs an application id and hash. They identify this client")
	fmt.Fprintln(out, "application (not your account) and are created once, free, at:")
	fmt.Fprintln(out, "    https://my.telegram.org  ->  API development tools")
	fmt.Fprintln(out)

	read := bufio.NewReader(in)
	ask := func(label string, secret bool) (string, error) {
		fmt.Fprint(out, label)
		if secret && interactive {
			b, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Fprintln(out)
			if err != nil {
				return "", err
			}
			return strings.TrimSpace(string(b)), nil
		}
		line, err := read.ReadString('\n')
		if err != nil && line == "" {
			return "", err
		}
		return strings.TrimSpace(line), nil
	}

	rawID, err := ask("api_id (a number): ", false)
	if err != nil {
		return APICredentials{}, err
	}
	id, err := strconv.Atoi(rawID)
	if err != nil || id <= 0 {
		return APICredentials{}, fmt.Errorf("api_id %q is not a positive number", rawID)
	}
	hash, err := ask("api_hash (32 hex characters): ", true)
	if err != nil {
		return APICredentials{}, err
	}
	if len(hash) != 32 {
		// Length is the only check that catches a pasted shell prompt or a
		// truncated copy without pretending to validate the secret itself.
		return APICredentials{}, fmt.Errorf("api_hash must be 32 characters, got %d", len(hash))
	}
	return APICredentials{ID: id, Hash: hash}, nil
}

// ensureCredentials returns the stored pair, prompting and saving it on first
// use. This is what makes `golder-telegram login` a single command: the pair is
// asked for exactly once, in the terminal, and every later start reads it.
func ensureCredentials(s State, in io.Reader, out io.Writer) (APICredentials, error) {
	if c, err := ReadCredentials(s); err == nil {
		return c, nil
	}
	// An env-provided half pair is a configuration mistake, not a first run: say
	// so instead of silently falling back to the prompt.
	if os.Getenv(envAppID) != "" || os.Getenv(envAppHash) != "" {
		if _, err := ReadCredentials(s); err != nil {
			return APICredentials{}, fmt.Errorf("%w (one of the two variables is set but not both)", err)
		}
	}
	c, err := promptCredentials(in, out)
	if err != nil {
		return APICredentials{}, err
	}
	if err := saveCredentials(s, c); err != nil {
		return APICredentials{}, fmt.Errorf("save credentials: %w", err)
	}
	fmt.Fprintf(out, "saved to %s\n\n", s.credentialsPath())
	return c, nil
}
