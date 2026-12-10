package tgcli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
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

	// Confirm gates outbound sends. nil means the daemon answers only its own
	// terminal, which is the safe default: an unattended daemon cannot be made
	// to send by a client that never asked a person.
	Confirm *Confirmer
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

	// ConfirmID is the ticket returned by a previous send request. A call
	// without it never sends: it asks for a confirmation instead.
	ConfirmID string `json:"confirm_id,omitempty"`
}

type searchParams struct {
	Query  string `json:"query"`
	ChatID int64  `json:"chat_id,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

type confirmParams struct {
	ID      string `json:"id"`
	Approve bool   `json:"approve"`
}

type markReadParams struct {
	ChatID int64 `json:"chat_id"`
	MaxID  int   `json:"max_id,omitempty"`
}

type markReadResult struct {
	ChatID int64 `json:"chat_id"`
	MaxID  int   `json:"max_id"`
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
				return d.send(ctx, client, p)
			case "confirmations":
				if d.Confirm == nil {
					return []Confirmation{}, nil
				}
				return d.Confirm.Pending(), nil
			case "confirm":
				var p confirmParams
				if err := decodeParams(req, &p); err != nil {
					return nil, err
				}
				if d.Confirm == nil {
					return nil, fmt.Errorf("this daemon has no confirmation gate")
				}
				switch {
				case p.Approve:
					if !d.Confirm.Approve(p.ID) {
						return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ID)
					}
				default:
					if !d.Confirm.Deny(p.ID) {
						return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ID)
					}
				}
				return map[string]bool{"ok": true}, nil
			case "search":
				var p searchParams
				if err := decodeParams(req, &p); err != nil {
					return nil, err
				}
				if strings.TrimSpace(p.Query) == "" {
					return nil, fmt.Errorf("query is required")
				}
				if p.ChatID != 0 {
					return searchInChat(ctx, client.API(), p.ChatID, p.Query, p.Limit)
				}
				return searchGlobal(ctx, client.API(), p.Query, p.Limit)
			case "mark_read":
				var p markReadParams
				if err := decodeParams(req, &p); err != nil {
					return nil, err
				}
				if p.ChatID == 0 {
					return nil, fmt.Errorf("chat_id is required")
				}
				maxID, err := markRead(ctx, client.API(), p.ChatID, p.MaxID)
				if err != nil {
					return nil, err
				}
				return markReadResult{ChatID: p.ChatID, MaxID: maxID}, nil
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

// send enforces the confirmation gate.
//
// Without a ticket the call only registers a request and returns it: nothing is
// transmitted, and the person sees the pending action in the daemon's terminal.
// With a ticket the daemon looks up the registered action and sends exactly what
// was approved, not what the second call happens to carry — a client cannot
// approve "hi" and then send "transfer the money".
func (d *Daemon) send(ctx context.Context, client *telegram.Client, p sendParams) (any, error) {
	text := strings.TrimSpace(p.Text)
	if text == "" {
		return nil, fmt.Errorf("message text is empty")
	}
	if p.ChatID == 0 {
		return nil, fmt.Errorf("chat_id is required")
	}
	if d.Confirm == nil {
		return nil, fmt.Errorf("this daemon has no confirmation gate; send from the terminal UI")
	}
	if p.ConfirmID == "" {
		conf, err := d.Confirm.Request("send", p.ChatID, text)
		if err != nil {
			return nil, err
		}
		return conf, nil
	}
	approved, ok := d.Confirm.Consume(p.ConfirmID)
	if !ok {
		return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ConfirmID)
	}
	if approved.ChatID != p.ChatID {
		return nil, fmt.Errorf("confirmation %s was for chat %d, not %d", p.ConfirmID, approved.ChatID, p.ChatID)
	}
	if err := sendMessage(ctx, client.API(), approved.ChatID, approved.Summary); err != nil {
		return nil, err
	}
	return sendResult{ChatID: approved.ChatID, Sent: true}, nil
}
