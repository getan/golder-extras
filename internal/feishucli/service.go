package feishucli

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
	images  map[string]ImageResult

	messagePager *messagePager

	browserErr string
	lastChats  int
	lastFetch  time.Time
}

// NewService wires one Feishu daemon. The browser starts lazily on prepare,
// login, chats, messages or send, so a daemon that only answers status runs
// no Chrome.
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
		ChatCount: s.lastChats,
		URL:       MessengerURL(s.state),
	}
	if !s.lastFetch.IsZero() {
		st.LastFetched = s.lastFetch.Format(time.RFC3339)
	}
	if s.browser == nil {
		st.Message = "browser not started; run `golder-feishu login`"
		if st.URL == "" {
			st.Message = "no messenger URL configured; run `golder-feishu login -url https://<tenant>.feishu.cn/next/messenger/` or set GOLDER_FEISHU_URL"
		}
		if s.browserErr != "" {
			st.BrowserErr = s.browserErr
		}
		return st
	}
	st.Browser = true
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	logged, err := s.browser.LoggedIn(cctx)
	if err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		st.BrowserErr = err.Error()
		st.Message = "browser connection error"
		return st
	}
	st.LoggedIn = logged
	if logged {
		st.Message = "logged in"
	} else {
		st.Message = "not logged in; run `golder-feishu login` or press l in the TUI"
	}
	return st
}

// Prepare starts the browser when needed and puts the tab on the messenger
// URL unless it is on a Feishu login page (an in-progress login is never
// interrupted), then returns the resulting status. The TUI calls it at startup
// so a fresh daemon with a saved Chrome profile restores the signed-in
// messenger instead of reporting "browser not started".
func (s *Service) Prepare(ctx context.Context) (Status, error) {
	if _, err := requireMessengerURL(s.state); err != nil {
		return s.Status(ctx), err
	}
	b, err := s.ensureBrowserPage(ctx)
	if err != nil {
		return s.Status(ctx), err
	}
	if err := b.ensureMessenger(ctx); err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return s.Status(ctx), err
	}
	// Give the SPA a moment to render the messenger view (or redirect to the
	// login page) so the startup status is accurate.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if logged, err := b.LoggedIn(ctx); err == nil && logged {
			break
		}
		if isFeishuLoginPage(b.currentHref(ctx)) {
			break
		}
		select {
		case <-ctx.Done():
			return s.Status(ctx), ctx.Err()
		case <-time.After(domPollInterval):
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
		return nil, fmt.Errorf("start the Feishu browser: %w", err)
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
		return nil, fmt.Errorf("start the Feishu browser: %w", err)
	}
	s.browser = b
	s.browserErr = ""
	return b, nil
}

func (s *Service) dropBrowser() {
	if s.browser != nil {
		_ = s.browser.Close()
	}
	s.browser = nil
	s.messagePager = nil
}

func (s *Service) requireLoggedIn(ctx context.Context, b *Browser) error {
	// The SPA renders the messenger view asynchronously after document load;
	// retry briefly so a navigation followed immediately by chats/messages does
	// not fail on a not-yet-rendered page. Login pages fail fast.
	deadline := time.Now().Add(3 * time.Second)
	for {
		logged, err := b.LoggedIn(ctx)
		if err != nil {
			if isConnectionError(err) {
				s.dropBrowser()
			}
			return err
		}
		if logged {
			return nil
		}
		if isFeishuLoginPage(b.currentHref(ctx)) || !time.Now().Before(deadline) {
			return ErrLoginRequired
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(domPollInterval):
		}
	}
}

var (
	feishuImportVerifyWindow = 45 * time.Second
	feishuImportPollInterval = domPollInterval
)

var errImportVerifyPending = errors.New("imported session is still loading")

type importedLoginBrowser interface {
	LoggedIn(context.Context) (bool, error)
}

// verifyImportedLogin verifies cookies exported from a browser pane by polling
// for the messenger-ready state. It deliberately does not re-navigate: the
// headless SPA and SSO redirect chain can take tens of seconds, and forcing a
// reload would restart the slow load. When the window elapses it returns
// errImportVerifyPending so cookie import can finish as a non-fatal warning.
func (s *Service) verifyImportedLogin(ctx context.Context, b importedLoginBrowser) error {
	deadline := time.Now().Add(feishuImportVerifyWindow)
	var lastErr error
	for {
		logged, logErr := b.LoggedIn(ctx)
		if logErr == nil && logged {
			return nil
		}
		if logErr != nil {
			if isConnectionError(logErr) {
				return logErr
			}
			lastErr = logErr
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
		case <-time.After(feishuImportPollInterval):
		}
	}
}

// requireMessengerAndLogin returns the tab to the messenger page when it is on
// an unrelated page (login pages are left alone), then verifies the messenger
// view is loaded and signed in. Status polling never calls it: Status stays
// read-only and must not navigate while a login is in progress.
func (s *Service) requireMessengerAndLogin(ctx context.Context, b *Browser) error {
	if err := b.ensureMessenger(ctx); err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return err
	}
	return s.requireLoggedIn(ctx, b)
}

// Chats reads the visible conversation list from the messenger page.
func (s *Service) Chats(ctx context.Context) (ChatListResult, error) {
	b, err := s.ensureBrowserPage(ctx)
	if err != nil {
		return ChatListResult{}, err
	}
	if err := s.requireMessengerAndLogin(ctx, b); err != nil {
		return ChatListResult{}, err
	}
	chats, err := b.FetchChats(ctx)
	if err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return ChatListResult{}, err
	}
	s.lastChats = len(chats)
	s.lastFetch = time.Now()
	return ChatListResult{Chats: chats, FetchedAt: s.lastFetch}, nil
}

// Messages resolves one conversation by stable chat_id/name (or legacy index)
// and reads its messages, scrolling the virtualized list to load older history.
func (s *Service) Messages(ctx context.Context, target chatTarget) (MessagesResult, error) {
	return s.MessagesLimit(ctx, target, 0)
}

// MessagesLimit is Messages with an optional maximum message count. Zero uses
// the default (200), and values above the hard limit are clamped to 1000.
func (s *Service) MessagesLimit(ctx context.Context, target chatTarget, limit int) (MessagesResult, error) {
	if target.empty() {
		return MessagesResult{}, fmt.Errorf("one of chat_id, name, or chat_index is required")
	}
	if _, err := normalizeMessagesLimit(limit); err != nil {
		return MessagesResult{}, err
	}
	b, err := s.ensureBrowserPage(ctx)
	if err != nil {
		return MessagesResult{}, err
	}
	if err := s.requireMessengerAndLogin(ctx, b); err != nil {
		return MessagesResult{}, err
	}
	chats, err := b.FetchChats(ctx)
	if err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return MessagesResult{}, err
	}
	chat, err := resolveChat(chats, target)
	if err != nil {
		return MessagesResult{}, err
	}
	messages, err := b.FetchMessagesLimit(ctx, chat, limit)
	if err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return MessagesResult{}, err
	}
	s.lastFetch = time.Now()
	return MessagesResult{
		Chat:      chat.Name,
		ChatID:    chat.ID,
		ChatIndex: chat.Index,
		Messages:  messages,
		FetchedAt: s.lastFetch,
	}, nil
}

type messagePager struct {
	chat     Chat
	history  *messageHistory
	hasOlder bool
}

func (p *messagePager) matches(target chatTarget) bool {
	if p == nil {
		return false
	}
	id := strings.TrimSpace(target.ID)
	name := strings.TrimSpace(target.Name)
	if id != "" || name != "" {
		if id != "" && p.chat.ID != id {
			return false
		}
		if name != "" && p.chat.Name != name {
			return false
		}
		return true
	}
	return target.Index != nil && p.chat.Index == *target.Index
}

// MessagesLatest selects one conversation and returns only its latest visible
// message page. Pager state is kept for MessagesOlder; no other conversation
// is preloaded.
func (s *Service) MessagesLatest(ctx context.Context, target chatTarget) (MessagesResult, error) {
	if target.empty() {
		return MessagesResult{}, fmt.Errorf("one of chat_id, name, or chat_index is required")
	}
	s.messagePager = nil
	b, err := s.ensureBrowserPage(ctx)
	if err != nil {
		return MessagesResult{}, err
	}
	if err := s.requireMessengerAndLogin(ctx, b); err != nil {
		return MessagesResult{}, err
	}
	chats, err := b.FetchChats(ctx)
	if err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return MessagesResult{}, err
	}
	chat, err := resolveChat(chats, target)
	if err != nil {
		return MessagesResult{}, err
	}
	records, hasOlder, err := b.FetchLatestMessages(ctx, chat)
	if err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return MessagesResult{}, err
	}
	if len(records) > defaultMessagesLimit {
		records = records[len(records)-defaultMessagesLimit:]
	}
	pager := &messagePager{chat: chat, history: newMessageHistory(records), hasOlder: hasOlder}
	s.messagePager = pager
	s.lastFetch = time.Now()
	return MessagesResult{
		Chat:      chat.Name,
		ChatID:    chat.ID,
		ChatIndex: chat.Index,
		Messages:  pager.history.finalize(defaultMessagesLimit),
		HasOlder:  hasOlder,
		FetchedAt: s.lastFetch,
	}, nil
}

// MessagesOlder loads one older page for the active paged conversation. It
// never clicks or preloads another conversation.
func (s *Service) MessagesOlder(ctx context.Context, target chatTarget) (MessagesResult, error) {
	if target.empty() {
		return MessagesResult{}, fmt.Errorf("one of chat_id, name, or chat_index is required")
	}
	pager := s.messagePager
	if pager == nil {
		return MessagesResult{}, fmt.Errorf("no conversation has been opened for lazy history")
	}
	if !pager.matches(target) {
		return MessagesResult{}, fmt.Errorf("conversation %s is not the active message page", target.label())
	}
	base := MessagesResult{
		Chat:      pager.chat.Name,
		ChatID:    pager.chat.ID,
		ChatIndex: pager.chat.Index,
		Messages:  []Message{},
		HasOlder:  pager.hasOlder,
	}
	if !pager.hasOlder {
		base.FetchedAt = time.Now()
		return base, nil
	}
	b, err := s.ensureBrowserPage(ctx)
	if err != nil {
		return MessagesResult{}, err
	}
	snapshot, exists, err := b.FetchOlderMessageSnapshot(ctx)
	if err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return MessagesResult{}, err
	}
	if !exists {
		pager.hasOlder = false
		base.HasOlder = false
		base.FetchedAt = time.Now()
		return base, nil
	}
	older := pager.history.mergeOlderPage(snapshot)
	if len(older) == 0 {
		pager.hasOlder = false
		base.HasOlder = false
		base.FetchedAt = time.Now()
		return base, nil
	}
	pager.hasOlder = true
	base.HasOlder = true
	base.Messages = recordsToMessages(older)
	s.lastFetch = time.Now()
	base.FetchedAt = s.lastFetch
	return base, nil
}

// Send resolves one conversation by stable chat_id/name (or legacy index),
// verifies the page title, selects it, and sends the message.
func (s *Service) Send(ctx context.Context, target chatTarget, text string) (Sent, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Sent{}, fmt.Errorf("message text is empty")
	}
	if target.empty() {
		return Sent{}, fmt.Errorf("one of chat_id, name, or chat_index is required")
	}
	b, err := s.ensureBrowserPage(ctx)
	if err != nil {
		return Sent{}, err
	}
	if err := s.requireMessengerAndLogin(ctx, b); err != nil {
		return Sent{}, err
	}
	chats, err := b.FetchChats(ctx)
	if err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return Sent{}, err
	}
	chat, err := resolveChat(chats, target)
	if err != nil {
		return Sent{}, err
	}
	if err := b.SendMessage(ctx, chat, text); err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return Sent{}, err
	}
	return Sent{Chat: chat.Name, ChatID: chat.ID, ChatIndex: chat.Index, Text: text}, nil
}

// Login opens the Feishu login page in an owned visible Chrome window, replacing
// a headless browser when needed. The caller polls Status until the person
// finishes logging in (QR code / password + 2FA).
func (s *Service) Login(ctx context.Context) (Status, error) {
	if _, err := requireMessengerURL(s.state); err != nil {
		return s.Status(ctx), err
	}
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
// the owned Chrome profile, reloads the messenger page and verifies the session.
func (s *Service) ImportCookies(ctx context.Context, cookies []BrowserCookie) (Status, error) {
	if _, err := requireMessengerURL(s.state); err != nil {
		return s.Status(ctx), err
	}
	if len(cookies) == 0 {
		return s.Status(ctx), fmt.Errorf("no cookies to import")
	}
	b, err := s.ensureBrowserPage(ctx)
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
		if isConnectionError(err) {
			s.dropBrowser()
			return s.Status(ctx), fmt.Errorf("verify imported Feishu session: %w", err)
		}
		if errors.Is(err, errImportVerifyPending) {
			return Status{
				Browser:       true,
				Profile:       s.profilePath(),
				ImportPending: true,
				Message:       "login cookies imported; background browser is still loading",
			}, nil
		}
		return s.Status(ctx), fmt.Errorf("verify imported Feishu session: %w", err)
	}
	return s.Status(ctx), nil
}

// Open navigates the tab to another Feishu page.
func (s *Service) Open(ctx context.Context, target string) (Status, error) {
	b, err := s.ensureBrowserPage(ctx)
	if err != nil {
		return Status{}, err
	}
	if err := b.Open(ctx, target); err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return s.Status(ctx), err
	}
	return s.Status(ctx), nil
}

// Dump saves the current page HTML for selector tuning.
func (s *Service) Dump(ctx context.Context, path string) (string, error) {
	b, err := s.ensureBrowserPage(ctx)
	if err != nil {
		return "", err
	}
	out, err := b.DumpHTML(ctx, path)
	if err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return "", err
	}
	return out, nil
}

// Close stops the browser owned by the daemon.
func (s *Service) Close() {
	s.dropBrowser()
}

func isConnectionError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errCDPConnectionClosed) {
		return true
	}
	text := strings.ToLower(err.Error())
	for _, needle := range []string{
		"cdp connection closed",
		"browser is not running",
		"connect to chrome cdp",
		"failed to write msg",
		"failed to acquire lock",
		"use of closed network connection",
		"websocket: close",
	} {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}
