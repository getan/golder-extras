package xcli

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
		case "post":
			var p postParams
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			text := strings.TrimSpace(p.Text)
			if text == "" && len(p.Media) == 0 {
				return nil, fmt.Errorf("text or media is required")
			}
			target := daemon.TargetFiles(text, p.Media)
			if p.ConfirmID == "" {
				conf, err := confirm.Request("x_post", target, postSummary(text, p.Media))
				if err != nil {
					return nil, err
				}
				return conf, nil
			}
			approved, ok := confirm.Consume(p.ConfirmID)
			if !ok {
				return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ConfirmID)
			}
			if approved.Kind != "x_post" || approved.Target != target {
				return nil, fmt.Errorf("confirmation %s was for a different post", p.ConfirmID)
			}
			posted, err := svc.Post(ctx, text, p.Media)
			if err != nil {
				logf("post: %v", err)
				return nil, err
			}
			logf("post: %s", posted.URL)
			return posted, nil
		case "reply":
			var p replyParams
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			p.URL = strings.TrimSpace(p.URL)
			text := strings.TrimSpace(p.Text)
			if p.URL == "" {
				return nil, fmt.Errorf("url is required")
			}
			if text == "" && len(p.Media) == 0 {
				return nil, fmt.Errorf("text or media is required")
			}
			if _, err := replyTargetID(p.URL); err != nil {
				return nil, err
			}
			target := daemon.TargetFiles(p.URL+"\n"+text, p.Media)
			if p.ConfirmID == "" {
				conf, err := confirm.Request("x_reply", target, replySummary(p.URL, text, p.Media))
				if err != nil {
					return nil, err
				}
				return conf, nil
			}
			approved, ok := confirm.Consume(p.ConfirmID)
			if !ok {
				return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ConfirmID)
			}
			if approved.Kind != "x_reply" || approved.Target != target {
				return nil, fmt.Errorf("confirmation %s was for a different reply", p.ConfirmID)
			}
			posted, err := svc.Reply(ctx, p.URL, text, p.Media)
			if err != nil {
				logf("reply: %v", err)
				return nil, err
			}
			logf("reply: %s", posted.URL)
			return posted, nil
		case "home":
			var p struct {
				Limit int    `json:"limit"`
				Tab   string `json:"tab,omitempty"`
			}
			if len(req.Params) > 0 {
				if err := daemon.DecodeParams(req, &p); err != nil {
					return nil, err
				}
			}
			if p.Tab != "" && p.Tab != "for-you" {
				return nil, fmt.Errorf("unsupported timeline tab %q (only \"for-you\")", p.Tab)
			}
			res, err := svc.Home(ctx, p.Limit)
			if err != nil {
				logf("home: %v", err)
			} else {
				logf("home: %d posts", len(res.Posts))
			}
			return res, err
		case "replies":
			var p repliesParams
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			p.URL = strings.TrimSpace(p.URL)
			if p.URL == "" {
				return nil, fmt.Errorf("url is required")
			}
			if _, err := replyTargetID(p.URL); err != nil {
				return nil, err
			}
			if p.Limit <= 0 {
				p.Limit = 20
			}
			if p.Limit > 100 {
				p.Limit = 100
			}
			res, err := svc.Replies(ctx, p.URL, p.Limit)
			if err != nil {
				logf("replies: %v", err)
			} else {
				logf("replies: %d replies", len(res.Replies))
			}
			return res, err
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
		case "shutdown":
			if d.Shutdown != nil {
				d.Shutdown()
			}
			return map[string]bool{"ok": true}, nil
		}
		return nil, fmt.Errorf("x: unknown method %q", req.Method)
	})
}

type postParams struct {
	Text      string   `json:"text"`
	Media     []string `json:"media,omitempty"`
	ConfirmID string   `json:"confirm_id,omitempty"`
}

type replyParams struct {
	URL       string   `json:"url"`
	Text      string   `json:"text"`
	Media     []string `json:"media,omitempty"`
	ConfirmID string   `json:"confirm_id,omitempty"`
}

type repliesParams struct {
	URL   string `json:"url"`
	Limit int    `json:"limit,omitempty"`
}

type confirmParams struct {
	ID      string `json:"id"`
	Approve bool   `json:"approve"`
}

type importCookiesParams struct {
	Cookies []BrowserCookie `json:"cookies"`
}

func postSummary(text string, media []string) string {
	summary := "post to X:\n" + text
	if len(media) > 0 {
		summary += "\nmedia:\n" + strings.Join(media, "\n")
	}
	return summary
}

func replySummary(url, text string, media []string) string {
	summary := "reply to X post:\n" + url + "\n\ntext:\n" + text
	if len(media) > 0 {
		summary += "\nmedia:\n" + strings.Join(media, "\n")
	}
	return summary
}

// CallOnce dials the daemon, performs one call, and closes.
func CallOnce(ctx context.Context, s State, method string, params, out any) error {
	return daemon.CallOnce(ctx, s, method, params, out)
}
