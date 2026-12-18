package feishucli

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/getan/golder-extras/internal/daemon"
)

// Daemon owns the service and serves one authenticated Unix socket.
type Daemon struct {
	State    State
	Confirm  *Confirmer
	Shutdown func()
}

// Run connects and serves until ctx is cancelled or shutdown is requested.
func (d Daemon) Run(ctx context.Context, logf func(string, ...any)) error {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	svc := NewService(d.State, logf)
	defer svc.Close()
	confirm := d.Confirm
	if confirm == nil {
		confirm = NewConfirmer()
	}

	var mu sync.Mutex
	return daemon.Serve(ctx, d.State, func(ctx context.Context, req daemon.Request) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		switch req.Method {
		case "version":
			return Version, nil
		case "status":
			return svc.Status(ctx), nil
		case "prepare":
			st, err := svc.Prepare(ctx)
			if err != nil {
				logf("prepare: %v", err)
			}
			return st, err
		case "login":
			return svc.Login(ctx)
		case "import_cookies":
			var p importCookiesParams
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			st, err := svc.ImportCookies(ctx, p.Cookies)
			if err != nil {
				logf("import_cookies: %v", err)
			}
			return st, err
		case "confirmations":
			out := confirm.Pending()
			if out == nil {
				out = []Confirmation{}
			}
			return out, nil
		case "confirm":
			var p confirmParams
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			if p.Approve {
				if !confirm.Approve(p.ID) {
					return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ID)
				}
			} else if !confirm.Deny(p.ID) {
				return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ID)
			}
			return map[string]bool{"ok": true}, nil
		case "chats":
			res, err := svc.Chats(ctx)
			if err != nil {
				logf("chats: %v", err)
			} else {
				logf("chats: %d", len(res.Chats))
			}
			return res, err
		case "messages":
			var p chatParams
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			target := p.target()
			if target.empty() {
				return nil, fmt.Errorf("one of chat_id, name, or chat_index is required")
			}
			res, err := svc.MessagesLimit(ctx, target, p.Limit)
			if err != nil {
				logf("messages %s: %v", target.label(), err)
			} else {
				logf("messages %s: %d", target.label(), len(res.Messages))
			}
			return res, err
		case "messages_latest", "messages_older":
			var p chatParams
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			target := p.target()
			if target.empty() {
				return nil, fmt.Errorf("one of chat_id, name, or chat_index is required")
			}
			var res MessagesResult
			var err error
			if req.Method == "messages_latest" {
				res, err = svc.MessagesLatest(ctx, target)
			} else {
				res, err = svc.MessagesOlder(ctx, target)
			}
			if err != nil {
				logf("%s %s: %v", req.Method, target.label(), err)
			} else {
				logf("%s %s: %d (has_older=%v)", req.Method, target.label(), len(res.Messages), res.HasOlder)
			}
			return res, err
		case "image":
			var p imageParams
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			res, err := svc.Image(ctx, p.URL)
			if err != nil {
				logf("image: %v", err)
			} else {
				logf("image: %dx%d", res.Width, res.Height)
			}
			return res, err
		case "send":
			var p sendParams
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			text := strings.TrimSpace(p.Text)
			if text == "" {
				return nil, fmt.Errorf("text is required")
			}
			target := p.target()
			if target.empty() {
				return nil, fmt.Errorf("one of chat_id, name, or chat_index is required")
			}
			if p.Direct {
				sent, err := svc.Send(ctx, target, text)
				if err != nil {
					logf("send: %v", err)
					return nil, err
				}
				logf("send: %s sent", target.label())
				return sent, nil
			}
			confirmTarget := daemon.TargetText(target.key() + "\n" + text)
			if p.ConfirmID == "" {
				conf, err := confirm.Request("feishu_send", confirmTarget,
					fmt.Sprintf("send Feishu message to %s:\n%s", target.label(), text))
				if err != nil {
					return nil, err
				}
				return conf, nil
			}
			approved, ok := confirm.Consume(p.ConfirmID)
			if !ok {
				return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ConfirmID)
			}
			if approved.Kind != "feishu_send" || approved.Target != confirmTarget {
				return nil, fmt.Errorf("confirmation %s was for a different message", p.ConfirmID)
			}
			sent, err := svc.Send(ctx, target, text)
			if err != nil {
				logf("send: %v", err)
				return nil, err
			}
			logf("send: %s sent", target.label())
			return sent, nil
		case "open":
			var p struct {
				URL string `json:"url"`
			}
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			if p.URL == "" {
				return nil, fmt.Errorf("url is required")
			}
			return svc.Open(ctx, p.URL)
		case "dump":
			var p struct {
				Path string `json:"path"`
			}
			if len(req.Params) > 0 {
				if err := daemon.DecodeParams(req, &p); err != nil {
					return nil, err
				}
			}
			out, err := svc.Dump(ctx, p.Path)
			if err != nil {
				return nil, err
			}
			return map[string]string{"path": out}, nil
		case "shutdown":
			if d.Shutdown != nil {
				d.Shutdown()
			}
			return map[string]bool{"ok": true}, nil
		}
		return nil, fmt.Errorf("feishu: unknown method %q", req.Method)
	})
}

type chatParams struct {
	ChatIndex *int   `json:"chat_index,omitempty"`
	ChatID    string `json:"chat_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

func (p chatParams) target() chatTarget {
	return chatTarget{Index: p.ChatIndex, ID: p.ChatID, Name: p.Name}
}

type imageParams struct {
	URL string `json:"url"`
}

type sendParams struct {
	ChatIndex *int   `json:"chat_index,omitempty"`
	ChatID    string `json:"chat_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Text      string `json:"text"`
	ConfirmID string `json:"confirm_id,omitempty"`
	Direct    bool   `json:"direct,omitempty"`
}

func (p sendParams) target() chatTarget {
	return chatTarget{Index: p.ChatIndex, ID: p.ChatID, Name: p.Name}
}

type confirmParams struct {
	ID      string `json:"id"`
	Approve bool   `json:"approve"`
}

type importCookiesParams struct {
	Cookies []BrowserCookie `json:"cookies"`
}

// CallOnce dials the daemon, performs one call, and closes.
func CallOnce(ctx context.Context, s State, method string, params, out any) error {
	return daemon.CallOnce(ctx, s, method, params, out)
}
