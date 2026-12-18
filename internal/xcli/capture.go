package xcli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

const timelineTimeout = 22 * time.Second

// FetchHome opens x.com/home in the owned browser and captures the GraphQL
// timeline responses while it scrolls. It never builds GraphQL requests itself:
// the real page keeps its own signing and cookies.
func (b *Browser) FetchHome(ctx context.Context, limit int) ([]Post, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	logged, err := b.LoggedIn(ctx)
	if err != nil {
		return nil, err
	}
	if !logged {
		return nil, ErrLoginRequired
	}
	// Drop events left by a previous call, then navigate so the initial
	// HomeTimeline response is captured in this run.
drain:
	for {
		select {
		case <-b.ws.events:
		default:
			break drain
		}
	}
	if err := b.navigate(ctx, homeURL); err != nil {
		return nil, err
	}
	collector := &timelineCollector{posts: make(map[string]Post), limit: limit}
	capture := &timelineCapture{
		collector: collector,
		pending:   make(map[string]struct{}),
		fetchBody: func(ctx context.Context, requestID string) (json.RawMessage, error) {
			return b.ws.send(ctx, "Network.getResponseBody",
				map[string]any{"requestId": requestID}, b.sessionID)
		},
	}
	deadline := time.Now().Add(timelineTimeout)
	lastScroll := time.Time{}
	for time.Now().Before(deadline) {
		if collector.count() >= limit {
			break
		}
		select {
		case ev := <-b.ws.events:
			capture.handleEvent(ctx, ev, b.sessionID)
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
		if time.Since(lastScroll) > 1200*time.Millisecond {
			_ = b.scroll(ctx)
			lastScroll = time.Now()
		}
	}
	// If a response finished while its final event was still queued, make one
	// best-effort read before reporting that nothing was captured.
	if collector.count() == 0 {
		for requestID := range capture.pending {
			capture.readBody(ctx, requestID)
			if collector.count() > 0 {
				break
			}
		}
	}
	posts := collector.list()
	if len(posts) == 0 {
		if collector.err != nil {
			return nil, fmt.Errorf("no X timeline captured: %w", collector.err)
		}
		return nil, fmt.Errorf("no X timeline captured; the session may have expired (run `golder-x login`)")
	}
	return posts, nil
}

type timelineCapture struct {
	collector *timelineCollector
	pending   map[string]struct{}
	fetchBody func(context.Context, string) (json.RawMessage, error)
}

func (c *timelineCapture) handleEvent(ctx context.Context, ev cdpEvent, sessionID string) {
	if ev.SessionID != sessionID {
		return
	}
	switch ev.Method {
	case "Network.responseReceived":
		if requestID, ok := timelineResponseRequest(ev.Params, c.collector); ok {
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

func timelineResponseRequest(params json.RawMessage, collector *timelineCollector) (string, bool) {
	var ev struct {
		RequestID string `json:"requestId"`
		Response  struct {
			URL    string `json:"url"`
			Status int    `json:"status"`
		} `json:"response"`
	}
	if json.Unmarshal(params, &ev) != nil || ev.RequestID == "" || !isTimelineResponse(ev.Response.URL) {
		return "", false
	}
	if ev.Response.Status == 401 || ev.Response.Status == 403 || ev.Response.Status == 429 {
		collector.setErr(fmt.Errorf("timeline request returned HTTP %d", ev.Response.Status))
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
		if err == nil || !strings.Contains(err.Error(), "No data found for resource") {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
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
	posts, err := ParseTimeline(data)
	if err != nil {
		c.collector.setErr(err)
		return
	}
	c.collector.add(posts)
}

func isTimelineResponse(url string) bool {
	u := strings.ToLower(url)
	return strings.Contains(u, "/graphql/") &&
		(strings.Contains(u, "hometimeline") || strings.Contains(u, "homelatesttimeline"))
}

func (b *Browser) scroll(ctx context.Context) error {
	_, err := b.ws.send(ctx, "Runtime.evaluate", map[string]any{
		"expression":    "window.scrollBy(0, Math.floor(window.innerHeight * 1.5)); true",
		"returnByValue": true,
	}, b.sessionID)
	return err
}

type timelineCollector struct {
	mu    sync.Mutex
	order []string
	posts map[string]Post
	limit int
	err   error
}

func (c *timelineCollector) add(posts []Post) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, post := range posts {
		if len(c.order) >= c.limit {
			return
		}
		if post.ID == "" {
			continue
		}
		if _, exists := c.posts[post.ID]; exists {
			continue
		}
		c.posts[post.ID] = post
		c.order = append(c.order, post.ID)
	}
}

func (c *timelineCollector) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.order)
}

func (c *timelineCollector) list() []Post {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Post, 0, len(c.order))
	for _, id := range c.order {
		out = append(out, c.posts[id])
	}
	return out
}

func (c *timelineCollector) setErr(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err == nil {
		c.err = err
	}
}
