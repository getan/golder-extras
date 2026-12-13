package wbcli

import (
	"context"
	"fmt"

	"github.com/getan/golder-extras/internal/wbapi"
)

// Service is what the daemon exposes: the client plus a status view.
type Service struct {
	client *wbapi.Client
}

// Status is the session state the TUI and the MCP adapter report.
type Status struct {
	LoggedIn bool   `json:"logged_in"`
	UserID   string `json:"user_id,omitempty"`
	Name     string `json:"name,omitempty"`
	Visitor  bool   `json:"visitor"`
}

// status is a local fact: no request is made, so a broken network never reads
// as "signed out".
func (s *Service) status() Status {
	a := s.client.Account()
	return Status{
		LoggedIn: a.LoggedIn, UserID: a.UserID, Name: a.Name,
		Visitor: !a.LoggedIn,
	}
}

// HotFeed returns one page of 推荐, the feed the home page opens on.
func (s *Service) HotFeed(ctx context.Context, count int, maxID int64) (wbapi.FeedPage, error) {
	return s.client.HotTimelinePage(ctx, count, maxID)
}

// HotSearch returns the 热搜 list.
func (s *Service) HotSearch(ctx context.Context) ([]wbapi.HotWord, error) {
	return s.client.HotSearch(ctx)
}

// SetCookie installs a pasted session and records who it belongs to.
func (s *Service) SetCookie(ctx context.Context, raw string) (Status, error) {
	if raw == "" {
		return Status{}, fmt.Errorf("weibo: empty cookie")
	}
	prev := s.client.RawCookie()
	s.client.SetCookie(raw)
	a := s.client.VerifyLogin(ctx)
	if !a.LoggedIn {
		// The site rejected this cookie (the QR flow can yield a passport
		// session weibo.com still treats as a visitor). Keeping it would make
		// even the feeds come back empty, so fall back to a clean visitor
		// session rather than leaving a broken login in place.
		if err := s.client.ResetVisitor(ctx); err != nil {
			if prev != "" {
				s.client.SetCookie(prev)
			}
			_ = s.client.Save()
		}
		return s.status(), nil
	}
	s.client.SetAccount(a)
	if err := s.client.Save(); err != nil {
		return Status{}, err
	}
	return s.status(), nil
}
