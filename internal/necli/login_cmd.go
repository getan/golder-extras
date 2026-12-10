package necli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/getan/golder-extras/internal/api"
	"github.com/getan/golder-extras/internal/daemon"
)

// LoginCommand performs the foreground login. It refuses to run while a daemon
// owns the cookie jar: two writers on one login file is the same corruption the
// Telegram client avoids.
func LoginCommand(ctx context.Context, state State, out io.Writer, fromCookie bool) error {
	if _, err := daemon.DialIfRunning(state); err == nil {
		return errors.New("the daemon is running and owns the login; stop it first (`golder-netease stop`), then log in")
	}
	client := api.New(state.Dir)
	if err := client.Load(); err != nil {
		return err
	}
	if fromCookie {
		fmt.Fprint(out, "cookie (pasted from a browser, contains MUSIC_U): ")
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(out)
		if err != nil {
			return err
		}
		if err := client.LoginFromCookie(strings.TrimSpace(string(b))); err != nil {
			return err
		}
		fmt.Fprintln(out, "logged in")
		return nil
	}
	return client.QRLogin(ctx, out, func(loginURL string) error {
		return printQR(out, loginURL)
	})
}
