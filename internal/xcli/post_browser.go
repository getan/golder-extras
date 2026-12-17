package xcli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const composeURL = "https://x.com/compose/post"

const composeEditorJS = `(() => {
  const el = document.querySelector('[data-testid="tweetTextarea_0"]') || document.querySelector('[role="textbox"][contenteditable="true"]');
  if (!el) return false;
  el.focus();
  return true;
})()`

const composeTextJS = `(() => {
  const el = document.querySelector('[data-testid="tweetTextarea_0"]') || document.querySelector('[role="textbox"][contenteditable="true"]');
  return el ? (el.innerText || el.textContent || '') : '';
})()`

const composeButtonJS = `(() => {
  const el = document.querySelector('[data-testid="tweetButton"]') || document.querySelector('[data-testid="tweetButtonInline"]') ||
    [...document.querySelectorAll('[role="button"]')].find(b => /^(Post|发帖|发布)$/i.test((b.innerText || '').trim()));
  if (!el || el.getAttribute('aria-disabled') === 'true' || el.disabled) return null;
  el.scrollIntoView({block: 'center'});
  const r = el.getBoundingClientRect();
  return {x: r.left + r.width / 2, y: r.top + r.height / 2};
})()`

// Post composes and publishes a plain-text post in the owned browser. It types
// into the real compose page and reads the CreateTweet GraphQL response for the
// new post id, so signing and cookies stay in the page.
func (b *Browser) Post(ctx context.Context, text string, media []string) (Posted, error) {
	text = strings.TrimSpace(text)
	if text == "" && len(media) == 0 {
		return Posted{}, fmt.Errorf("post text or media is required")
	}
	logged, err := b.LoggedIn(ctx)
	if err != nil {
		return Posted{}, err
	}
	if !logged {
		return Posted{}, ErrLoginRequired
	}
	b.drainEvents()
	if err := b.navigate(ctx, composeURL); err != nil {
		return Posted{}, err
	}
	if err := b.waitForTrue(ctx, composeEditorJS, 15*time.Second); err != nil {
		return Posted{}, fmt.Errorf("X compose page is not ready: %w", err)
	}
	if text != "" {
		if err := b.ws.call(ctx, b.sessionID, "Input.insertText",
			map[string]any{"text": text}, nil); err != nil {
			return Posted{}, fmt.Errorf("type post text: %w", err)
		}
		if err := b.waitForEditorText(ctx, text); err != nil {
			// Some React contenteditable builds ignore Input.insertText; fall back to
			// the browser's own insertText command in the page.
			encoded, _ := json.Marshal(text)
			fallback := fmt.Sprintf(`(() => {
  const el = document.querySelector('[data-testid="tweetTextarea_0"]') || document.querySelector('[role="textbox"][contenteditable="true"]');
  if (!el) return false;
  el.focus();
  document.execCommand('insertText', false, %s);
  return true;
})()`, encoded)
			if _, ferr := b.evalValue(ctx, fallback); ferr != nil {
				return Posted{}, fmt.Errorf("insert post text: %w", ferr)
			}
			if err := b.waitForEditorText(ctx, text); err != nil {
				return Posted{}, err
			}
		}
	}
	if len(media) > 0 {
		if err := b.attachMedia(ctx, media); err != nil {
			return Posted{}, err
		}
	}
	buttonTimeout := 15 * time.Second
	if len(media) > 0 {
		buttonTimeout = 60 * time.Second
	}
	x, y, err := b.waitForPostButton(ctx, buttonTimeout)
	if err != nil {
		return Posted{}, err
	}
	b.drainEvents()
	if err := b.clickAt(ctx, x, y); err != nil {
		return Posted{}, fmt.Errorf("click Post: %w", err)
	}
	return b.waitForCreateTweet(ctx, 20*time.Second)
}

// attachMedia feeds local files to X's compose file input and waits for each
// upload to reach its FINALIZE response. It works for images and videos; the
// browser still performs the actual multipart upload.
func (b *Browser) attachMedia(ctx context.Context, media []string) error {
	paths := make([]string, 0, len(media))
	for _, raw := range media {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return fmt.Errorf("media %q: %w", p, err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return fmt.Errorf("media %q: %w", p, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("media %q is not a regular file", p)
		}
		paths = append(paths, abs)
	}
	if len(paths) == 0 {
		return fmt.Errorf("no media files to attach")
	}
	if err := b.ws.call(ctx, b.sessionID, "DOM.enable", nil, nil); err != nil {
		return fmt.Errorf("enable DOM: %w", err)
	}
	raw, err := b.ws.send(ctx, "Runtime.evaluate", map[string]any{
		"expression":    `document.querySelector('[data-testid="fileInput"]') || document.querySelector('input[type="file"]')`,
		"objectGroup":   "x-media",
		"returnByValue": false,
	}, b.sessionID)
	if err != nil {
		return fmt.Errorf("find media input: %w", err)
	}
	var found struct {
		Result struct {
			ObjectID string `json:"objectId"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &found) != nil || found.Result.ObjectID == "" {
		return fmt.Errorf("X compose media input was not found")
	}
	b.drainEvents()
	if err := b.ws.call(ctx, b.sessionID, "DOM.setFileInputFiles",
		map[string]any{"files": paths, "objectId": found.Result.ObjectID}, nil); err != nil {
		return fmt.Errorf("attach media: %w", err)
	}
	return b.waitForMediaFinalize(ctx, len(paths), 90*time.Second)
}

func (b *Browser) waitForMediaFinalize(ctx context.Context, want int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	done := 0
	for time.Now().Before(deadline) {
		select {
		case ev := <-b.ws.events:
			if ev.SessionID != b.sessionID || ev.Method != "Network.responseReceived" {
				continue
			}
			var payload struct {
				Response struct {
					URL    string `json:"url"`
					Status int    `json:"status"`
				} `json:"response"`
			}
			if json.Unmarshal(ev.Params, &payload) != nil || !isMediaFinalizeResponse(payload.Response.URL) {
				continue
			}
			if payload.Response.Status >= 400 {
				return fmt.Errorf("media upload returned HTTP %d", payload.Response.Status)
			}
			done++
			if done >= want {
				return nil
			}
		case <-time.After(500 * time.Millisecond):
		}
	}
	return fmt.Errorf("X media upload did not finish (%d/%d FINALIZE responses)", done, want)
}

func isMediaFinalizeResponse(url string) bool {
	u := strings.ToLower(url)
	return strings.Contains(u, "media/upload") && strings.Contains(u, "finalize")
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

func (b *Browser) evalValue(ctx context.Context, expr string) (json.RawMessage, error) {
	raw, err := b.ws.send(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
	}, b.sessionID)
	if err != nil {
		return nil, err
	}
	var out struct {
		Result struct {
			Value     json.RawMessage `json:"value"`
			Exception *struct {
				Text        string `json:"text"`
				Description string `json:"description"`
			} `json:"exceptionDetails"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	if out.Result.Exception != nil {
		msg := out.Result.Exception.Description
		if msg == "" {
			msg = out.Result.Exception.Text
		}
		return nil, fmt.Errorf("page script failed: %s", msg)
	}
	return out.Result.Value, nil
}

func (b *Browser) waitForTrue(ctx context.Context, expr string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		value, err := b.evalValue(ctx, expr)
		if err == nil && string(bytes.TrimSpace(value)) == "true" {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("timed out")
}

func (b *Browser) waitForEditorText(ctx context.Context, want string) error {
	deadline := time.Now().Add(5 * time.Second)
	want = normalizePostText(want)
	for time.Now().Before(deadline) {
		value, err := b.evalValue(ctx, composeTextJS)
		if err == nil {
			var got string
			if json.Unmarshal(value, &got) == nil && strings.Contains(normalizePostText(got), want) {
				return nil
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("post text did not appear in the compose editor")
}

func normalizePostText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimSpace(s)
}

func (b *Browser) waitForPostButton(ctx context.Context, timeout time.Duration) (float64, float64, error) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		value, err := b.evalValue(ctx, composeButtonJS)
		if err == nil && len(value) > 0 && string(bytes.TrimSpace(value)) != "null" {
			var pos struct {
				X float64 `json:"x"`
				Y float64 `json:"y"`
			}
			if json.Unmarshal(value, &pos) == nil && pos.X > 0 && pos.Y > 0 {
				return pos.X, pos.Y, nil
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return 0, 0, fmt.Errorf("timed out waiting for the X Post button (is the compose page ready?)")
}

func (b *Browser) clickAt(ctx context.Context, x, y float64) error {
	if err := b.ws.call(ctx, b.sessionID, "Input.dispatchMouseEvent",
		map[string]any{"type": "mouseMoved", "x": x, "y": y}, nil); err != nil {
		return err
	}
	press := map[string]any{"type": "mousePressed", "x": x, "y": y,
		"button": "left", "buttons": 1, "clickCount": 1}
	if err := b.ws.call(ctx, b.sessionID, "Input.dispatchMouseEvent", press, nil); err != nil {
		return err
	}
	release := map[string]any{"type": "mouseReleased", "x": x, "y": y,
		"button": "left", "buttons": 0, "clickCount": 1}
	return b.ws.call(ctx, b.sessionID, "Input.dispatchMouseEvent", release, nil)
}

func (b *Browser) waitForCreateTweet(ctx context.Context, timeout time.Duration) (Posted, error) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case ev := <-b.ws.events:
			if ev.SessionID != b.sessionID || ev.Method != "Network.responseReceived" {
				continue
			}
			posted, ok, err := b.consumeCreateTweet(ctx, ev.Params)
			if err != nil {
				return Posted{}, err
			}
			if ok {
				return posted, nil
			}
		case <-time.After(250 * time.Millisecond):
		}
	}
	return Posted{}, fmt.Errorf("X did not confirm the post (no CreateTweet response observed)")
}

func (b *Browser) consumeCreateTweet(ctx context.Context, params json.RawMessage) (Posted, bool, error) {
	var ev struct {
		RequestID string `json:"requestId"`
		Response  struct {
			URL    string `json:"url"`
			Status int    `json:"status"`
		} `json:"response"`
	}
	if json.Unmarshal(params, &ev) != nil || !isCreateTweetResponse(ev.Response.URL) {
		return Posted{}, false, nil
	}
	if ev.Response.Status == 401 || ev.Response.Status == 403 || ev.Response.Status == 429 {
		return Posted{}, false, fmt.Errorf("CreateTweet returned HTTP %d", ev.Response.Status)
	}
	raw, err := b.ws.send(ctx, "Network.getResponseBody",
		map[string]any{"requestId": ev.RequestID}, b.sessionID)
	if err != nil {
		return Posted{}, false, err
	}
	var body struct {
		Body          string `json:"body"`
		Base64Encoded bool   `json:"base64Encoded"`
	}
	if json.Unmarshal(raw, &body) != nil {
		return Posted{}, false, nil
	}
	data := []byte(body.Body)
	if body.Base64Encoded {
		decoded, err := base64.StdEncoding.DecodeString(body.Body)
		if err != nil {
			return Posted{}, false, err
		}
		data = decoded
	}
	return parseCreateTweet(data)
}

func isCreateTweetResponse(url string) bool {
	u := strings.ToLower(url)
	return strings.Contains(u, "/graphql/") && strings.Contains(u, "createtweet")
}

func parseCreateTweet(data []byte) (Posted, bool, error) {
	var root any
	if json.Unmarshal(data, &root) != nil {
		return Posted{}, false, nil
	}
	rootMap, _ := root.(map[string]any)
	if errs, ok := rootMap["errors"].([]any); ok && len(errs) > 0 {
		msg := "CreateTweet failed"
		if first, _ := errs[0].(map[string]any); first != nil {
			if m := stringValue(first["message"]); m != "" {
				msg = m
			}
		}
		return Posted{}, false, fmt.Errorf("X rejected the post: %s", msg)
	}
	result := mapValue(mapValue(mapValue(mapValue(rootMap, "data"), "create_tweet"), "tweet_results"), "result")
	if result == nil {
		return Posted{}, false, nil
	}
	if stringValue(result["__typename"]) == "TweetWithVisibilityResults" {
		result = mapValue(result, "tweet")
	}
	if result == nil {
		return Posted{}, false, nil
	}
	id := stringValue(result["rest_id"])
	if id == "" {
		if legacy := mapValue(result, "legacy"); legacy != nil {
			id = stringValue(legacy["id_str"])
		}
	}
	if id == "" {
		return Posted{}, false, nil
	}
	handle := ""
	if users := mapValue(mapValue(result, "core"), "user_results"); users != nil {
		_, handle = userName(mapValue(users, "result"))
	}
	url := "https://x.com/i/web/status/" + id
	if handle != "" {
		url = "https://x.com/" + handle + "/status/" + id
	}
	text := ""
	if legacy := mapValue(result, "legacy"); legacy != nil {
		text = html.UnescapeString(stringValue(legacy["full_text"]))
	}
	return Posted{ID: id, URL: url, Text: text}, true, nil
}
