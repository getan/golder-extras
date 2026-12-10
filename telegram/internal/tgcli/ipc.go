package tgcli

import (
	"context"

	"github.com/getan/golder-extras/internal/daemon"
)

// Request, Response and Client are the shared local-RPC envelope. Telegram has
// no reason to carry a second copy of it: the socket rules, the token and the
// framing are identical for both programs.
type Request = daemon.Request

// Response is the shared response shape.
type Response = daemon.Response

// Client is one authenticated daemon connection.
type Client = daemon.Client

// Dial connects to the running daemon.
func Dial(state State) (*Client, error) { return daemon.Dial(state.State) }

// CallOnce dials, performs one call, and closes.
func CallOnce(ctx context.Context, state State, method string, params, out any) error {
	return daemon.CallOnce(ctx, state.State, method, params, out)
}

// serve accepts daemon connections until ctx is cancelled.
func serve(ctx context.Context, state State, handler func(context.Context, Request) (any, error)) error {
	return daemon.Serve(ctx, state.State, handler)
}
