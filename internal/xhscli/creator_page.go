package xhscli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	creatorHomeURL         = "https://creator.xiaohongshu.com/new/home"
	creatorImagePublishURL = "https://creator.xiaohongshu.com/publish/publish?from=homepage&target=image&openFilePicker=true"
	creatorVideoPublishURL = "https://creator.xiaohongshu.com/publish/publish?from=homepage&target=video&openFilePicker=true"
)

func creatorPublishURL(video bool) string {
	if video {
		return creatorVideoPublishURL
	}
	return creatorImagePublishURL
}

func creatorFileInputSelector(video bool) string {
	if video {
		return `input[type="file"][accept*=".mp4"]`
	}
	return `input[type="file"][accept*=".jpg"]`
}

func (b *Browser) publishCreatorPage(ctx context.Context, title, desc string, media []string, video bool) (Posted, error) {
	if err := b.ensurePage(ctx); err != nil {
		return Posted{}, err
	}
	b.drainEvents()
	if err := b.navigate(ctx, creatorHomeURL); err != nil {
		return Posted{}, fmt.Errorf("open Xiaohongshu creator home: %w", err)
	}
	cardLabel := "发布图文笔记"
	if video {
		cardLabel = "发布视频笔记"
	}
	if err := b.waitForCreatorBool(ctx, fmt.Sprintf(`(() => {
  return [...document.querySelectorAll('div,span')].some(e => e.children.length === 0 && (e.innerText || '').trim() === %s);
})()`, strconv.Quote(cardLabel)), 30*time.Second); err != nil {
		return Posted{}, fmt.Errorf("Xiaohongshu creator home did not show %s: %w", cardLabel, err)
	}
	clicked, err := b.evalBool(ctx, fmt.Sprintf(`(() => {
  const el = [...document.querySelectorAll('div,span')].find(e => e.children.length === 0 && (e.innerText || '').trim() === %s);
  if (!el) return false;
  el.click();
  return true;
})()`, strconv.Quote(cardLabel)))
	if err != nil {
		return Posted{}, fmt.Errorf("open Xiaohongshu publish page: %w", err)
	}
	if !clicked {
		return Posted{}, fmt.Errorf("Xiaohongshu creator card %s was not found", cardLabel)
	}
	fileSelector := creatorFileInputSelector(video)
	if err := b.waitForCreatorBool(ctx,
		fmt.Sprintf(`!!document.querySelector(%s)`, strconv.Quote(fileSelector)), 60*time.Second); err != nil {
		return Posted{}, fmt.Errorf("Xiaohongshu creator publish page was not ready: %w", err)
	}
	nodeID, err := b.creatorDOMNode(ctx, fileSelector)
	if err != nil {
		return Posted{}, fmt.Errorf("find Xiaohongshu upload input: %w", err)
	}
	if nodeID == 0 {
		return Posted{}, fmt.Errorf("Xiaohongshu creator upload input was not found")
	}
	if err := b.ws.call(ctx, b.sessionID, "DOM.setFileInputFiles",
		map[string]any{"files": media, "nodeId": nodeID}, nil); err != nil {
		return Posted{}, fmt.Errorf("attach Xiaohongshu media: %w", err)
	}
	if err := b.waitForCreatorBool(ctx, `(() => {
  const title = document.querySelector('input[placeholder*="填写标题"]');
  const body = document.querySelector('.tiptap.ProseMirror');
  return !!(title && body);
})()`, 120*time.Second); err != nil {
		return Posted{}, fmt.Errorf("Xiaohongshu media upload did not reach the editor: %w", err)
	}
	_, _ = b.evalBool(ctx, `(() => {
  const button = [...document.querySelectorAll('button')].find(e => (e.innerText || '').trim() === '我知道了');
  if (button) button.click();
  return !!button;
})()`)
	time.Sleep(200 * time.Millisecond)
	if err := b.fillCreatorTitle(ctx, title); err != nil {
		return Posted{}, err
	}
	if err := b.fillCreatorBody(ctx, desc); err != nil {
		return Posted{}, err
	}
	if err := b.waitForCreatorBool(ctx, `(() => {
  const button = document.querySelector('xhs-publish-btn');
  return !!button && button.getAttribute('submit-disabled') === 'false' && button.getAttribute('submit-loading') === 'false';
})()`, 10*time.Second); err != nil {
		return Posted{}, fmt.Errorf("Xiaohongshu publish button was not ready: %w", err)
	}
	return b.clickCreatorPublish(ctx, title, desc)
}

func (b *Browser) evalBool(ctx context.Context, expr string) (bool, error) {
	raw, err := b.eval(ctx, expr)
	if err != nil {
		return false, err
	}
	var value bool
	if err := json.Unmarshal(raw, &value); err != nil {
		return false, fmt.Errorf("decode page boolean: %w", err)
	}
	return value, nil
}

func (b *Browser) evalString(ctx context.Context, expr string) (string, error) {
	raw, err := b.eval(ctx, expr)
	if err != nil {
		return "", err
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", fmt.Errorf("decode page string: %w", err)
	}
	return value, nil
}

func (b *Browser) waitForCreatorBool(ctx context.Context, expr string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		ok, err := b.evalBool(ctx, expr)
		if err == nil && ok {
			return nil
		}
		if err != nil {
			lastErr = err
		}
		if !time.Now().Before(deadline) {
			if lastErr != nil {
				return lastErr
			}
			return fmt.Errorf("timed out waiting for page state")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (b *Browser) creatorDOMNode(ctx context.Context, selector string) (int, error) {
	if err := b.ws.call(ctx, b.sessionID, "DOM.enable", nil, nil); err != nil {
		return 0, err
	}
	var doc struct {
		Root struct {
			NodeID int `json:"nodeId"`
		} `json:"root"`
	}
	if err := b.ws.call(ctx, b.sessionID, "DOM.getDocument",
		map[string]any{"depth": 1}, &doc); err != nil {
		return 0, err
	}
	var found struct {
		NodeID int `json:"nodeId"`
	}
	if err := b.ws.call(ctx, b.sessionID, "DOM.querySelector",
		map[string]any{"nodeId": doc.Root.NodeID, "selector": selector}, &found); err != nil {
		return 0, err
	}
	return found.NodeID, nil
}

func (b *Browser) fillCreatorTitle(ctx context.Context, title string) error {
	focus := `(() => {
  const input = document.querySelector('input[placeholder*="填写标题"]');
  if (!input) return false;
  input.focus();
  return true;
})()`
	if ok, err := b.evalBool(ctx, focus); err != nil || !ok {
		if err != nil {
			return fmt.Errorf("focus Xiaohongshu title: %w", err)
		}
		return fmt.Errorf("Xiaohongshu title input was not found")
	}
	if err := b.ws.call(ctx, b.sessionID, "Input.insertText",
		map[string]any{"text": title}, nil); err != nil {
		return fmt.Errorf("type Xiaohongshu title: %w", err)
	}
	quoted, _ := json.Marshal(title)
	if ok, _ := b.evalBool(ctx, fmt.Sprintf(
		`document.querySelector('input[placeholder*="填写标题"]').value === %s`, quoted)); ok {
		return nil
	}
	fallback := fmt.Sprintf(`(() => {
  const input = document.querySelector('input[placeholder*="填写标题"]');
  if (!input) return false;
  const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set;
  set.call(input, %s);
  input.dispatchEvent(new Event('input', {bubbles: true}));
  input.dispatchEvent(new Event('change', {bubbles: true}));
  return input.value === %s;
})()`, quoted, quoted)
	ok, err := b.evalBool(ctx, fallback)
	if err != nil {
		return fmt.Errorf("fill Xiaohongshu title: %w", err)
	}
	if !ok {
		return fmt.Errorf("Xiaohongshu title input was not filled")
	}
	return nil
}

func (b *Browser) fillCreatorBody(ctx context.Context, desc string) error {
	if desc == "" {
		return nil
	}
	focus := `(() => {
  const editor = document.querySelector('.tiptap.ProseMirror');
  if (!editor) return false;
  editor.focus();
  return true;
})()`
	if ok, err := b.evalBool(ctx, focus); err != nil || !ok {
		if err != nil {
			return fmt.Errorf("focus Xiaohongshu body: %w", err)
		}
		return fmt.Errorf("Xiaohongshu body editor was not found")
	}
	if err := b.ws.call(ctx, b.sessionID, "Input.insertText",
		map[string]any{"text": desc}, nil); err != nil {
		return fmt.Errorf("type Xiaohongshu body: %w", err)
	}
	got, err := b.evalString(ctx, `document.querySelector('.tiptap.ProseMirror').innerText`)
	if err != nil {
		return fmt.Errorf("read Xiaohongshu body: %w", err)
	}
	wantNorm := normalizeCreatorText(desc)
	if normalizeCreatorText(got) == wantNorm {
		return nil
	}
	if strings.TrimSpace(got) == "" {
		quoted, _ := json.Marshal(desc)
		ok, err := b.evalBool(ctx, fmt.Sprintf(`(() => {
  const editor = document.querySelector('.tiptap.ProseMirror');
  if (!editor) return false;
  editor.focus();
  return document.execCommand('insertText', false, %s);
})()`, quoted))
		if err != nil {
			return fmt.Errorf("fill Xiaohongshu body: %w", err)
		}
		if ok {
			got, err = b.evalString(ctx, `document.querySelector('.tiptap.ProseMirror').innerText`)
			if err == nil && normalizeCreatorText(got) == wantNorm {
				return nil
			}
		}
	}
	return fmt.Errorf("Xiaohongshu body editor did not match the requested description")
}

func normalizeCreatorText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if !unicode.IsSpace(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

type creatorDOMNodeInfo struct {
	NodeName      string               `json:"nodeName"`
	Attributes    []string             `json:"attributes"`
	Children      []creatorDOMNodeInfo `json:"children"`
	ShadowRoots   []creatorDOMNodeInfo `json:"shadowRoots"`
	BackendNodeID int                  `json:"backendNodeId"`
}

func findCreatorPublishButton(n creatorDOMNodeInfo) (int, bool) {
	if strings.EqualFold(n.NodeName, "BUTTON") {
		for i := 0; i+1 < len(n.Attributes); i += 2 {
			if n.Attributes[i] == "class" && strings.Contains(n.Attributes[i+1], "bg-red") {
				return n.BackendNodeID, true
			}
		}
	}
	for _, child := range n.Children {
		if id, ok := findCreatorPublishButton(child); ok {
			return id, true
		}
	}
	for _, shadow := range n.ShadowRoots {
		if id, ok := findCreatorPublishButton(shadow); ok {
			return id, true
		}
	}
	return 0, false
}

func (b *Browser) creatorPublishButtonCenter(ctx context.Context) (float64, float64, error) {
	if err := b.ws.call(ctx, b.sessionID, "DOM.enable", nil, nil); err != nil {
		return 0, 0, err
	}
	raw, err := b.ws.send(ctx, "Runtime.evaluate",
		map[string]any{"expression": `document.querySelector('xhs-publish-btn')`}, b.sessionID)
	if err != nil {
		return 0, 0, err
	}
	var evaluated struct {
		Result struct {
			ObjectID string `json:"objectId"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &evaluated); err != nil || evaluated.Result.ObjectID == "" {
		return 0, 0, fmt.Errorf("Xiaohongshu publish button host was not found")
	}
	raw, err = b.ws.send(ctx, "DOM.describeNode", map[string]any{
		"objectId": evaluated.Result.ObjectID, "depth": 6, "pierce": true,
	}, b.sessionID)
	if err != nil {
		return 0, 0, err
	}
	var described struct {
		Node creatorDOMNodeInfo `json:"node"`
	}
	if err := json.Unmarshal(raw, &described); err != nil {
		return 0, 0, err
	}
	backendID, ok := findCreatorPublishButton(described.Node)
	if !ok || backendID == 0 {
		return 0, 0, fmt.Errorf("Xiaohongshu publish button was not found in the page shadow root")
	}
	var resolved struct {
		Object struct {
			ObjectID string `json:"objectId"`
		} `json:"object"`
	}
	if err := b.ws.call(ctx, b.sessionID, "DOM.resolveNode",
		map[string]any{"backendNodeId": backendID}, &resolved); err != nil {
		return 0, 0, err
	}
	if resolved.Object.ObjectID == "" {
		return 0, 0, fmt.Errorf("Xiaohongshu publish button could not be resolved")
	}
	raw, err = b.ws.send(ctx, "Runtime.callFunctionOn", map[string]any{
		"objectId": resolved.Object.ObjectID,
		"functionDeclaration": `function() {
  const rect = this.getBoundingClientRect();
  return {x: rect.left + rect.width / 2, y: rect.top + rect.height / 2};
}`,
		"returnByValue": true,
	}, b.sessionID)
	if err != nil {
		return 0, 0, err
	}
	var position struct {
		Result struct {
			Value struct {
				X float64 `json:"x"`
				Y float64 `json:"y"`
			} `json:"value"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &position); err != nil || position.Result.Value.X == 0 || position.Result.Value.Y == 0 {
		return 0, 0, fmt.Errorf("Xiaohongshu publish button had no usable viewport position")
	}
	return position.Result.Value.X, position.Result.Value.Y, nil
}

type creatorPublishPending struct {
	url    string
	status int
}

type creatorPublishMonitor struct {
	pending map[string]creatorPublishPending
	posted  Posted
	err     error
	done    bool
}

func (m *creatorPublishMonitor) fail(err error) {
	if m.err == nil {
		m.err = err
	}
	m.done = true
}

func (m *creatorPublishMonitor) handleEvent(ctx context.Context, b *Browser, ev cdpEvent, sessionID string) {
	if ev.SessionID != sessionID {
		return
	}
	switch ev.Method {
	case "Network.responseReceived":
		var params struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			Response  struct {
				URL    string `json:"url"`
				Status int    `json:"status"`
			} `json:"response"`
		}
		if json.Unmarshal(ev.Params, &params) != nil || params.RequestID == "" || strings.EqualFold(params.Type, "Preflight") {
			return
		}
		if isCreatorRiskStatus(params.Response.Status) && isXhsAPIURL(params.Response.URL) {
			m.fail(creatorStatusError(params.Response.Status, nil))
			return
		}
		if isCreatorPublishResponseURL(params.Response.URL) {
			m.pending[params.RequestID] = creatorPublishPending{url: params.Response.URL, status: params.Response.Status}
		}
	case "Network.loadingFinished":
		requestID := eventRequestID(ev.Params)
		pending, ok := m.pending[requestID]
		if !ok {
			return
		}
		delete(m.pending, requestID)
		body, err := b.readCreatorResponseBody(ctx, requestID)
		if err != nil {
			if pending.status < 200 || pending.status >= 300 {
				m.fail(creatorStatusError(pending.status, nil))
			}
			return
		}
		if pending.status < 200 || pending.status >= 300 {
			m.fail(creatorStatusError(pending.status, body))
			return
		}
		posted, ok, err := parseCreatorPublishResponse(pending.url, body)
		if err != nil {
			m.fail(err)
			return
		}
		if ok {
			m.posted = posted
			m.done = true
		}
	case "Network.loadingFailed":
		requestID := eventRequestID(ev.Params)
		if pending, ok := m.pending[requestID]; ok {
			delete(m.pending, requestID)
			if isCreatorPublishResponseURL(pending.url) {
				m.fail(fmt.Errorf("Xiaohongshu publish request failed"))
			}
		}
	}
}

func isCreatorRiskStatus(status int) bool {
	switch status {
	case 406, 461, 471, 429:
		return true
	}
	return false
}

func isXhsAPIURL(rawURL string) bool {
	u := strings.ToLower(rawURL)
	return strings.Contains(u, "xiaohongshu.com") &&
		(strings.Contains(u, "/api/") || strings.Contains(u, "/web_api/"))
}

func isCreatorPublishResponseURL(rawURL string) bool {
	if !isXhsAPIURL(rawURL) {
		return false
	}
	u := strings.ToLower(rawURL)
	return (strings.Contains(u, "/web_api/") || strings.Contains(u, "/api/sns/")) &&
		(strings.Contains(u, "note") || strings.Contains(u, "notes"))
}

func (b *Browser) readCreatorResponseBody(ctx context.Context, requestID string) ([]byte, error) {
	raw, err := b.ws.send(ctx, "Network.getResponseBody",
		map[string]any{"requestId": requestID}, b.sessionID)
	if err != nil {
		return nil, err
	}
	var body struct {
		Body          string `json:"body"`
		Base64Encoded bool   `json:"base64Encoded"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	if body.Base64Encoded {
		return base64.StdEncoding.DecodeString(body.Body)
	}
	return []byte(body.Body), nil
}

func findCreatorNoteID(v any) string {
	switch value := v.(type) {
	case map[string]any:
		for _, key := range []string{"note_id", "noteId", "id"} {
			if id, ok := value[key].(string); ok && id != "" {
				return id
			}
		}
		for _, child := range value {
			if id := findCreatorNoteID(child); id != "" {
				return id
			}
		}
	case []any:
		for _, child := range value {
			if id := findCreatorNoteID(child); id != "" {
				return id
			}
		}
	}
	return ""
}

func parseCreatorPublishResponse(rawURL string, raw []byte) (Posted, bool, error) {
	var parsed map[string]any
	if json.Unmarshal(raw, &parsed) != nil {
		return Posted{}, false, nil
	}
	success, hasSuccess := parsed["success"].(bool)
	if hasSuccess && !success {
		msg := firstNonEmpty(stringValue(parsed["msg"]), stringValue(parsed["message"]))
		if msg == "" {
			if code, ok := parsed["code"]; ok {
				msg = fmt.Sprintf("code %v", code)
			}
		}
		return Posted{}, true, fmt.Errorf("xiaohongshu publish failed: %s", firstNonEmpty(msg, "unknown error"))
	}
	if !hasSuccess {
		if code, ok := parsed["code"]; ok {
			if f, ok := code.(float64); ok && f != 0 {
				msg := firstNonEmpty(stringValue(parsed["msg"]), stringValue(parsed["message"]))
				return Posted{}, true, fmt.Errorf("xiaohongshu publish failed: %s", firstNonEmpty(msg, fmt.Sprintf("code %v", f)))
			}
		}
		if code, ok := parsed["code"]; ok {
			if s, ok := code.(string); ok && s != "" && s != "0" && !strings.EqualFold(s, "success") {
				msg := firstNonEmpty(stringValue(parsed["msg"]), stringValue(parsed["message"]))
				return Posted{}, true, fmt.Errorf("xiaohongshu publish failed: %s", firstNonEmpty(msg, s))
			}
		}
	}
	id := findCreatorNoteID(parsed["data"])
	lowerURL := strings.ToLower(rawURL)
	if id != "" {
		return Posted{ID: id, URL: "https://www.xiaohongshu.com/explore/" + id}, true, nil
	}
	if hasSuccess && success && strings.Contains(lowerURL, "/web_api/sns/v2/note") {
		return Posted{}, true, nil
	}
	return Posted{}, false, nil
}

type creatorPublishPageState struct {
	Href string `json:"href"`
	Text string `json:"text"`
}

func (b *Browser) creatorPublishPageState(ctx context.Context) (creatorPublishPageState, error) {
	raw, err := b.eval(ctx, `(() => {
  const button = document.querySelector('xhs-publish-btn');
  return {
    href: location.href,
    text: (document.body.innerText || '').slice(0, 20000),
    loading: button ? (button.getAttribute('submit-loading') || '') : ''
  };
})()`)
	if err != nil {
		return creatorPublishPageState{}, err
	}
	var st creatorPublishPageState
	if err := json.Unmarshal(raw, &st); err != nil {
		return creatorPublishPageState{}, err
	}
	return st, nil
}

func creatorPublishPageError(text string) string {
	for _, phrase := range []string{
		"发布失败", "提交失败", "操作失败", "请完成验证", "安全验证",
		"验证码", "验证过期", "操作频繁", "请稍后再试", "网络异常",
	} {
		if strings.Contains(text, phrase) {
			return phrase
		}
	}
	return ""
}

func creatorPublishPageSucceeded(st creatorPublishPageState) bool {
	if strings.Contains(st.Text, "发布成功") || strings.Contains(st.Text, "笔记已发布") ||
		strings.Contains(st.Text, "发布完成") {
		return true
	}
	lower := strings.ToLower(st.Href)
	if st.Href == "" || strings.Contains(lower, "/publish/publish") || strings.Contains(lower, "/login") {
		return false
	}
	return strings.Contains(lower, "creator.xiaohongshu.com") &&
		(strings.Contains(lower, "note") || strings.Contains(lower, "manage"))
}

func (b *Browser) clickCreatorPublish(ctx context.Context, title, desc string) (Posted, error) {
	b.dismissCreatorSuggestion(ctx)
	x, y, err := b.creatorPublishButtonCenter(ctx)
	if err != nil {
		return Posted{}, err
	}
	uncovered := fmt.Sprintf(`(() => {
  const elements = document.elementsFromPoint(%f, %f);
  return elements.length > 0 && elements[0].tagName === 'XHS-PUBLISH-BTN';
})()`, x, y)
	if err := b.waitForCreatorBool(ctx, uncovered, 5*time.Second); err != nil {
		return Posted{}, fmt.Errorf("Xiaohongshu publish button was covered before click: %w", err)
	}
	b.drainEvents()
	for _, params := range []map[string]any{
		{"type": "mouseMoved", "x": x, "y": y},
		{"type": "mousePressed", "x": x, "y": y, "button": "left", "buttons": 1, "clickCount": 1},
		{"type": "mouseReleased", "x": x, "y": y, "button": "left", "buttons": 0, "clickCount": 1},
	} {
		if err := b.ws.call(ctx, b.sessionID, "Input.dispatchMouseEvent", params, nil); err != nil {
			return Posted{}, fmt.Errorf("click Xiaohongshu publish button: %w", err)
		}
		time.Sleep(60 * time.Millisecond)
	}
	monitor := &creatorPublishMonitor{pending: make(map[string]creatorPublishPending)}
	deadline := time.Now().Add(60 * time.Second)
	var lastState creatorPublishPageState
	for time.Now().Before(deadline) {
		if monitor.done {
			if monitor.err != nil {
				return Posted{}, monitor.err
			}
			posted := monitor.posted
			posted.Title = title
			posted.Desc = desc
			return posted, nil
		}
		select {
		case ev := <-b.ws.events:
			monitor.handleEvent(ctx, b, ev, b.sessionID)
		case <-ctx.Done():
			return Posted{}, ctx.Err()
		case <-time.After(300 * time.Millisecond):
			st, err := b.creatorPublishPageState(ctx)
			if err != nil {
				continue
			}
			lastState = st
			if phrase := creatorPublishPageError(st.Text); phrase != "" {
				return Posted{}, fmt.Errorf("Xiaohongshu publish page reported %q", phrase)
			}
			if creatorPublishPageSucceeded(st) {
				waitUntil := time.Now().Add(2 * time.Second)
				for time.Now().Before(waitUntil) && !monitor.done {
					select {
					case ev := <-b.ws.events:
						monitor.handleEvent(ctx, b, ev, b.sessionID)
					case <-ctx.Done():
						return Posted{}, ctx.Err()
					case <-time.After(100 * time.Millisecond):
					}
				}
				if monitor.done {
					if monitor.err != nil {
						return Posted{}, monitor.err
					}
					posted := monitor.posted
					posted.Title = title
					posted.Desc = desc
					return posted, nil
				}
				return Posted{Title: title, Desc: desc}, nil
			}
		}
	}
	if monitor.done {
		if monitor.err != nil {
			return Posted{}, monitor.err
		}
		posted := monitor.posted
		posted.Title = title
		posted.Desc = desc
		return posted, nil
	}
	suffix := fmt.Sprintf(" (clicked %.1f,%.1f at %s)", x, y, lastState.Href)
	if snippet := strings.TrimSpace(lastState.Text); snippet != "" {
		if len(snippet) > 160 {
			snippet = snippet[len(snippet)-160:]
		}
		suffix += ": " + snippet
	}
	return Posted{}, fmt.Errorf("Xiaohongshu publish was not confirmed within 60s%s", suffix)
}

func (b *Browser) dismissCreatorSuggestion(ctx context.Context) {
	for i := 0; i < 2; i++ {
		hasPopup, err := b.evalBool(ctx, `!!document.querySelector('.tippy-box')`)
		if err != nil || !hasPopup {
			break
		}
		for _, eventType := range []string{"keyDown", "keyUp"} {
			_ = b.ws.call(ctx, b.sessionID, "Input.dispatchKeyEvent", map[string]any{
				"type": eventType, "key": "Escape", "code": "Escape",
				"windowsVirtualKeyCode": 27, "nativeVirtualKeyCode": 27,
			}, nil)
		}
		time.Sleep(150 * time.Millisecond)
	}
	_, _ = b.evalBool(ctx, `(() => {
  const active = document.activeElement;
  if (active && active.blur) active.blur();
  return true;
})()`)
	time.Sleep(150 * time.Millisecond)
}
