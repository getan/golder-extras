package tgcli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/tg"
)

// LoginOptions is what a login needs from the person. Nothing here comes from
// argv or a model: the app credentials come from the environment and the 2FA
// password is read from the terminal without echo.
type LoginOptions struct {
	AppID    int
	AppHash  string
	Password func(context.Context) (string, error)
	Show     func(Token) error
	Out      io.Writer
}

// Login runs the QR flow in the foreground. Scanning the code from an
// already signed-in Telegram authorizes this device without a login code.
// 2FA is requested only if Telegram asks for it after the scan. It must not run
// while the daemon owns the session file.
func Login(ctx context.Context, state State, opts LoginOptions) error {
	if opts.Show == nil {
		return errors.New("no token renderer configured")
	}
	dispatcher := tg.NewUpdateDispatcher()
	client := newClient(state, opts.AppID, opts.AppHash, dispatcher)
	loggedIn := qrlogin.OnLoginToken(dispatcher)

	return client.Run(ctx, func(ctx context.Context) error {
		st, err := status(ctx, client)
		if err != nil {
			return err
		}
		if st.Authorized {
			fmt.Fprintln(opts.Out, "already signed in")
			return nil
		}
		_, err = client.QR().Auth(ctx, loggedIn, func(_ context.Context, tok qrlogin.Token) error {
			return opts.Show(renderToken(tok))
		})
		if err != nil {
			if errors.Is(err, auth.ErrPasswordAuthNeeded) {
				return loginPassword(ctx, client, opts.Password)
			}
			return err
		}
		fmt.Fprintln(opts.Out, "signed in")
		return nil
	})
}

func loginPassword(ctx context.Context, client *telegram.Client, read func(context.Context) (string, error)) error {
	if read == nil {
		return errors.New("2FA is enabled but no password reader is configured")
	}
	password, err := read(ctx)
	if err != nil {
		return err
	}
	if password == "" {
		return errors.New("2FA password is empty")
	}
	if _, err := client.Auth().Password(ctx, password); err != nil {
		return fmt.Errorf("2FA: %w", err)
	}
	return nil
}
