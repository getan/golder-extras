package xcli

import (
	"context"
	"errors"
	"fmt"
	"os"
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
	lastPosts  int
	lastFetch  time.Time
}

// NewService wires one X daemon. The browser starts lazily on login or home,
// so a daemon that is only answering status runs no Chrome window.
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
		PostCount: s.lastPosts,
	}
	if !s.lastFetch.IsZero() {
		st.LastFetched = s.lastFetch.Format(time.RFC3339)
	}
	if s.browser == nil {
		st.Message = "browser not started; run `golder-x login`"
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
		st.Message = "not logged in; run `golder-x login`"
	}
	return st
}

// Prepare starts the headless browser when a persistent profile exists so a
// fresh daemon after a restart restores the saved X session from its
// auth_token cookie instead of reporting logged out. Without a profile it
// leaves Chrome closed so first-run status/login can still show guidance.
func (s *Service) Prepare(ctx context.Context) (Status, error) {
	if _, err := os.Stat(s.profilePath()); err != nil {
		return s.Status(ctx), nil
	}
	b, err := s.ensureBrowserPage(ctx)
	if err != nil {
		return s.Status(ctx), err
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		logged, loginErr := b.LoggedIn(ctx)
		if loginErr == nil && logged {
			break
		}
		if loginErr != nil && isConnectionError(loginErr) {
			s.dropBrowser()
			return s.Status(ctx), loginErr
		}
		if !time.Now().Before(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return s.Status(ctx), ctx.Err()
		case <-time.After(xImportVerifyPoll):
		}
	}
	return s.Status(ctx), nil
}

func (s *Service) ensureBrowser(ctx context.Context) (*Browser, error) {
	if s.browser != nil {
		return s.browser, nil
	}
	b, err := NewBrowser(ctx, s.state, s.logf)
	if err != nil {
		s.browserErr = err.Error()
		return nil, fmt.Errorf("start the X browser: %w", err)
	}
	s.browser = b
	s.browserErr = ""
	return b, nil
}

// ensureBrowserPage ensures a browser and a usable CDP page target. If page
// setup fails with a connection error, the broken browser is dropped and a
// fresh one is retried once so a stuck CDP WebSocket can self-heal.
func (s *Service) ensureBrowserPage(ctx context.Context) (*Browser, error) {
	return s.ensureBrowserPageWith(ctx, s.ensureBrowser)
}

func (s *Service) ensureBrowserPageWith(ctx context.Context, ensure func(context.Context) (*Browser, error)) (*Browser, error) {
	b, err := ensure(ctx)
	if err != nil {
		return nil, err
	}
	if err := b.ensurePage(ctx); err == nil {
		return b, nil
	} else if !isConnectionError(err) {
		return nil, err
	}
	s.dropBrowser()
	b, err = ensure(ctx)
	if err != nil {
		return nil, err
	}
	if err := b.ensurePage(ctx); err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return nil, err
	}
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
		return nil, fmt.Errorf("start the X browser: %w", err)
	}
	s.browser = b
	s.browserErr = ""
	return b, nil
}

var (
	xImportVerifyWindow = 30 * time.Second
	xImportVerifyPoll   = 200 * time.Millisecond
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
	err := waitForImportLogin(ctx, xImportVerifyWindow, xImportVerifyPoll, b.LoggedIn)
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

// Home captures the For You timeline from the logged-in browser.
func (s *Service) Home(ctx context.Context, limit int) (HomeResult, error) {
	b, err := s.ensureBrowser(ctx)
	if err != nil {
		return HomeResult{}, err
	}
	posts, err := b.FetchHome(ctx, limit)
	if err != nil {
		if !errors.Is(err, ErrLoginRequired) {
			if isConnectionError(err) {
				s.dropBrowser()
			}
		}
		return HomeResult{}, err
	}
	s.lastPosts = len(posts)
	s.lastFetch = time.Now()
	return HomeResult{Posts: posts, Tab: "for-you", FetchedAt: s.lastFetch}, nil
}

// Post publishes one post through the logged-in browser, with optional media.
func (s *Service) Post(ctx context.Context, text string, media []string) (Posted, error) {
	b, err := s.ensureBrowser(ctx)
	if err != nil {
		return Posted{}, err
	}
	posted, err := b.Post(ctx, text, media)
	if err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return Posted{}, err
	}
	return posted, nil
}

// Reply publishes a reply to one X post through the logged-in browser.
func (s *Service) Reply(ctx context.Context, targetURL, text string, media []string) (Posted, error) {
	b, err := s.ensureBrowser(ctx)
	if err != nil {
		return Posted{}, err
	}
	posted, err := b.Reply(ctx, targetURL, text, media)
	if err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return Posted{}, err
	}
	return posted, nil
}

// Replies reads the replies under any accessible X post URL.
func (s *Service) Replies(ctx context.Context, targetURL string, limit int) (RepliesResult, error) {
	b, err := s.ensureBrowser(ctx)
	if err != nil {
		return RepliesResult{}, err
	}
	res, err := b.FetchReplies(ctx, targetURL, limit)
	if err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return RepliesResult{}, err
	}
	return res, nil
}

// Login opens x.com/login in an owned visible Chrome window, replacing a
// headless browser when needed. The caller polls Status until the person
// completes the login (including 2FA).
func (s *Service) Login(ctx context.Context) (Status, error) {
	b, err := s.ensureBrowserPageWith(ctx, s.ensureBrowserHeaded)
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
// the owned Chrome profile and verifies the imported X session.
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
		return s.Status(ctx), fmt.Errorf("verify imported X session: %w", err)
	}
	return s.Status(ctx), nil
}

// Open navigates the timeline tab to one X post URL.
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
