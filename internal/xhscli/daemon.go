package xhscli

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
			title := strings.TrimSpace(p.Title)
			desc := strings.TrimSpace(p.Desc)
			if title == "" {
				return nil, fmt.Errorf("title is required")
			}
			if len(p.Media) == 0 {
				return nil, fmt.Errorf("media is required (image or video)")
			}
			target := daemon.TargetFiles(title+"\n"+desc, p.Media)
			if p.ConfirmID == "" {
				conf, err := confirm.Request("xhs_post", target, postSummary(title, desc, p.Media))
				if err != nil {
					return nil, err
				}
				return conf, nil
			}
			approved, ok := confirm.Consume(p.ConfirmID)
			if !ok {
				return nil, fmt.Errorf("confirmation %s is unknown or expired", p.ConfirmID)
			}
			if approved.Kind != "xhs_post" || approved.Target != target {
				return nil, fmt.Errorf("confirmation %s was for a different post", p.ConfirmID)
			}
			posted, err := svc.Post(ctx, title, desc, p.Media)
			if err != nil {
				logf("post: %v", err)
				return nil, err
			}
			logf("post: %s %s", posted.Title, posted.URL)
			return posted, nil
		case "home":
			var p struct {
				Limit int `json:"limit"`
			}
			if len(req.Params) > 0 {
				if err := daemon.DecodeParams(req, &p); err != nil {
					return nil, err
				}
			}
			res, err := svc.Home(ctx, p.Limit)
			if err != nil {
				logf("home: %v", err)
			} else {
				logf("home: %d notes", len(res.Notes))
			}
			return res, err
		case "search":
			var p struct {
				Keyword string `json:"keyword"`
				Limit   int    `json:"limit"`
			}
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			if p.Keyword == "" {
				return nil, fmt.Errorf("keyword is required")
			}
			res, err := svc.Search(ctx, p.Keyword, p.Limit)
			if err != nil {
				logf("search %q: %v", p.Keyword, err)
			} else {
				logf("search %q: %d notes", p.Keyword, len(res.Notes))
			}
			return res, err
		case "note":
			var p struct {
				URL string `json:"url"`
			}
			if err := daemon.DecodeParams(req, &p); err != nil {
				return nil, err
			}
			if p.URL == "" {
				return nil, fmt.Errorf("url is required")
			}
			note, err := svc.Note(ctx, p.URL)
			if err != nil {
				logf("note: %v", err)
			} else {
				logf("note: %s", note.Title)
			}
			return note, err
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
		return nil, fmt.Errorf("xiaohongshu: unknown method %q", req.Method)
	})
}

type postParams struct {
	Title     string   `json:"title"`
	Desc      string   `json:"desc"`
	Media     []string `json:"media,omitempty"`
	ConfirmID string   `json:"confirm_id,omitempty"`
}

type confirmParams struct {
	ID      string `json:"id"`
	Approve bool   `json:"approve"`
}

type importCookiesParams struct {
	Cookies []BrowserCookie `json:"cookies"`
}

func postSummary(title, desc string, media []string) string {
	summary := "post to Xiaohongshu:\ntitle: " + title
	if desc != "" {
		summary += "\ndesc: " + desc
	}
	if len(media) > 0 {
		summary += "\nmedia:\n" + strings.Join(media, "\n")
	}
	return summary
}

// CallOnce dials the daemon, performs one call, and closes.
func CallOnce(ctx context.Context, s State, method string, params, out any) error {
	return daemon.CallOnce(ctx, s, method, params, out)
}
