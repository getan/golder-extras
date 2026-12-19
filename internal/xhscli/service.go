package xhscli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// Service owns the browser and answers the daemon's RPC methods.
type Service struct {
	state   State
	logf    func(string, ...any)
	browser *Browser

	browserErr string
	lastNotes  int
	lastFetch  time.Time
}

// NewService wires one Xiaohongshu daemon. The browser starts lazily on login,
// home or search, so a daemon that only answers status runs no Chrome window.
func NewService(state State, logf func(string, ...any)) *Service {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	return &Service{state: state, logf: logf}
}

func (s *Service) profilePath() string {
	if s.browser != nil {
		return s.browser.Profile()
	}
	return filepath.Join(s.state.Dir, "chrome-profile")
}

// Status reports the local session and browser state without starting Chrome.
func (s *Service) Status(ctx context.Context) Status {
	st := Status{
		Profile:   s.profilePath(),
		NoteCount: s.lastNotes,
	}
	if !s.lastFetch.IsZero() {
		st.LastFetched = s.lastFetch.Format(time.RFC3339)
	}
	if s.browser == nil {
		st.Message = "browser not started; run `golder-xhs login`"
		if s.browserErr != "" {
			st.BrowserErr = s.browserErr
		}
		return st
	}
	st.Browser = true
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	logged, err := s.browser.LoggedIn(cctx)
	if err != nil {
		st.BrowserErr = err.Error()
		st.Message = "browser connection error"
		return st
	}
	st.LoggedIn = logged
	if logged {
		st.Message = "logged in"
	} else {
		st.Message = "not logged in; run `golder-xhs login`"
	}
	return st
}

func (s *Service) ensureBrowser(ctx context.Context) (*Browser, error) {
	if s.browser != nil {
		return s.browser, nil
	}
	b, err := NewBrowser(ctx, s.state, s.logf)
	if err != nil {
		s.browserErr = err.Error()
		return nil, fmt.Errorf("start the Xiaohongshu browser: %w", err)
	}
	s.browser = b
	s.browserErr = ""
	return b, nil
}

// ensureBrowserHeaded ensures the visible Chrome window is available for
// explicit interactive login. Normal daemon work uses headless Chrome.
func (s *Service) ensureBrowserHeaded(ctx context.Context) (*Browser, error) {
	if s.browser != nil && !s.browser.headless {
		return s.browser, nil
	}
	if s.browser != nil {
		s.dropBrowser()
	}
	b, err := NewBrowserHeaded(ctx, s.state, s.logf)
	if err == nil && b.headless {
		// A leftover headless process was reused; relaunch a visible window.
		_ = b.Close()
		b, err = NewBrowserHeaded(ctx, s.state, s.logf)
	}
	if err != nil {
		s.browserErr = err.Error()
		return nil, fmt.Errorf("start the Xiaohongshu browser: %w", err)
	}
	s.browser = b
	s.browserErr = ""
	return b, nil
}

var (
	xhsImportVerifyWindow = 30 * time.Second
	xhsImportVerifyPoll   = 200 * time.Millisecond
)

var errImportVerifyPending = errors.New("imported session is still loading")

func waitForImportLogin(ctx context.Context, window, poll time.Duration, loggedIn func(context.Context) (bool, error)) error {
	deadline := time.Now().Add(window)
	var lastErr error
	for {
		logged, err := loggedIn(ctx)
		if err == nil && logged {
			return nil
		}
		if err != nil {
			if isConnectionError(err) {
				return err
			}
			lastErr = err
		}
		if !time.Now().Before(deadline) {
			if lastErr != nil {
				return fmt.Errorf("%w: %v", errImportVerifyPending, lastErr)
			}
			return errImportVerifyPending
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(poll):
		}
	}
}

func (s *Service) verifyImportedLogin(ctx context.Context, b *Browser) error {
	err := waitForImportLogin(ctx, xhsImportVerifyWindow, xhsImportVerifyPoll, b.LoggedIn)
	if isConnectionError(err) {
		s.dropBrowser()
	}
	return err
}

func (s *Service) dropBrowser() {
	if s.browser != nil {
		_ = s.browser.Close()
	}
	s.browser = nil
}

// Home captures the explore/homefeed timeline from the browser.
func (s *Service) Home(ctx context.Context, limit int) (FeedResult, error) {
	b, err := s.ensureBrowser(ctx)
	if err != nil {
		return FeedResult{}, err
	}
	notes, err := b.FetchHome(ctx, limit)
	if err != nil {
		if !errors.Is(err, ErrLoginRequired) && isConnectionError(err) {
			s.dropBrowser()
		}
		return FeedResult{}, err
	}
	s.lastNotes = len(notes)
	s.lastFetch = time.Now()
	return FeedResult{Notes: notes, Tab: "explore", FetchedAt: s.lastFetch}, nil
}

// Search captures the notes for one search keyword.
func (s *Service) Search(ctx context.Context, keyword string, limit int) (FeedResult, error) {
	b, err := s.ensureBrowser(ctx)
	if err != nil {
		return FeedResult{}, err
	}
	notes, err := b.Search(ctx, keyword, limit)
	if err != nil {
		if !errors.Is(err, ErrLoginRequired) && isConnectionError(err) {
			s.dropBrowser()
		}
		return FeedResult{}, err
	}
	s.lastNotes = len(notes)
	s.lastFetch = time.Now()
	return FeedResult{Notes: notes, Tab: "search:" + keyword, FetchedAt: s.lastFetch}, nil
}

// Note loads the full detail page for one note, including its complete text.
func (s *Service) Note(ctx context.Context, url string) (Note, error) {
	b, err := s.ensureBrowser(ctx)
	if err != nil {
		return Note{}, err
	}
	note, err := b.FetchNote(ctx, url)
	if err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return Note{}, err
	}
	return note, nil
}

// Post publishes an image or video note through the Xiaohongshu creator API.
func (s *Service) Post(ctx context.Context, title, desc string, media []string) (Posted, error) {
	b, err := s.ensureBrowser(ctx)
	if err != nil {
		return Posted{}, err
	}
	posted, err := b.CreatorPost(ctx, title, desc, media)
	if err != nil {
		if !errors.Is(err, ErrLoginRequired) && isConnectionError(err) {
			s.dropBrowser()
		}
		return Posted{}, err
	}
	return posted, nil
}

// Login opens the Xiaohongshu login page in an owned visible Chrome window,
// replacing a headless browser when needed. The caller polls Status until the
// person completes the login (including QR scan).
func (s *Service) Login(ctx context.Context) (Status, error) {
	b, err := s.ensureBrowserHeaded(ctx)
	if err != nil {
		return Status{Profile: s.profilePath(), BrowserErr: s.browserErr}, err
	}
	if err := b.Login(ctx); err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return s.Status(ctx), err
	}
	return s.Status(ctx), nil
}

// ImportCookies copies cookies exported from an interactive browser pane into
// the owned Chrome profile and verifies the imported Xiaohongshu session.
func (s *Service) ImportCookies(ctx context.Context, cookies []BrowserCookie) (Status, error) {
	if len(cookies) == 0 {
		return s.Status(ctx), fmt.Errorf("no cookies to import")
	}
	b, err := s.ensureBrowser(ctx)
	if err != nil {
		return Status{Profile: s.profilePath(), BrowserErr: s.browserErr}, err
	}
	if err := b.ImportCookies(ctx, cookies); err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return s.Status(ctx), err
	}
	if err := s.verifyImportedLogin(ctx, b); err != nil {
		if errors.Is(err, errImportVerifyPending) {
			return Status{
				Browser:       true,
				Profile:       s.profilePath(),
				ImportPending: true,
				Message:       "login cookies imported; background browser is still loading",
			}, nil
		}
		return s.Status(ctx), fmt.Errorf("verify imported Xiaohongshu session: %w", err)
	}
	return s.Status(ctx), nil
}

// Open navigates the timeline tab to one Xiaohongshu note URL.
func (s *Service) Open(ctx context.Context, url string) (Status, error) {
	b, err := s.ensureBrowser(ctx)
	if err != nil {
		return Status{}, err
	}
	if err := b.Open(ctx, url); err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return s.Status(ctx), err
	}
	return s.Status(ctx), nil
}

// Close stops the browser owned by the daemon.
func (s *Service) Close() {
	s.dropBrowser()
}

func isConnectionError(err error) bool {
	if err == nil {
		return false
	}
	text := err.Error()
	return strings.Contains(text, "CDP connection closed") ||
		strings.Contains(text, "browser is not running") ||
		strings.Contains(text, "connect to Chrome CDP")
}
