package tgcli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// LoginCommand performs the foreground login used by `golder-telegram login`.
// It refuses to run while a daemon holds the session: two clients on one file
// corrupt it, and the daemon must be restarted after login anyway.
func LoginCommand(ctx context.Context, state State, out io.Writer) error {
	if conn, err := DialIfRunning(state); err == nil {
		_ = conn.Close()
		return errors.New("the daemon is running and owns the session; stop it first (`golder-telegram stop`), then log in")
	}
	creds, err := ensureCredentials(state, os.Stdin, out)
	if err != nil {
		return err
	}
	password := func(context.Context) (string, error) {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return "", errors.New("2FA needs an interactive terminal")
		}
		fmt.Fprint(out, "2FA password: ")
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(out)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil
	}
	return Login(ctx, state, LoginOptions{
		AppID: creds.ID, AppHash: creds.Hash, Password: password, Out: out,
		Show: func(t Token) error {
			fmt.Fprintln(out)
			if t.ASCII != "" {
				fmt.Fprint(out, t.ASCII)
			}
			fmt.Fprintf(out, "scan this in Telegram > Settings > Devices > Link Desktop Device\nlink: %s\nexpires %s\n", t.URL, t.Expires)
			return nil
		},
	})
}

// DialIfRunning connects only if a daemon socket exists, without creating a
// token as a side effect.
func DialIfRunning(state State) (*Client, error) {
	if _, err := os.Stat(state.Socket); err != nil {
		return nil, err
	}
	return Dial(state)
}
