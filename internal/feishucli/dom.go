package feishucli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The Feishu web messenger is a complex SPA; its DOM class names are hashed and
// change between builds. These extractors try several stable data-testid and
// semantic selectors first, then fall back to class-name heuristics. They are
// deliberately conservative: anything unparseable is skipped rather than
// turned into a wrong chat or message.
const feishuHelpersJS = `
const __fsVisible = el => !!(el && (el.offsetWidth || el.offsetHeight || el.getClientRects().length));
const __fsText = el => (el ? (el.innerText || el.textContent || '') : '').replace(/\u00a0/g, ' ').trim();
const __fsAll = sels => {
  const seen = new Set(); const out = [];
  for (const s of sels) {
    for (const el of document.querySelectorAll(s)) {
      if (!seen.has(el) && __fsVisible(el)) { seen.add(el); out.push(el); }
    }
  }
  return out;
};
const __fsFirst = sels => {
  for (const s of sels) {
    for (const el of document.querySelectorAll(s)) {
      if (__fsVisible(el)) return el;
    }
  }
  return null;
};
const __fsChatEls = () => {
  let els = __fsAll([
    '[data-testid*="chat-item"]', '[data-testid*="conversation-item"]', '[data-testid*="session-item"]',
    '[data-testid*="chatItem"]', '[data-testid*="conversationItem"]',
    '[class*="chatItem"]', '[class*="conversationItem"]', '[class*="sessionItem"]',
    '[class*="chat-item"]', '[class*="conversation-item"]', '[class*="session-item"]',
    '[class*="chat_list_item"]', '[class*="conversation_list_item"]'
  ]);
  if (els.length) return els;
  const list = __fsFirst([
    '[class*="chatList"]', '[class*="chat-list"]', '[class*="conversationList"]',
    '[class*="conversation-list"]', '[class*="leftPanel"]', '[class*="left-panel"]',
    'aside', '[role="list"]'
  ]);
  if (!list) return [];
  const items = [...list.querySelectorAll('[role="listitem"], li, [class*="item"]')].filter(__fsVisible);
  return items.filter(el => __fsText(el).length > 0);
};
const __fsMessageEls = () => {
  let els = __fsAll([
    '[data-testid*="message-item"]', '[data-testid*="messageItem"]',
    '[class*="messageItem"]', '[class*="message-item"]', '[class*="msgItem"]', '[class*="msg-item"]',
    '[class*="message_item"]'
  ]);
  if (els.length) return els;
  const list = __fsFirst([
    '[class*="messageList"]', '[class*="message-list"]', '[class*="chatMessages"]',
    '[class*="messageContainer"]', '[role="log"]'
  ]);
  if (!list) return [];
  return [...list.children].filter(el => __fsVisible(el) && __fsText(el).length > 0);
};
`

const chatsJS = `(() => {
  ` + feishuHelpersJS + `
  const items = __fsChatEls().map(el => {
    const lines = __fsText(el).split('\n').map(s => s.trim()).filter(Boolean);
    const name = lines[0] || '';
    const preview = lines.slice(1).join(' ');
    const badge = el.querySelector('[class*="unread"], [class*="badge"], [data-testid*="unread"]');
    let unread = 0;
    if (badge) {
      const m = (badge.innerText || '').match(/\d+/);
      if (m) unread = parseInt(m[0], 10);
    }
    const timeEl = el.querySelector('[class*="time"], [class*="Time"]');
    return {name, preview, unread, time: timeEl ? __fsText(timeEl) : ''};
  }).filter(c => c.name);
  return JSON.stringify(items);
})()`

const messagesJS = `(() => {
  ` + feishuHelpersJS + `
  const items = __fsMessageEls().map(el => {
    const text = __fsText(el);
    const lines = text.split('\n').map(s => s.trim()).filter(Boolean);
    const senderEl = el.querySelector('[class*="sender"], [class*="userName"], [class*="user-name"], [class*="nickname"], [class*="avatarName"]');
    const timeEl = el.querySelector('[class*="time"], [class*="Time"]');
    const contentEl = el.querySelector('[class*="text"], [class*="content"], [class*="messageBody"]');
    let sender = senderEl ? __fsText(senderEl) : '';
    let body = contentEl ? __fsText(contentEl) : text;
    if (!sender && lines.length > 1) sender = lines[0];
    if (!body) body = lines.join(' ');
    return {sender, time: timeEl ? __fsText(timeEl) : '', text: body};
  }).filter(m => m.text);
  return JSON.stringify(items);
})()`

func openChatJS(index int) string {
	return fmt.Sprintf(`(() => {
  %s
  const els = __fsChatEls();
  const el = els[%d];
  if (!el) return 'false';
  el.scrollIntoView({block: 'center'});
  el.click();
  return 'true';
})()`, feishuHelpersJS, index)
}

const focusEditorJS = `(() => {
  ` + feishuHelpersJS + `
  const sels = [
    '[data-testid*="editor"] [contenteditable="true"]',
    '[contenteditable="true"][role="textbox"]',
    '[class*="editor"] [contenteditable="true"]',
    '[class*="chatInput"] [contenteditable="true"]',
    '[class*="input"] [contenteditable="true"]',
    '[contenteditable="true"]'
  ];
  for (const s of sels) {
    const els = [...document.querySelectorAll(s)].filter(__fsVisible);
    if (els.length) {
      const el = els[els.length - 1];
      el.focus();
      return 'true';
    }
  }
  return 'false';
})()`

const messengerReadyJS = `(() => {
  const href = location.href || '';
  if (href.includes('/login') || href.includes('/accounts/') || href.includes('/passport')) return 'false';
  if (!href.includes('/messenger')) return 'false';
  const body = document.body ? (document.body.innerText || '') : '';
  return body.trim().length > 0 ? 'true' : 'false';
})()`

// ParseChats decodes the JSON string produced by chatsJS.
func ParseChats(raw string) ([]Chat, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" || raw == "[]" {
		return []Chat{}, nil
	}
	var items []struct {
		Name    string `json:"name"`
		Preview string `json:"preview"`
		Time    string `json:"time"`
		Unread  int    `json:"unread"`
	}
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, fmt.Errorf("decode chats: %w", err)
	}
	out := make([]Chat, 0, len(items))
	for _, it := range items {
		name := strings.TrimSpace(it.Name)
		if name == "" {
			continue
		}
		if len(out) >= 100 {
			break
		}
		out = append(out, Chat{
			Index:   len(out),
			Name:    name,
			Preview: strings.TrimSpace(it.Preview),
			Time:    strings.TrimSpace(it.Time),
			Unread:  it.Unread,
		})
	}
	return out, nil
}

// ParseMessages decodes the JSON string produced by messagesJS.
func ParseMessages(raw string) ([]Message, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" || raw == "[]" {
		return []Message{}, nil
	}
	var items []struct {
		Sender string `json:"sender"`
		Time   string `json:"time"`
		Text   string `json:"text"`
	}
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, fmt.Errorf("decode messages: %w", err)
	}
	out := make([]Message, 0, len(items))
	for _, it := range items {
		text := strings.TrimSpace(it.Text)
		if text == "" {
			continue
		}
		if len(out) >= 200 {
			break
		}
		out = append(out, Message{
			Index:  len(out),
			Sender: strings.TrimSpace(it.Sender),
			Time:   strings.TrimSpace(it.Time),
			Text:   text,
		})
	}
	return out, nil
}

// FetchChats reads the visible conversation list from the messenger page.
func (b *Browser) FetchChats(ctx context.Context) ([]Chat, error) {
	raw, err := b.eval(ctx, chatsJS)
	if err != nil {
		return nil, err
	}
	var decoded string
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, fmt.Errorf("decode chats value: %w", err)
	}
	return ParseChats(decoded)
}

// FetchMessages clicks the chat at index and reads the visible message list.
func (b *Browser) FetchMessages(ctx context.Context, chatIndex int) ([]Message, error) {
	raw, err := b.eval(ctx, openChatJS(chatIndex))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(raw)) != `"true"` {
		return nil, fmt.Errorf("chat index %d is not in the visible conversation list", chatIndex)
	}
	time.Sleep(700 * time.Millisecond)
	raw, err = b.eval(ctx, messagesJS)
	if err != nil {
		return nil, err
	}
	var decoded string
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, fmt.Errorf("decode messages value: %w", err)
	}
	return ParseMessages(decoded)
}

// SendMessage focuses the composer, inserts text and presses Enter. The real
// page performs sending with its own session and protocol.
func (b *Browser) SendMessage(ctx context.Context, chatIndex int, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("message text is empty")
	}
	if chatIndex >= 0 {
		if err := b.openChat(ctx, chatIndex); err != nil {
			return err
		}
	}
	focus, err := b.eval(ctx, focusEditorJS)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(focus)) != `"true"` {
		return fmt.Errorf("feishu message input was not found")
	}
	if err := b.ws.call(ctx, b.sessionID, "Input.insertText", map[string]any{"text": text}, nil); err != nil {
		return fmt.Errorf("insert message text: %w", err)
	}
	time.Sleep(200 * time.Millisecond)
	for _, typ := range []string{"keyDown", "keyUp"} {
		if err := b.ws.call(ctx, b.sessionID, "Input.dispatchKeyEvent", map[string]any{
			"type": typ, "key": "Enter", "code": "Enter",
			"windowsVirtualKeyCode": 13, "nativeVirtualKeyCode": 13,
		}, nil); err != nil {
			return fmt.Errorf("press Enter: %w", err)
		}
	}
	return nil
}

func (b *Browser) openChat(ctx context.Context, chatIndex int) error {
	raw, err := b.eval(ctx, openChatJS(chatIndex))
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(raw)) != `"true"` {
		return fmt.Errorf("chat index %d is not in the visible conversation list", chatIndex)
	}
	time.Sleep(700 * time.Millisecond)
	return nil
}

// DumpHTML saves the current page HTML so selectors can be tuned against a
// real logged-in page.
func (b *Browser) DumpHTML(ctx context.Context, path string) (string, error) {
	raw, err := b.eval(ctx, `document.documentElement.outerHTML`)
	if err != nil {
		return "", err
	}
	var html string
	if err := json.Unmarshal(raw, &html); err != nil {
		return "", err
	}
	if path == "" {
		path = filepath.Join(b.state.Dir, "page.html")
	}
	if err := os.WriteFile(path, []byte(html), 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// StringValue unwraps a JSON string returned by Runtime.evaluate.
func StringValue(raw json.RawMessage) (string, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", err
	}
	return s, nil
}
