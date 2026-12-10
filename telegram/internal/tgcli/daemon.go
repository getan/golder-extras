package tgcli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/gotd/td/telegram"
)

// Daemon owns the single Telegram session on this machine. The terminal UI and
// the MCP adapter are clients of it; neither opens the session file itself, so
// there is never a second login racing the first.
type Daemon struct {
	State   State
	AppID   int
	AppHash string
}

type chatsParams struct {
	Limit int `json:"limit"`
}

type readParams struct {
	ChatID int64 `json:"chat_id"`
	Limit  int   `json:"limit"`
}

type sendParams struct {
	ChatID int64  `json:"chat_id"`
	Text   string `json:"text"`
}

type mediaParams struct {
	ChatID    int64 `json:"chat_id"`
	MessageID int   `json:"message_id"`
}

// mediaResult is one downloaded attachment. Path is inside the private cache.
type mediaResult struct {
	Path     string `json:"path"`
	Kind     string `json:"kind"`
	Name     string `json:"name,omitempty"`
	MIME     string `json:"mime,omitempty"`
	Size     int64  `json:"size,omitempty"`
	Duration int    `json:"duration,omitempty"`
}

// sendResult confirms one send. It carries no message id: a retry must never be
// inferred from a result the daemon could not observe.
type sendResult struct {
	ChatID int64 `json:"chat_id"`
	Sent   bool  `json:"sent"`
}

// Run connects, serves the local socket, and blocks until ctx is cancelled.
// The mutex serializes calls because resolveChat reads dialogs before it reads
// history; interleaving two such pairs would pick a stale peer.
func (d Daemon) Run(ctx context.Context, logf func(string, ...any)) error {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	client := newClient(d.State, d.AppID, d.AppHash, telegram.UpdateHandlerFunc(ignoreUpdates))
	var mu sync.Mutex
	return client.Run(ctx, func(ctx context.Context) error {
		logf("connected; serving %s", d.State.Socket)
		err := serve(ctx, d.State, func(ctx context.Context, req Request) (any, error) {
			mu.Lock()
			defer mu.Unlock()
			switch req.Method {
			case "status":
				return status(ctx, client)
			case "chats":
				var p chatsParams
				if len(req.Params) > 0 {
					if err := json.Unmarshal(req.Params, &p); err != nil {
						return nil, err
					}
				}
				return listChats(ctx, client.API(), p.Limit)
			case "read":
				var p readParams
				if err := decodeParams(req, &p); err != nil {
					return nil, err
				}
				return readHistory(ctx, client.API(), p.ChatID, p.Limit)
			case "send":
				var p sendParams
				if err := decodeParams(req, &p); err != nil {
					return nil, err
				}
				if err := sendMessage(ctx, client.API(), p.ChatID, p.Text); err != nil {
					return nil, err
				}
				return sendResult{ChatID: p.ChatID, Sent: true}, nil
			case "media":
				var p mediaParams
				if err := decodeParams(req, &p); err != nil {
					return nil, err
				}
				if p.ChatID == 0 || p.MessageID == 0 {
					return nil, fmt.Errorf("chat_id and message_id are required")
				}
				path, ref, err := FetchMedia(ctx, client.API(), d.State, p.ChatID, p.MessageID)
				if err != nil {
					return nil, err
				}
				return mediaResult{Path: path, Kind: ref.Kind, Name: ref.Name,
					MIME: ref.MIME, Size: ref.Size, Duration: ref.Duration}, nil
			default:
				return nil, fmt.Errorf("unknown method %q", req.Method)
			}
		})
		if err != nil {
			logf("serve stopped: %v", err)
		}
		return err
	})
}

func decodeParams(req Request, v any) error {
	if len(req.Params) == 0 {
		return fmt.Errorf("%s needs parameters", req.Method)
	}
	return json.Unmarshal(req.Params, v)
}

// CallOnce dials the daemon, performs one call, and closes. Clients use this
// instead of holding a long-lived connection, so a restarted daemon is picked
// up on the next call.
func CallOnce(ctx context.Context, state State, method string, params, out any) error {
	c, err := Dial(state)
	if err != nil {
		return err
	}
	defer c.Close()
	return c.Call(ctx, method, params, out)
}

// openLog opens the daemon log 0600, appending.
func openLog(state State) (io.WriteCloser, error) {
	return os.OpenFile(state.Log, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
}
