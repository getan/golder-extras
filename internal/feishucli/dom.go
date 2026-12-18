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
// semantic selectors first, then fall back to class-name heuristics. They walk
// open shadow roots and same-origin iframes when nothing matches in the top
// document. They are deliberately conservative: anything unparseable is
// skipped rather than turned into a wrong chat or message.
const (
	// domWaitTimeout bounds how long reads wait for the SPA to render the chat
	// list or message list before returning an empty result.
	domWaitTimeout = 8 * time.Second
	// domPollInterval is the delay between DOM readiness polls.
	domPollInterval = 200 * time.Millisecond
)

const feishuHelpersJS = `
const __fsVisible = el => !!(el && (el.offsetWidth || el.offsetHeight || el.getClientRects().length));
const __fsText = el => (el ? (el.innerText || el.textContent || '') : '').replace(/\u00a0/g, ' ').trim();
const __fsQuery = (root, s) => { try { return [...root.querySelectorAll(s)]; } catch (e) { return []; } };
const __fsRoots = () => {
  const roots = [document]; const queue = [document];
  while (queue.length) {
    const root = queue.shift();
    for (const el of __fsQuery(root, '*')) {
      if (el.shadowRoot && !roots.includes(el.shadowRoot)) { roots.push(el.shadowRoot); queue.push(el.shadowRoot); }
      if (el.tagName === 'IFRAME') {
        try {
          const doc = el.contentDocument;
          if (doc && !roots.includes(doc)) { roots.push(doc); queue.push(doc); }
        } catch (e) {}
      }
    }
  }
  return roots;
};
const __fsAll = sels => {
  const seen = new Set(); const out = [];
  const collect = root => {
    for (const s of sels) {
      for (const el of __fsQuery(root, s)) {
        if (!seen.has(el) && __fsVisible(el)) { seen.add(el); out.push(el); }
      }
    }
  };
  collect(document);
  if (out.length) return out;
  for (const root of __fsRoots()) { if (root !== document) collect(root); }
  return out;
};
const __fsFirst = sels => {
  const one = root => {
    for (const s of sels) {
      for (const el of __fsQuery(root, s)) { if (__fsVisible(el)) return el; }
    }
    return null;
  };
  const hit = one(document);
  if (hit) return hit;
  for (const root of __fsRoots()) {
    if (root === document) continue;
    const el = one(root);
    if (el) return el;
  }
  return null;
};
const __fsIn = (root, sels) => {
  for (const s of sels) {
    for (const el of __fsQuery(root, s)) { if (__fsVisible(el)) return el; }
  }
  return null;
};
const __fsChatEls = () => {
  const els = __fsAll([
    '[class*="feed-shortcut-item"]',
    '[data-testid*="chat-item"]', '[data-testid*="conversation-item"]', '[data-testid*="session-item"]',
    '[data-testid*="chatItem"]', '[data-testid*="conversationItem"]', '[data-testid*="sessionItem"]',
    '[data-testid*="chatListItem"]', '[data-testid*="conversationListItem"]',
    '[data-chat-id]', '[data-conversation-id]', '[data-session-id]',
    '[class*="chatItem"]', '[class*="conversationItem"]', '[class*="sessionItem"]',
    '[class*="chat-item"]', '[class*="conversation-item"]', '[class*="session-item"]',
    '[class*="chat_item"]', '[class*="conversation_item"]', '[class*="session_item"]',
    '[class*="chat_list_item"]', '[class*="conversation_list_item"]',
    '[class*="chatListItem"]', '[class*="conversationListItem"]'
  ]);
  if (els.length) return els;
  const list = __fsFirst([
    '[class*="feed-shortcut-list"]',
    '[class*="chatList"]', '[class*="chat-list"]', '[class*="chat_list"]',
    '[class*="conversationList"]', '[class*="conversation-list"]', '[class*="conversation_list"]',
    '[class*="leftPanel"]', '[class*="left-panel"]', '[class*="left_panel"]',
    'aside', '[role="list"]', '[role="listbox"]'
  ]);
  if (!list) return [];
  const items = __fsQuery(list, '[class*="feed-shortcut-item"], [role="listitem"], [role="option"], li, [class*="item"]').filter(__fsVisible);
  return items.filter(el => __fsText(el).length > 0);
};
const __fsMessageEls = () => {
  let els = __fsAll([
    '.js-message-item',
    '[class*="message-item"]'
  ]);
  if (els.length) return els;
  els = __fsAll([
    '[data-message-id]', '[data-msg-id]', '[data-testid*="message-item"]', '[data-testid*="messageItem"]',
    '[class*="message_item"]',
    '[class*="msgItem"]', '[class*="msg-item"]', '[class*="msg_item"]'
  ]);
  if (els.length) return els;
  // No chat thread open: the message center shows feed cards.
  els = __fsAll(['[class*="a11y_feed_card_item"]']);
  if (els.length) return els;
  const list = __fsFirst([
    '[class*="feed-main-list"]', '[class*="a11y_feed_main_list"]',
    '[class*="messageList"]', '[class*="message-list"]', '[class*="message_list"]',
    '[class*="chatMessages"]', '[class*="chat-messages"]', '[class*="messageContainer"]',
    '[role="log"]'
  ]);
  if (!list) return [];
  const cards = __fsQuery(list, '[class*="a11y_feed_card_item"], [class*="message-item"], [class*="messageItem"], [data-feed-id]').filter(__fsVisible);
  if (cards.length) return cards;
  return [...list.children].filter(el => __fsVisible(el) && __fsText(el).length > 0);
};
`

const chatsJS = `(() => {
  ` + feishuHelpersJS + `
  const items = __fsChatEls().map(el => {
    const badge = __fsIn(el, ['sup[class*="badge"]', '[class*="badge"]', '[class*="unread"]', '[data-testid*="unread"]']);
    let unread = 0;
    if (badge) {
      const m = ((badge.getAttribute('title') || '') + ' ' + __fsText(badge)).match(/\d+/);
      if (m) unread = parseInt(m[0], 10);
    }
    const texts = [];
    for (const node of __fsQuery(el, '*')) {
      if (node.children.length !== 0) continue;
      if (badge && badge.contains(node)) continue;
      if (!__fsVisible(node)) continue;
      const t = (node.innerText || node.textContent || '').replace(/\u00a0/g, ' ').trim();
      if (t && !texts.includes(t)) texts.push(t);
    }
    let name = texts[0] || '';
    let preview = texts.slice(1).join(' ');
    if (!name) {
      const lines = __fsText(el).split('\n').map(s => s.trim()).filter(Boolean);
      name = lines[0] || '';
      preview = lines.slice(1).join(' ');
    }
    return {name, preview, unread, time: ''};
  }).filter(c => c.name);
  return JSON.stringify(items);
})()`

const messagesJS = `(() => {
  const pick = (root, sels) => {
    for (const s of sels) {
      const el = root.querySelector(s);
      if (el) return el;
    }
    return null;
  };
  const textOf = el => el ? (el.innerText || el.textContent || '').replace(/\u00a0/g, ' ').trim() : '';
  const visible = el => !!(el && (el.offsetWidth || el.offsetHeight || el.getClientRects().length));
  const imagesOf = root => {
    if (!root) return [];
    const out = [];
    const seen = new Set();
    for (const img of root.querySelectorAll('img')) {
      if (img.closest('[class*="avatar"], [class*="Avatar"]')) continue;
      if (/avatar/i.test(img.className || '')) continue;
      const u = (img.currentSrc || img.src || img.getAttribute('data-src') || '').trim();
      if (!u || seen.has(u)) continue;
      seen.add(u);
      out.push(u);
      if (out.length >= 20) break;
    }
    return out;
  };
  const timeRe = /^(?:昨天|前天|(?:星期|周)[一二三四五六日天])?\s*\d{1,2}:\d{2}(?::\d{2})?$|^\d{1,2}[-/]\d{1,2}\s+\d{1,2}:\d{2}$/;
  let els = [...document.querySelectorAll('.js-message-item')];
  if (els.length) {
    els = els.filter(visible);
  } else {
    els = [...document.querySelectorAll('[class*="message-item"], [class*="messageItem"], [data-message-id], [data-msg-id]')].filter(visible);
  }
  const titleEl = document.querySelector('.chatWindow_chatName') || document.querySelector('.chat-tab-name');
  const chatTitle = titleEl ? textOf(titleEl).replace(/\s+/g, ' ') : '';
  const items = [];
  let lastOtherSender = '';
  for (const el of els) {
    const self = el.classList.contains('message-self');
    const p2p = el.classList.contains('message-is-p2p');
    const senderEl = pick(el, ['.message-info-name']);
    const namedSender = senderEl ? textOf(senderEl).replace(/\s+/g, ' ') : '';
    let sender = namedSender;
    if (!sender) {
      if (self) {
        sender = '我';
      } else if (p2p) {
        sender = chatTitle || '对方';
      } else if (lastOtherSender) {
        sender = lastOtherSender;
      } else {
        sender = '群成员';
      }
    }
    if (self) {
      lastOtherSender = '';
    } else if (namedSender) {
      lastOtherSender = namedSender;
    }
    const timeEl = pick(el, ['.message-timestamp']);
    const time = timeEl && visible(timeEl) ? textOf(timeEl).replace(/\s+/g, ' ') : '';
    const contentEl = pick(el, [
      '.message-content',
      '[class*="message-content-container"]',
      '.richTextContainer',
      '[class*="richTextContainer"]'
    ]);
    const images = imagesOf(contentEl || el);
    let body = contentEl ? textOf(contentEl) : '';
    if (!body && images.length === 0) {
      const lines = textOf(el).split('\n').map(s => s.trim()).filter(Boolean);
      body = lines.filter(l => l !== sender && l !== time && l !== chatTitle && !timeRe.test(l)).join(' ');
    }
    if (!body && images.length === 0) continue;
    items.push({sender, time, text: body, self, images});
  }
  return JSON.stringify(items);
})()`

func chatPointJS(index int) string {
	return fmt.Sprintf(`(() => {
  %s
  const el = __fsChatEls()[%d];
  if (!el) return 'null';
  el.scrollIntoView({block: 'center', inline: 'nearest', behavior: 'instant'});
  const r = el.getBoundingClientRect();
  if (!r.width || !r.height) return 'null';
  const x = Math.round(r.left + r.width / 2);
  const y = Math.round(r.top + Math.min(r.height / 2, 24));
  if (x < 0 || y < 0 || x >= window.innerWidth || y >= window.innerHeight) return 'null';
  const hit = document.elementFromPoint(x, y);
  if (!hit || (hit !== el && !el.contains(hit))) return 'null';
  return JSON.stringify({x, y});
})()`, feishuHelpersJS, index)
}

const focusEditorJS = `(() => {
  ` + feishuHelpersJS + `
  const els = __fsAll([
    '.chatEditor [contenteditable="true"]',
    '.chatEditorContainer [contenteditable="true"]',
    '[data-testid*="editor"] [contenteditable="true"]',
    '[contenteditable="true"][role="textbox"]',
    '[class*="editor"] [contenteditable="true"]',
    '[class*="chatInput"] [contenteditable="true"]',
    '[class*="input"] [contenteditable="true"]',
    '[contenteditable="true"]'
  ]);
  if (!els.length) return 'false';
  const el = els[els.length - 1];
  el.focus();
  return 'true';
})()`

const messengerReadyJS = `(() => {
  const href = location.href || '';
  let u;
  try { u = new URL(href); } catch (e) { return 'false'; }
  const host = u.hostname.toLowerCase();
  const path = (u.pathname || '').toLowerCase();
  if (host === 'accounts.feishu.cn' || host === 'passport.feishu.cn' || host.endsWith('.accounts.feishu.cn')) return 'false';
  if (path.startsWith('/login') || path.startsWith('/accounts/') || path.startsWith('/passport')) return 'false';
  if (!path.includes('/messenger')) return 'false';
  ` + feishuHelpersJS + `
  const body = document.body ? (document.body.innerText || '') : '';
  if (body.trim().length === 0) return 'false';
  if (__fsQuery(document, 'input[type="password"]').some(__fsVisible)) return 'false';
  if (__fsChatEls().length || __fsMessageEls().length) return 'true';
  if (__fsAll(['[contenteditable="true"]', '[role="textbox"]']).length) return 'true';
  let visible = 0;
  for (const el of __fsQuery(document, '*')) {
    if (__fsVisible(el)) visible++;
    if (visible > 80) break;
  }
  return (visible > 40 && body.trim().length > 40) ? 'true' : 'false';
})()`

const dumpJS = `(() => {
  const parts = [];
  const push = (label, html) => { if (html) parts.push('<!-- ' + label + ' -->\n' + html); };
  const docEl = document.documentElement;
  push('document', docEl ? docEl.outerHTML : '');
  const seen = new Set([document]);
  const queue = [document];
  while (queue.length) {
    const root = queue.shift();
    let els = [];
    try { els = [...root.querySelectorAll('*')]; } catch (e) {}
    for (const el of els) {
      if (el.shadowRoot && !seen.has(el.shadowRoot)) {
        seen.add(el.shadowRoot);
        push('shadow-root <' + el.tagName.toLowerCase() + '>', el.shadowRoot.innerHTML);
        queue.push(el.shadowRoot);
      }
      if (el.tagName === 'IFRAME') {
        try {
          const doc = el.contentDocument;
          if (doc && !seen.has(doc)) {
            seen.add(doc);
            push('iframe ' + (el.src || ''), doc.documentElement ? doc.documentElement.outerHTML : '');
            queue.push(doc);
          }
        } catch (e) {}
      }
    }
  }
  return parts.join('\n');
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
		Sender string   `json:"sender"`
		Time   string   `json:"time"`
		Text   string   `json:"text"`
		Self   bool     `json:"self"`
		Images []string `json:"images"`
	}
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, fmt.Errorf("decode messages: %w", err)
	}
	out := make([]Message, 0, len(items))
	for _, it := range items {
		text := strings.TrimSpace(it.Text)
		images := make([]string, 0, len(it.Images))
		seen := make(map[string]struct{}, len(it.Images))
		for _, raw := range it.Images {
			u := strings.TrimSpace(raw)
			if u == "" || len(u) > 8192 {
				continue
			}
			if _, ok := seen[u]; ok {
				continue
			}
			seen[u] = struct{}{}
			images = append(images, u)
			if len(images) >= 20 {
				break
			}
		}
		if text == "" && len(images) == 0 {
			continue
		}
		if len(out) >= 200 {
			break
		}
		msg := Message{
			Index:  len(out),
			Sender: strings.TrimSpace(it.Sender),
			Time:   strings.TrimSpace(it.Time),
			Text:   text,
			Self:   it.Self,
		}
		if len(images) > 0 {
			msg.Images = images
		}
		out = append(out, msg)
	}
	return out, nil
}

// FetchChats reads the visible conversation list from the messenger page. The
// SPA renders conversations after document load, so empty reads are retried
// until a list appears or domWaitTimeout elapses.
func (b *Browser) FetchChats(ctx context.Context) ([]Chat, error) {
	deadline := time.Now().Add(domWaitTimeout)
	for {
		raw, err := b.eval(ctx, chatsJS)
		if err != nil {
			return nil, err
		}
		var decoded string
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return nil, fmt.Errorf("decode chats value: %w", err)
		}
		chats, err := ParseChats(decoded)
		if err != nil {
			return nil, err
		}
		if len(chats) > 0 || !time.Now().Before(deadline) {
			return chats, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(domPollInterval):
		}
	}
}

// FetchMessages clicks the chat at index and polls for the rendered message
// list, since the conversation view loads asynchronously.
func (b *Browser) FetchMessages(ctx context.Context, chatIndex int) ([]Message, error) {
	if err := b.clickChat(ctx, chatIndex); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(domWaitTimeout)
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(domPollInterval):
		}
		raw, err := b.eval(ctx, messagesJS)
		if err != nil {
			return nil, err
		}
		var decoded string
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return nil, fmt.Errorf("decode messages value: %w", err)
		}
		messages, err := ParseMessages(decoded)
		if err != nil {
			return nil, err
		}
		if len(messages) > 0 || !time.Now().Before(deadline) {
			return messages, nil
		}
	}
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
	focused, err := b.waitForJS(ctx, focusEditorJS, domWaitTimeout)
	if err != nil {
		return err
	}
	if !focused {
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
	return b.clickChat(ctx, chatIndex)
}

// clickChat selects the visible conversation at index with real CDP mouse
// events. The messenger list handles pointer/drag events and ignores synthetic
// element.click() calls.
func (b *Browser) clickChat(ctx context.Context, chatIndex int) error {
	if err := b.ensurePage(ctx); err != nil {
		return err
	}
	var pt struct {
		X int `json:"x"`
		Y int `json:"y"`
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		raw, err := b.eval(ctx, chatPointJS(chatIndex))
		if err != nil {
			return err
		}
		var point string
		if err := json.Unmarshal(raw, &point); err != nil {
			return fmt.Errorf("locate chat %d: %w", chatIndex, err)
		}
		if point != "" && point != "null" {
			if err := json.Unmarshal([]byte(point), &pt); err != nil {
				return fmt.Errorf("decode chat %d position: %w", chatIndex, err)
			}
			break
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("chat index %d is not in the visible conversation list", chatIndex)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	steps := []map[string]any{
		{"type": "mouseMoved", "x": pt.X, "y": pt.Y},
		{"type": "mousePressed", "x": pt.X, "y": pt.Y, "button": "left", "buttons": 1, "clickCount": 1},
		{"type": "mouseReleased", "x": pt.X, "y": pt.Y, "button": "left", "buttons": 0, "clickCount": 1},
	}
	for _, params := range steps {
		if err := b.ws.call(ctx, b.sessionID, "Input.dispatchMouseEvent", params, nil); err != nil {
			return fmt.Errorf("click chat %d: %w", chatIndex, err)
		}
	}
	return nil
}

// DumpHTML saves the current page HTML (plus open shadow roots and same-origin
// iframes) so selectors can be tuned against a real logged-in page.
func (b *Browser) DumpHTML(ctx context.Context, path string) (string, error) {
	raw, err := b.eval(ctx, dumpJS)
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
