package xhscli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"
)

const captureTimeout = 22 * time.Second

// FetchHome opens the explore page and captures the homefeed API responses
// while the real page scrolls. Signing stays in the page; this only reads what
// the browser already received.
func (b *Browser) FetchHome(ctx context.Context, limit int) ([]Note, error) {
	return b.captureTimeline(ctx, exploreURL, limit, isHomefeedResponse, "home")
}

// Search opens the search results page for keyword and captures its note
// responses while scrolling.
func (b *Browser) Search(ctx context.Context, keyword string, limit int) ([]Note, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, fmt.Errorf("search keyword is empty")
	}
	page := "https://www.xiaohongshu.com/search_result?keyword=" + url.QueryEscape(keyword) +
		"&source=web_explore_feed"
	return b.captureTimeline(ctx, page, limit, isSearchResponse, "search")
}

func (b *Browser) captureTimeline(ctx context.Context, page string, limit int, match func(string) bool, what string) ([]Note, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	if err := b.ensurePage(ctx); err != nil {
		return nil, err
	}
	b.drainEvents()
	if err := b.navigate(ctx, page); err != nil {
		return nil, err
	}
	collector := &noteCollector{notes: make(map[string]Note), limit: limit}
	capture := &timelineCapture{
		collector: collector,
		pending:   make(map[string]struct{}),
		fetchBody: func(ctx context.Context, requestID string) (json.RawMessage, error) {
			return b.ws.send(ctx, "Network.getResponseBody",
				map[string]any{"requestId": requestID}, b.sessionID)
		},
	}
	deadline := time.Now().Add(captureTimeout)
	lastScroll := time.Time{}
	for time.Now().Before(deadline) {
		if collector.count() >= limit {
			break
		}
		select {
		case ev := <-b.ws.events:
			capture.handleEvent(ctx, ev, b.sessionID, match)
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
		if time.Since(lastScroll) > 1200*time.Millisecond {
			_ = b.scroll(ctx)
			lastScroll = time.Now()
		}
	}
	if collector.count() == 0 {
		for requestID := range capture.pending {
			capture.readBody(ctx, requestID)
			if collector.count() > 0 {
				break
			}
		}
	}
	notes := collector.list()
	if len(notes) == 0 {
		if collector.err != nil {
			return nil, fmt.Errorf("no Xiaohongshu %s captured: %w", what, collector.err)
		}
		return nil, fmt.Errorf("no Xiaohongshu %s captured; the session may have expired or been challenged (run `golder-xhs login`)", what)
	}
	return notes, nil
}

type timelineCapture struct {
	collector *noteCollector
	pending   map[string]struct{}
	fetchBody func(context.Context, string) (json.RawMessage, error)
}

func (c *timelineCapture) handleEvent(ctx context.Context, ev cdpEvent, sessionID string, match func(string) bool) {
	if ev.SessionID != sessionID {
		return
	}
	switch ev.Method {
	case "Network.responseReceived":
		if requestID, ok := timelineResponseRequest(ev.Params, match, c.collector); ok {
			c.pending[requestID] = struct{}{}
		}
	case "Network.loadingFinished":
		requestID := eventRequestID(ev.Params)
		if requestID == "" {
			return
		}
		if _, ok := c.pending[requestID]; !ok {
			return
		}
		delete(c.pending, requestID)
		c.readBody(ctx, requestID)
	case "Network.loadingFailed":
		if requestID := eventRequestID(ev.Params); requestID != "" {
			delete(c.pending, requestID)
		}
	}
}

func timelineResponseRequest(params json.RawMessage, match func(string) bool, collector *noteCollector) (string, bool) {
	if isPreflightEvent(params) {
		return "", false
	}
	var ev struct {
		RequestID string `json:"requestId"`
		Response  struct {
			URL    string `json:"url"`
			Status int    `json:"status"`
		} `json:"response"`
	}
	if json.Unmarshal(params, &ev) != nil || ev.RequestID == "" || !match(ev.Response.URL) {
		return "", false
	}
	if ev.Response.Status >= 400 {
		collector.setErr(fmt.Errorf("Xiaohongshu returned HTTP %d", ev.Response.Status))
		return "", false
	}
	return ev.RequestID, true
}

func eventRequestID(params json.RawMessage) string {
	var ev struct {
		RequestID string `json:"requestId"`
	}
	if json.Unmarshal(params, &ev) != nil {
		return ""
	}
	return ev.RequestID
}

func (c *timelineCapture) readBody(ctx context.Context, requestID string) {
	var raw json.RawMessage
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		raw, err = c.fetchBody(ctx, requestID)
		if err == nil || !isResponseNotReadyError(err) {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(150 * time.Millisecond):
		}
	}
	if err != nil {
		c.collector.setErr(err)
		return
	}
	var body struct {
		Body          string `json:"body"`
		Base64Encoded bool   `json:"base64Encoded"`
	}
	if json.Unmarshal(raw, &body) != nil {
		return
	}
	data := []byte(body.Body)
	if body.Base64Encoded {
		decoded, err := base64.StdEncoding.DecodeString(body.Body)
		if err != nil {
			c.collector.setErr(err)
			return
		}
		data = decoded
	}
	notes, err := ParseFeed(data)
	if err != nil {
		c.collector.setErr(err)
		return
	}
	c.collector.add(notes)
}

func isResponseNotReadyError(err error) bool {
	if err == nil {
		return false
	}
	text := err.Error()
	return strings.Contains(text, "No data found for resource") ||
		strings.Contains(text, "No resource with given identifier found")
}

func isPreflightEvent(params json.RawMessage) bool {
	var ev struct {
		Type string `json:"type"`
	}
	return json.Unmarshal(params, &ev) == nil && strings.EqualFold(ev.Type, "Preflight")
}

func isHomefeedResponse(rawURL string) bool {
	u := strings.ToLower(rawURL)
	return strings.Contains(u, "/api/sns/web/v1/homefeed")
}

func isSearchResponse(rawURL string) bool {
	u := strings.ToLower(rawURL)
	return strings.Contains(u, "/api/sns/web/v1/search/notes")
}

func (b *Browser) scroll(ctx context.Context) error {
	_, err := b.ws.send(ctx, "Runtime.evaluate", map[string]any{
		"expression":    "window.scrollBy(0, Math.floor(window.innerHeight * 1.5)); true",
		"returnByValue": true,
	}, b.sessionID)
	return err
}

func (b *Browser) drainEvents() {
	for {
		select {
		case <-b.ws.events:
		default:
			return
		}
	}
}

type noteCollector struct {
	mu    sync.Mutex
	order []string
	notes map[string]Note
	limit int
	err   error
}

func (c *noteCollector) add(notes []Note) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, note := range notes {
		if len(c.order) >= c.limit {
			return
		}
		if note.ID == "" {
			continue
		}
		if _, exists := c.notes[note.ID]; exists {
			continue
		}
		c.notes[note.ID] = note
		c.order = append(c.order, note.ID)
	}
}

func (c *noteCollector) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.order)
}

func (c *noteCollector) list() []Note {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Note, 0, len(c.order))
	for _, id := range c.order {
		out = append(out, c.notes[id])
	}
	return out
}

func (c *noteCollector) setErr(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err == nil {
		c.err = err
	}
}
