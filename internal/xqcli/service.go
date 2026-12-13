package xqcli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/getan/golder-extras/internal/daemon"
	"github.com/getan/golder-extras/internal/xqapi"
)

// Service is what the daemon exposes: the client plus the confirmation gate.
type Service struct {
	client  *xqapi.Client
	confirm *daemon.Confirmer
	state   State
}

// Status is the account and session state the UI and MCP show.
type Status struct {
	LoggedIn   bool   `json:"logged_in"`
	HasSession bool   `json:"has_session"`
	UserID     string `json:"user_id,omitempty"`
	UpdatedAt  string `json:"updated_at,omitempty"`
}

// status reports what the session can do. The client is the authority: it also
// holds the anonymous token it bootstrapped, which never reaches the cookie
// file. No request is made here, so a broken network never reads as "signed
// out".
func (s *Service) status() Status {
	var st Status
	st.HasSession = s.client.HasSession()
	st.LoggedIn = s.client.LoggedIn()
	if u := cookieValue(s.cookieString(), "u"); u != "" {
		st.UserID = u
	}
	if info, err := s.stateInfo(); err == nil {
		st.UpdatedAt = info
	}
	return st
}

func (s *Service) stateInfo() (string, error) {
	b, err := readFile(s.state.Session)
	if err != nil {
		return "", err
	}
	var v struct {
		UpdatedAt string `json:"updated_at"`
	}
	if json.Unmarshal(b, &v) != nil {
		return "", fmt.Errorf("decode state")
	}
	return v.UpdatedAt, nil
}

// readFile is os.ReadFile with the error kept out of the call sites that only
// want "is there a cookie".
func readFile(path string) ([]byte, error) { return os.ReadFile(path) }

func cookieValue(raw, name string) string {
	for _, part := range strings.Split(raw, ";") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, name+"=") {
			return strings.TrimPrefix(part, name+"=")
		}
	}
	return ""
}

func (s *Service) cookieString() string {
	b, err := readFile(s.state.Session)
	if err != nil {
		return ""
	}
	return xqapi.CookieFromFile(b)
}

// Quote returns one instrument.
func (s *Service) Quote(ctx context.Context, symbol string) (xqapi.Quote, error) {
	return s.client.Quote(ctx, symbol)
}

// Quotes returns a batch, preserving the requested order.
func (s *Service) Quotes(ctx context.Context, symbols []string) ([]xqapi.Quote, error) {
	got, err := s.client.BatchQuote(ctx, symbols)
	if err != nil {
		return nil, err
	}
	bySymbol := make(map[string]xqapi.Quote, len(got))
	for _, q := range got {
		bySymbol[q.Symbol] = q
	}
	out := make([]xqapi.Quote, 0, len(symbols))
	for _, sym := range symbols {
		norm := xqapi.NormalizeSymbol(sym)
		if q, ok := bySymbol[norm]; ok {
			out = append(out, q)
			continue
		}
		out = append(out, xqapi.Quote{Symbol: norm})
	}
	return out, nil
}

// Kline returns bars for one symbol.
func (s *Service) Kline(ctx context.Context, symbol, period string, count int) ([]xqapi.Candle, error) {
	return s.client.Kline(ctx, symbol, period, count)
}

// Search resolves a name or code.
func (s *Service) Search(ctx context.Context, query string, limit int) ([]xqapi.SymbolHit, error) {
	return s.client.Search(ctx, query, limit)
}

// WatchGroups lists 自选 groups.
func (s *Service) WatchGroups(ctx context.Context) ([]xqapi.WatchGroup, error) {
	return s.client.WatchGroups(ctx)
}

// WatchItems lists one group's symbols.
func (s *Service) WatchItems(ctx context.Context, pid int64) ([]xqapi.WatchItem, error) {
	return s.client.WatchItems(ctx, pid)
}

// Cube returns one 组合's live net value.
func (s *Service) Cube(ctx context.Context, symbol string) (xqapi.Cube, error) {
	return s.client.CubeQuote(ctx, symbol)
}

// HotCubes lists 组合广场's ranking so a person can discover a 组合 without
// already knowing its ZH code.
func (s *Service) HotCubes(ctx context.Context, profit string, limit int) ([]xqapi.HotCube, error) {
	return s.client.HotCubes(ctx, profit, limit)
}

// Holdings returns one 组合's positions.
func (s *Service) Holdings(ctx context.Context, symbol string) ([]xqapi.Holding, error) {
	return s.client.Holdings(ctx, symbol)
}

// Timeline returns 关注动态 by default, 热门 when signed out.
func (s *Service) Timeline(ctx context.Context, limit int) ([]xqapi.Status, error) {
	if s.status().LoggedIn {
		list, err := s.client.FollowingTimeline(ctx, limit)
		if err == nil && len(list) > 0 {
			return list, nil
		}
	}
	return s.client.HotTimeline(ctx, limit)
}

// TimelinePage returns one page of a named feed, with the cursor needed to
// load the next one. An empty source keeps the old behaviour: 关注 when signed
// in, 热门 otherwise. maxID (or, for page-numbered feeds, the page) zero
// starts at the newest page.
func (s *Service) TimelinePage(ctx context.Context, source string, maxID int64, limit int) (xqapi.FeedPage, error) {
	if source == "" {
		if s.status().LoggedIn {
			page, err := s.client.FollowingTimelinePage(ctx, limit, maxID)
			if err == nil && len(page.Statuses) > 0 {
				return page, nil
			}
		}
		return s.client.HotTimelinePage(ctx, limit, maxID)
	}
	src, err := xqapi.ParseFeedSource(source)
	if err != nil {
		return xqapi.FeedPage{}, err
	}
	if src.NeedsLogin() && !s.status().LoggedIn {
		return xqapi.FeedPage{}, fmt.Errorf("xueqiu: 关注 needs a signed-in session; run `golder-xueqiu login`")
	}
	return s.client.FeedPageOf(ctx, src, limit, maxID)
}

// UserTimeline returns one person's posts.
func (s *Service) UserTimeline(ctx context.Context, userID int64, limit int) ([]xqapi.Status, error) {
	return s.client.UserTimeline(ctx, userID, limit)
}

// Status returns one post with its full text. The page path needs the author's
// user id as well as the status id.
func (s *Service) Status(ctx context.Context, userID, id int64) (xqapi.Status, error) {
	return s.client.StatusByID(ctx, userID, id)
}

// Post is gated: the first call only registers a ticket.
func (s *Service) Post(ctx context.Context, text, confirmID string) (any, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("post text is empty")
	}
	return s.gated(ctx, "post", 0, text, confirmID, func() (any, error) {
		return s.client.Post(ctx, text)
	})
}

// Comment is gated the same way.
func (s *Service) Comment(ctx context.Context, statusID int64, text, confirmID string) (any, error) {
	text = strings.TrimSpace(text)
	if text == "" || statusID == 0 {
		return nil, fmt.Errorf("status_id and text are required")
	}
	return s.gated(ctx, "comment", statusID, text, confirmID, func() (any, error) {
		if err := s.client.Comment(ctx, statusID, text); err != nil {
			return nil, err
		}
		return map[string]any{"status_id": statusID, "commented": true}, nil
	})
}

// Like is gated too: a like is visible to other people.
func (s *Service) Like(ctx context.Context, statusID int64, confirmID string) (any, error) {
	if statusID == 0 {
		return nil, fmt.Errorf("status_id is required")
	}
	return s.gated(ctx, "like", statusID, fmt.Sprintf("like status %d", statusID), confirmID, func() (any, error) {
		if err := s.client.Like(ctx, statusID); err != nil {
			return nil, err
		}
		return map[string]any{"status_id": statusID, "liked": true}, nil
	})
}

// gated implements the shared confirmation flow: request a ticket, then (after
// a person approves it in the daemon's terminal) consume it and run the write.
func (s *Service) gated(_ context.Context, kind string, target int64, summary, confirmID string, run func() (any, error)) (any, error) {
	if s.confirm == nil {
		return nil, fmt.Errorf("this daemon has no confirmation gate")
	}
	if confirmID == "" {
		conf, err := s.confirm.Request(kind, target, summary)
		if err != nil {
			return nil, err
		}
		return conf, nil
	}
	approved, ok := s.confirm.Consume(confirmID)
	if !ok {
		return nil, fmt.Errorf("confirmation %s is unknown, unapproved or expired", confirmID)
	}
	if approved.Kind != kind || (target != 0 && approved.Target != target) {
		return nil, fmt.Errorf("confirmation %s was for %s %d", confirmID, approved.Kind, approved.Target)
	}
	return run()
}

// sortedSymbols is a small helper the TUI uses to keep a stable order.
func sortedSymbols(items []xqapi.WatchItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.Symbol)
	}
	sort.Strings(out)
	return out
}
