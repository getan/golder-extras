package feishucli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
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
	// chatStableInterval is the gap between snapshots used to confirm that the
	// sidebar order has settled before resolving a chat target.
	chatStableInterval = 120 * time.Millisecond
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
const __fsChatName = el => {
  if (!el) return '';
  const badge = __fsIn(el, ['sup[class*="badge"]', '[class*="badge"]', '[class*="unread"]', '[data-testid*="unread"]']);
  const texts = [];
  for (const node of __fsQuery(el, '*')) {
    if (node.children.length !== 0) continue;
    if (badge && badge.contains(node)) continue;
    if (!__fsVisible(node)) continue;
    const t = (node.innerText || node.textContent || '').replace(/\u00a0/g, ' ').trim();
    if (t && !texts.includes(t)) texts.push(t);
  }
  if (texts[0]) return texts[0];
  const lines = __fsText(el).split('\n').map(s => s.trim()).filter(Boolean);
  return lines[0] || '';
};
const __fsChatID = el => {
  if (!el) return '';
  const clean = k => String(k || '').replace(/^\.?\$/, '');
  const idOf = v => {
    if (v === null || v === undefined) return '';
    const t = typeof v;
    if (t !== 'string' && t !== 'number') return '';
    const s = String(v);
    return s && s !== 'null' && s !== 'undefined' ? s : '';
  };
  for (const k of Object.keys(el)) {
    if (!k.startsWith('__react')) continue;
    const root = el[k];
    if (!root) continue;
    if (typeof root.key === 'string' && root.key) return clean(root.key);
    if (root.children && typeof root.children.key === 'string' && root.children.key) return clean(root.children.key);
    if (root.child && typeof root.child.key === 'string' && root.child.key) return clean(root.child.key);
    let v = root, depth = 0;
    while (v && depth < 14) {
      const p = v.memoizedProps || v.pendingProps;
      if (p) {
        let id = idOf(p.feedId);
        if (!id && p.value && typeof p.value === 'object') id = idOf(p.value.feedId);
        if (!id) id = idOf(p['data-feed-id']);
        if (!id && depth >= 6) id = idOf(p.id);
        if (id) return clean(id);
      }
      v = v.return;
      depth++;
    }
  }
  return '';
};
const __fsChatList = () => __fsFirst([
  '.feed-main-list',
  '[class*="a11y_feed_main_list"]',
  '[class*="feed-main-list"]',
  '.lark_feedMainList'
]);
const __fsIsQuickSwitch = el => !!(el && el.closest && el.closest('[class*="feed-quickswitch"], [class*="feed-shortcut-list"], [class*="feed-shortcut-item"]'));
const __fsFeedListProps = el => {
  if (!el) return null;
  for (const k of Object.keys(el)) {
    if (!k.startsWith('__react')) continue;
    let v = el[k], depth = 0;
    while (v && depth < 16) {
      const p = v.memoizedProps;
      if (p && Array.isArray(p.list) && typeof p.getPreviewById === 'function') return p;
      v = v.return;
      depth++;
    }
  }
  return null;
};
const __fsChatEls = () => {
  const main = __fsChatList();
  if (main) {
    const cards = [...main.querySelectorAll('[class*="a11y_feed_card_item"]')].filter(__fsVisible);
    if (cards.length) return cards;
    const fallback = [...main.querySelectorAll('[role="listitem"], [role="option"], [class*="feed_card_item"], [class*="feedCardItem"]')].filter(__fsVisible);
    if (fallback.length) return fallback;
  }
  const els = __fsAll([
    '[data-testid*="chat-item"]', '[data-testid*="conversation-item"]', '[data-testid*="session-item"]',
    '[data-testid*="chatItem"]', '[data-testid*="conversationItem"]', '[data-testid*="sessionItem"]',
    '[data-testid*="chatListItem"]', '[data-testid*="conversationListItem"]',
    '[data-chat-id]', '[data-conversation-id]', '[data-session-id]',
    '[class*="chatItem"]', '[class*="conversationItem"]', '[class*="sessionItem"]',
    '[class*="chat-item"]', '[class*="conversation-item"]', '[class*="session-item"]',
    '[class*="chat_item"]', '[class*="conversation_item"]', '[class*="session_item"]',
    '[class*="chat_list_item"]', '[class*="conversation_list_item"]',
    '[class*="chatListItem"]', '[class*="conversationListItem"]'
  ]).filter(el => !__fsIsQuickSwitch(el));
  if (els.length) return els;
  const list = __fsFirst([
    '[class*="chatList"]', '[class*="chat-list"]', '[class*="chat_list"]',
    '[class*="conversationList"]', '[class*="conversation-list"]', '[class*="conversation_list"]',
    '[class*="leftPanel"]', '[class*="left-panel"]', '[class*="left_panel"]',
    'aside', '[role="list"]', '[role="listbox"]'
  ]);
  if (!list) return [];
  const items = __fsQuery(list, '[role="listitem"], [role="option"], li, [class*="item"]').filter(el => __fsVisible(el) && !__fsIsQuickSwitch(el));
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
    const id = __fsChatID(el);
    const badge = __fsIn(el, ['sup[class*="badge"]', '[class*="badge"]', '[class*="unread"]', '[data-testid*="unread"]']);
    let unread = 0;
    let muted = false;
    if (badge) {
      const m = ((badge.getAttribute('title') || '') + ' ' + __fsText(badge)).match(/\d+/);
      if (m) unread = parseInt(m[0], 10);
      const cls = String(badge.className || '');
      const bg = (getComputedStyle(badge).backgroundColor || '').replace(/\s+/g, '');
      muted = /neutral/i.test(cls) || /badge-(?:gray|muted)/i.test(cls) || bg === 'rgb(95,95,95)' || bg === 'rgba(95,95,95,1)';
    }
    const name = __fsChatName(el);
    const texts = [];
    for (const node of __fsQuery(el, '*')) {
      if (node.children.length !== 0) continue;
      if (badge && badge.contains(node)) continue;
      if (!__fsVisible(node)) continue;
      const t = (node.innerText || node.textContent || '').replace(/\u00a0/g, ' ').trim();
      if (t && !texts.includes(t)) texts.push(t);
    }
    const preview = texts.filter(t => t !== name).slice(0, 2).join(' ');
    return {id, name, preview, unread, muted, time: ''};
  }).filter(c => c.name);
  return JSON.stringify(items);
})()`

const feedChatsJS = `(() => {
  ` + feishuHelpersJS + `
  const list = __fsChatList();
  if (!list) return JSON.stringify({ok: false, reason: 'no-main-list'});
  const props = __fsFeedListProps(list);
  if (!props) return JSON.stringify({ok: false, reason: 'no-feed-props'});
  const selfID = (() => {
    const fromKey = key => {
      const m = String(key || '').match(/lark_messenger_(\d+)/);
      return m ? m[1] : '';
    };
    try {
      for (let i = 0; i < sessionStorage.length; i++) {
        const id = fromKey(sessionStorage.key(i));
        if (id) return id;
      }
    } catch (e) {}
    try {
      const raw = sessionStorage.getItem('accountUsersInfo') || localStorage.getItem('accountUsersInfo') || '';
      const m = String(raw || '').match(/"user_id"\s*:\s*"?(\d+)|"userId"\s*:\s*"?(\d+)|"uid"\s*:\s*"?(\d+)/);
      if (m) return m[1] || m[2] || m[3] || '';
    } catch (e) {}
    try {
      const data = window.accountUsersInfo;
      if (data) {
        const raw = typeof data === 'string' ? data : JSON.stringify(data);
        const m = String(raw || '').match(/"user_id"\s*:\s*"?(\d+)|"userId"\s*:\s*"?(\d+)|"uid"\s*:\s*"?(\d+)/);
        if (m) return m[1] || m[2] || m[3] || '';
      }
    } catch (e) {}
    return '';
  })();
  const elementText = value => {
    if (value === null || value === undefined) return '';
    if (typeof value === 'string' || typeof value === 'number') return String(value);
    if (Array.isArray(value)) return value.map(elementText).join('');
    if (typeof value === 'object') {
      for (const key of ['text', 'content', 'value', 'name']) {
        if (value[key] !== null && value[key] !== undefined) return elementText(value[key]);
      }
    }
    return '';
  };
  const out = [];
  for (const item of props.list) {
    const rawID = String((item && (item.id || item.feedId || item.bizId)) || '');
    if (!rawID) continue;
    let preview = null;
    try { preview = props.getPreviewById(rawID); } catch (e) {}
    if (!preview || typeof preview !== 'object') continue;
    const name = String(preview.name || '').trim();
    if (!name) continue;
    const unread = Number(preview.unreadCount || 0) || 0;
    const muted = preview.isRemind === false;
    const digest = (preview.digest && typeof preview.digest === 'object') ? preview.digest : {};
    const previewText = elementText(digest.elements).replace(/\s+/g, ' ').trim().slice(0, 300);
    const rawChatter = Array.isArray(digest.chatterIds) ? digest.chatterIds : (digest.chatterIds ? [digest.chatterIds] : []);
    const chatter = rawChatter.map(v => String(v));
    const mentionMe = !!selfID && chatter.includes(selfID);
    const mentionAll = chatter.some(v => v.toLowerCase() === 'all');
    const rawTime = preview.displayTime !== undefined && preview.displayTime !== null ? preview.displayTime : (digest.displayTime !== undefined ? digest.displayTime : '');
    const time = (typeof rawTime === 'string' || typeof rawTime === 'number') ? String(rawTime).trim() : '';
    out.push({
      id: String(preview.feedId || rawID),
      name: name,
      preview: previewText,
      unread: unread,
      muted: muted,
      time: time,
      mention_me: mentionMe,
      mention_all: mentionAll,
      mention_ids: chatter
    });
  }
  let loader = null;
  if (window.__fsFeedLoader) {
    const L = window.__fsFeedLoader;
    loader = {active: !!L.active, paused: !!L.paused, done: !!L.done, len: out.length};
  }
  return JSON.stringify({ok: true, chats: out, loader: loader});
})()`

const feedLoaderJS = `(() => {
  ` + feishuHelpersJS + `
  const list = __fsChatList();
  if (!list) return JSON.stringify({ok: false, reason: 'no-main-list'});
  const props = __fsFeedListProps(list);
  if (!props) return JSON.stringify({ok: false, reason: 'no-feed-props'});
  let L = window.__fsFeedLoader;
  let started = false;
  if (!L || !L.gen) {
    L = {
      gen: String(Date.now()) + '-' + Math.random().toString(36).slice(2),
      active: true,
      paused: false,
      pausedAt: 0,
      done: false
    };
    window.__fsFeedLoader = L;
    started = true;
  } else if (!L.done) {
    L.active = true;
  }
  return JSON.stringify({
    ok: true,
    started: started,
    gen: L.gen,
    len: props.list.length,
    loader: {active: !!L.active, paused: !!L.paused, done: !!L.done}
  });
})()`

const feedLoaderStepJS = `(() => {
  ` + feishuHelpersJS + `
  const el = __fsChatList();
  if (!el) return JSON.stringify({ok: false, reason: 'no-main-list'});
  const props = __fsFeedListProps(el);
  if (!props) return JSON.stringify({ok: false, reason: 'no-feed-props'});
  const L = window.__fsFeedLoader;
  if (!L) return JSON.stringify({ok: false, reason: 'no-loader-state'});
  const len = props.list.length;
  if (L.done) return JSON.stringify({ok: true, done: true, paused: !!L.paused, len: len});
  if (L.paused) {
    if (L.pausedAt && Date.now() - L.pausedAt > 15000) {
      L.paused = false;
    } else {
      return JSON.stringify({ok: true, done: false, paused: true, len: len});
    }
  }
  const max = Math.max(el.scrollHeight - el.clientHeight, 0);
  try {
    el.dispatchEvent(new MouseEvent('mousedown', {bubbles: true, cancelable: true}));
    el.dispatchEvent(new MouseEvent('mouseup', {bubbles: true, cancelable: true}));
  } catch (e) {}
  let action = 'bottom';
  if (el.scrollTop < max - 2) {
    el.scrollTop = max;
  } else {
    el.scrollTop = Math.max(max - 140, 0);
    action = 'nudge';
  }
  el.dispatchEvent(new Event('scroll', {bubbles: true}));
  try {
    el.dispatchEvent(new WheelEvent('wheel', {bubbles: true, cancelable: true, deltaY: 240}));
  } catch (e) {}
  return JSON.stringify({ok: true, done: false, paused: false, len: len, action: action});
})()`

const feedLoaderMarkDoneJS = `(() => {
  const L = window.__fsFeedLoader;
  if (L) {
    L.active = false;
    L.done = true;
    L.paused = false;
  }
  return 'done';
})()`

const feedLoaderPauseJS = `(() => {
  const L = window.__fsFeedLoader;
  if (!L) return 'no-loader';
  L.paused = true;
  L.pausedAt = Date.now();
  return 'paused';
})()`

const feedLoaderResumeJS = `(() => {
  const L = window.__fsFeedLoader;
  if (!L || L.done) return 'idle';
  L.paused = false;
  L.pausedAt = 0;
  L.active = true;
  return 'resumed';
})()`

const chatListMetricsJS = `(() => {
  ` + feishuHelpersJS + `
  const el = __fsChatList();
  if (!el) return JSON.stringify({exists: false});
  const max = Math.max(el.scrollHeight - el.clientHeight, 0);
  return JSON.stringify({exists: true, top: el.scrollTop, max: max, scrollHeight: el.scrollHeight, clientHeight: el.clientHeight});
})()`

const chatListScrollTopJS = `(() => {
  ` + feishuHelpersJS + `
  const el = __fsChatList();
  if (!el) return 'no-list';
  el.scrollTop = 0;
  el.dispatchEvent(new Event('scroll', {bubbles: true}));
  return 'ok';
})()`

func messageSnapshotJS(includeHidden bool) string {
	mainFilter := "\n    els = els.filter(visible);"
	fallbackFilter := ".filter(visible)"
	if includeHidden {
		mainFilter = ""
		fallbackFilter = ""
	}
	return `(() => {
  const pick = (root, sels) => {
    for (const s of sels) {
      const el = root.querySelector(s);
      if (el) return el;
    }
    return null;
  };
  const textOf = el => el ? (el.innerText || el.textContent || '').replace(/\u00a0/g, ' ').trim() : '';
  const visible = el => !!(el && (el.offsetWidth || el.offsetHeight || el.getClientRects().length));
  const idOf = el => {
    const ds = el.dataset || {};
    const raw = el.getAttribute('data-message-id') || el.getAttribute('data-msg-id') || el.getAttribute('data-id') ||
      el.id || ds.messageId || ds.msgId || '';
    if (raw) return String(raw).trim();
    for (const k of Object.keys(el)) {
      if (!k.startsWith('__react')) continue;
      const root = el[k];
      if (root && typeof root.key === 'string' && root.key) return String(root.key).replace(/^\.?\$/, '');
    }
    return '';
  };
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
  const normalizeURL = raw => {
    let u = String(raw || '').trim();
    if (!u) return '';
    u = u.replace(/&amp;/g, '&');
    if (u.startsWith('//')) u = 'https:' + u;
    else if (u.startsWith('/')) {
      try { u = new URL(u, location.origin).href; } catch (e) { u = (location.origin || '') + u; }
    }
    if (!/^https?:\/\//i.test(u)) return '';
    return u;
  };
  const linksOf = root => {
    if (!root) return [];
    const out = [];
    const seen = new Set();
    const add = u => {
      if (!u || seen.has(u)) return;
      seen.add(u);
      out.push(u);
    };
    for (const a of root.querySelectorAll('a[href], [data-href], [data-url], [data-link]')) {
      if (a.closest && a.closest('[class*="avatar"], [class*="Avatar"]')) continue;
      const raw = a.href || a.getAttribute('href') || a.getAttribute('data-href') || a.getAttribute('data-url') || a.getAttribute('data-link');
      add(normalizeURL(raw));
      if (out.length >= 10) return out;
    }
    const html = root.outerHTML || '';
    const re = /https?:\/\/[^\s"'<>\\]+/gi;
    const docPath = /(?:feishu\.cn|larksuite\.com)\/(?:docx|docs|wiki|sheets|base|file|drive|minutes|slides|mindnotes)\//i;
    let m;
    while ((m = re.exec(html)) && out.length < 10) {
      const raw = m[0].replace(/&amp;/g, '&').replace(/[),.;]+$/, '');
      if (!docPath.test(raw)) continue;
      add(normalizeURL(raw));
    }
    return out;
  };
  const timeRe = /^(?:昨天|前天|(?:星期|周)[一二三四五六日天])?\s*\d{1,2}:\d{2}(?::\d{2})?$|^\d{1,2}[-/]\d{1,2}\s+\d{1,2}:\d{2}$/;
  let els = [...document.querySelectorAll('.js-message-item')];
  if (els.length) {` + mainFilter + `
  } else {
    els = [...document.querySelectorAll('[class*="message-item"], [class*="messageItem"], [data-message-id], [data-msg-id]')]` + fallbackFilter + `;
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
    const links = linksOf(el);
    if (links.length) {
      const missing = links.filter(u => !body.includes(u));
      if (missing.length) body = body ? body + '\n' + missing.join('\n') : missing.join('\n');
    }
    if (!body && images.length === 0) continue;
    items.push({id: idOf(el), sender, time, text: body, self, images});
  }
  return JSON.stringify(items);
})()`
}

var messagesJS = messageSnapshotJS(false)
var messagesHistoryJS = messageSnapshotJS(true)

const messageScrollerFinderJS = `
  const __fsMessageScroller = () => {
    const items = [...document.querySelectorAll('.js-message-item')];
    for (const item of items) {
      let p = item.parentElement;
      while (p && p !== document.body) {
        if (p.classList && p.classList.contains('scroller') && p.scrollHeight > p.clientHeight) return p;
        p = p.parentElement;
      }
    }
    for (const item of items) {
      let p = item.parentElement;
      while (p && p !== document.body) {
        const oy = getComputedStyle(p).overflowY;
        if ((oy === 'auto' || oy === 'scroll') && p.scrollHeight > p.clientHeight) return p;
        p = p.parentElement;
      }
    }
    const scrollers = [...document.querySelectorAll('.scroller')].filter(s => s.scrollHeight > s.clientHeight);
    return scrollers.length ? scrollers[scrollers.length - 1] : null;
  };
`

const messageScrollerMetricsJS = `(() => {` + messageScrollerFinderJS + `
  const el = __fsMessageScroller();
  if (!el) return JSON.stringify({exists: false});
  const max = Math.max(el.scrollHeight - el.clientHeight, 0);
  return JSON.stringify({exists: true, top: el.scrollTop, max: max, scrollHeight: el.scrollHeight, clientHeight: el.clientHeight});
})()`

const messageScrollTopJS = `(() => {` + messageScrollerFinderJS + `
  const el = __fsMessageScroller();
  if (!el) return JSON.stringify({ok: false, exists: false});
  el.scrollTop = 0;
  el.dispatchEvent(new Event('scroll', {bubbles: true}));
  try { el.dispatchEvent(new WheelEvent('wheel', {bubbles: true, cancelable: true, deltaY: -600})); } catch (e) {}
  const max = Math.max(el.scrollHeight - el.clientHeight, 0);
  return JSON.stringify({ok: true, exists: true, top: el.scrollTop, max: max, scrollHeight: el.scrollHeight, clientHeight: el.clientHeight});
})()`

const messageScrollBottomJS = `(() => {` + messageScrollerFinderJS + `
  const el = __fsMessageScroller();
  if (!el) return JSON.stringify({ok: false, exists: false});
  const max = Math.max(el.scrollHeight - el.clientHeight, 0);
  el.scrollTop = max;
  el.dispatchEvent(new Event('scroll', {bubbles: true}));
  try { el.dispatchEvent(new WheelEvent('wheel', {bubbles: true, cancelable: true, deltaY: 600})); } catch (e) {}
  return JSON.stringify({ok: true, exists: true, top: el.scrollTop, max: max, scrollHeight: el.scrollHeight, clientHeight: el.clientHeight});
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

func chatTargetMatchJS(target chatTarget) string {
	idJSON, _ := json.Marshal(strings.TrimSpace(target.ID))
	nameJSON, _ := json.Marshal(strings.TrimSpace(target.Name))
	indexExpr := "null"
	if target.Index != nil {
		indexExpr = strconv.Itoa(*target.Index)
	}
	return fmt.Sprintf(`
  const wantID = %s, wantName = %s, wantIndex = %s;
  const chats = __fsChatEls();
  let el = null;
  if (wantID || wantName) {
    el = chats.find(c => {
      if (wantID && __fsChatID(c) !== wantID) return false;
      if (wantName && __fsChatName(c) !== wantName) return false;
      return true;
    }) || null;
  } else if (wantIndex !== null) {
    el = chats[wantIndex] || null;
  }
`, string(idJSON), string(nameJSON), indexExpr)
}

func chatPointJSForTarget(target chatTarget) string {
	return fmt.Sprintf(`(() => {
  %s
  %s
  if (!el) return 'null';
  el.scrollIntoView({block: 'center', inline: 'nearest', behavior: 'instant'});
  const r = el.getBoundingClientRect();
  if (!r.width || !r.height) return 'null';
  const want = wantName || __fsChatName(el);
  let nameEl = null;
  for (const node of el.querySelectorAll('*')) {
    if (node.children.length === 0 && __fsText(node) === want) { nameEl = node; break; }
  }
  let x = Math.round(r.left + r.width / 2);
  let y = Math.round(r.top + Math.min(r.height / 2, 24));
  if (nameEl) {
    const nr = nameEl.getBoundingClientRect();
    if (nr.width && nr.height) {
      x = Math.round(nr.left + nr.width / 2);
      y = Math.round(nr.top + nr.height / 2);
    }
  }
  if (x < 0 || y < 0 || x >= window.innerWidth || y >= window.innerHeight) return 'null';
  const hit = document.elementFromPoint(x, y);
  if (!hit || (hit !== el && !el.contains(hit))) return 'null';
  return JSON.stringify({x, y, id: __fsChatID(el), name: __fsChatName(el)});
})()`, feishuHelpersJS, chatTargetMatchJS(target))
}

func chatListJumpToTargetJS(target chatTarget) string {
	idJSON, _ := json.Marshal(strings.TrimSpace(target.ID))
	nameJSON, _ := json.Marshal(strings.TrimSpace(target.Name))
	return fmt.Sprintf(`(() => {
  %s
  const wantID = %s, wantName = %s;
  const list = __fsChatList();
  if (!list) return JSON.stringify({exists: false, foundIndex: false});
  const props = __fsFeedListProps(list);
  let idx = -1, total = 0;
  if (props) {
    total = props.list.length;
    for (let i = 0; i < props.list.length; i++) {
      const item = props.list[i];
      const rawID = String((item && (item.id || item.feedId || item.bizId)) || '');
      if (!rawID) continue;
      let preview = null;
      try { preview = props.getPreviewById(rawID); } catch (e) {}
      const previewID = String((preview && preview.feedId) || rawID);
      if (wantID && (rawID === wantID || previewID === wantID)) { idx = i; break; }
      if (wantName && preview && String(preview.name || '').trim() === wantName) { idx = i; break; }
    }
  }
  if (idx < 0) return JSON.stringify({exists: true, foundIndex: false, total: total});
  const max = Math.max(list.scrollHeight - list.clientHeight, 0);
  const frac = total > 1 ? idx / (total - 1) : 0;
  list.scrollTop = Math.round(max * frac);
  list.dispatchEvent(new Event('scroll', {bubbles: true}));
  try { list.dispatchEvent(new WheelEvent('wheel', {bubbles: true, cancelable: true, deltaY: 0})); } catch (e) {}
  return JSON.stringify({exists: true, foundIndex: true, idx: idx, total: total, top: list.scrollTop, max: max});
})()`, feishuHelpersJS, string(idJSON), string(nameJSON))
}

func chatListSetTopJS(top int) string {
	return fmt.Sprintf(`(() => {
  %s
  const el = __fsChatList();
  if (!el) return JSON.stringify({exists: false});
  const max = Math.max(el.scrollHeight - el.clientHeight, 0);
  el.scrollTop = Math.min(Math.max(%d, 0), max);
  el.dispatchEvent(new Event('scroll', {bubbles: true}));
  try { el.dispatchEvent(new WheelEvent('wheel', {bubbles: true, cancelable: true, deltaY: 0})); } catch (e) {}
  return JSON.stringify({exists: true, top: el.scrollTop, max: max, scrollHeight: el.scrollHeight, clientHeight: el.clientHeight});
})()`, feishuHelpersJS, top)
}

func chatListScrollStepJS(frac float64) string {
	if frac <= 0 || frac > 1 {
		frac = 0.7
	}
	return fmt.Sprintf(`(() => {
  %s
  const el = __fsChatList();
  if (!el) return JSON.stringify({exists: false});
  const max = Math.max(el.scrollHeight - el.clientHeight, 0);
  let step = Math.floor(el.clientHeight * %g);
  if (step < 120) step = 120;
  el.scrollTop = Math.min(el.scrollTop + step, max);
  el.dispatchEvent(new Event('scroll', {bubbles: true}));
  try { el.dispatchEvent(new WheelEvent('wheel', {bubbles: true, cancelable: true, deltaY: step})); } catch (e) {}
  return JSON.stringify({exists: true, top: el.scrollTop, max: max, scrollHeight: el.scrollHeight, clientHeight: el.clientHeight});
})()`, feishuHelpersJS, frac)
}

func chatClickJSForTarget(target chatTarget) string {
	return fmt.Sprintf(`(() => {
  %s
  %s
  if (!el) return 'noel';
  el.scrollIntoView({block: 'center', inline: 'nearest', behavior: 'instant'});
  const want = wantName || __fsChatName(el);
  let target = null;
  for (const node of el.querySelectorAll('*')) {
    if (node.children.length === 0 && __fsText(node) === want) { target = node; break; }
  }
  target = target ? (target.parentElement || target) : el;
  const r = target.getBoundingClientRect();
  const x = Math.round(r.left + r.width / 2);
  const y = Math.round(r.top + r.height / 2);
  const base = {bubbles: true, cancelable: true, composed: true, clientX: x, clientY: y, view: window};
  const seq = [
    ['pointerover', PointerEvent, {...base, button: -1, buttons: 0, pointerId: 1, pointerType: 'mouse', isPrimary: true}],
    ['mouseover', MouseEvent, {...base, button: 0, buttons: 0}],
    ['pointermove', PointerEvent, {...base, button: -1, buttons: 0, pointerId: 1, pointerType: 'mouse', isPrimary: true}],
    ['mousemove', MouseEvent, {...base, button: 0, buttons: 0}],
    ['pointerdown', PointerEvent, {...base, button: 0, buttons: 1, pointerId: 1, pointerType: 'mouse', isPrimary: true}],
    ['mousedown', MouseEvent, {...base, button: 0, buttons: 1}],
    ['pointerup', PointerEvent, {...base, button: 0, buttons: 0, pointerId: 1, pointerType: 'mouse', isPrimary: true}],
    ['mouseup', MouseEvent, {...base, button: 0, buttons: 0}],
    ['click', MouseEvent, {...base, button: 0, buttons: 0}]
  ];
  for (const [type, Ctor, init] of seq) target.dispatchEvent(new Ctor(type, init));
  target.click();
  return 'ok';
})()`, feishuHelpersJS, chatTargetMatchJS(target))
}

const currentChatTitleJS = `(() => {
  const el = document.querySelector('.chatWindow_chatName') || document.querySelector('.chat-tab-name');
  return el ? (el.innerText || el.textContent || '').trim() : '';
})()`

func (b *Browser) currentChatTitle(ctx context.Context) (string, error) {
	raw, err := b.eval(ctx, currentChatTitleJS)
	if err != nil {
		return "", err
	}
	return StringValue(raw)
}

func (b *Browser) waitChatTitle(ctx context.Context, want string, timeout time.Duration) error {
	if want == "" {
		return nil
	}
	deadline := time.Now().Add(timeout)
	var last string
	var lastErr error
	for {
		got, err := b.currentChatTitle(ctx)
		if err == nil {
			last = got
			if got == want {
				return nil
			}
		} else {
			lastErr = err
		}
		if !time.Now().Before(deadline) {
			if last == "" && lastErr != nil {
				return fmt.Errorf("verify chat %q: %w", want, lastErr)
			}
			return fmt.Errorf("chat target mismatch: page shows %q, want %q", last, want)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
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
		ID         string `json:"id"`
		Name       string `json:"name"`
		Preview    string `json:"preview"`
		Time       string `json:"time"`
		Unread     int    `json:"unread"`
		Muted      bool   `json:"muted"`
		MentionMe  bool   `json:"mention_me"`
		MentionAll bool   `json:"mention_all"`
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
			ID:         strings.TrimSpace(it.ID),
			Index:      len(out),
			Name:       name,
			Preview:    strings.TrimSpace(it.Preview),
			Time:       strings.TrimSpace(it.Time),
			Unread:     it.Unread,
			Muted:      it.Muted,
			MentionMe:  it.MentionMe,
			MentionAll: it.MentionAll,
		})
	}
	return out, nil
}

// ParseMessages decodes the JSON string produced by messagesJS.
func ParseMessages(raw string) ([]Message, error) {
	records, err := parseMessageRecords(raw, defaultMessagesLimit)
	if err != nil {
		return nil, err
	}
	messages := make([]Message, len(records))
	for i, rec := range records {
		msg := rec.Message
		msg.Index = i
		messages[i] = msg
	}
	return messages, nil
}

type messageRecord struct {
	Message Message
	Key     string
}

func parseMessageRecords(raw string, max int) ([]messageRecord, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" || raw == "[]" {
		return []messageRecord{}, nil
	}
	var items []struct {
		ID     string   `json:"id"`
		Sender string   `json:"sender"`
		Time   string   `json:"time"`
		Text   string   `json:"text"`
		Self   bool     `json:"self"`
		Images []string `json:"images"`
	}
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, fmt.Errorf("decode messages: %w", err)
	}
	out := make([]messageRecord, 0, len(items))
	occurrence := make(map[string]int, len(items))
	for _, it := range items {
		text := strings.TrimSpace(it.Text)
		images := make([]string, 0, len(it.Images))
		seen := make(map[string]struct{}, len(it.Images))
		for _, rawImg := range it.Images {
			u := strings.TrimSpace(rawImg)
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
		if max > 0 && len(out) >= max {
			break
		}
		msg := Message{
			Sender: strings.TrimSpace(it.Sender),
			Time:   strings.TrimSpace(it.Time),
			Text:   text,
			Self:   it.Self,
		}
		if len(images) > 0 {
			msg.Images = images
		}
		out = append(out, messageRecord{Message: msg, Key: messageKey(it.ID, msg, occurrence)})
	}
	return out, nil
}

func messageKey(domID string, msg Message, occurrence map[string]int) string {
	if id := strings.TrimSpace(domID); id != "" {
		return "id:" + id
	}
	self := "0"
	if msg.Self {
		self = "1"
	}
	base := strings.Join([]string{
		"msg", msg.Sender, msg.Time, msg.Text, self, strings.Join(msg.Images, "\x1e"),
	}, "\x1f")
	n := occurrence[base]
	occurrence[base] = n + 1
	if n == 0 {
		return base
	}
	return fmt.Sprintf("%s\x1f%d", base, n)
}

const (
	defaultMessagesLimit = 200
	maxMessagesLimit     = 1000
)

var (
	messageHistoryStepWait     = 600 * time.Millisecond
	messageHistoryMaxDuration  = 20 * time.Second
	messageHistoryMaxRounds    = 40
	messageHistoryStableRounds = 3
)

func normalizeMessagesLimit(limit int) (int, error) {
	if limit < 0 {
		return 0, fmt.Errorf("limit must be >= 0")
	}
	if limit == 0 {
		return defaultMessagesLimit, nil
	}
	if limit > maxMessagesLimit {
		return maxMessagesLimit, nil
	}
	return limit, nil
}

func chatFingerprint(chats []Chat) string {
	var b strings.Builder
	for _, c := range chats {
		b.WriteString(c.ID)
		b.WriteByte('\x1f')
		b.WriteString(c.Name)
		b.WriteByte('\n')
	}
	return b.String()
}

const (
	chatCacheFilename   = "chats-cache.json"
	chatListWarmTarget  = 42
	chatListWarmWait    = 3 * time.Second
	chatListWarmPoll    = 140 * time.Millisecond
	chatListCacheMaxAge = 30 * time.Second
	feedLoaderStepDelay = 240 * time.Millisecond
	feedLoaderIdleDone  = 5 * time.Second
	feedLoaderMaxLife   = 4 * time.Minute
)

type feedLoaderState struct {
	Active bool `json:"active"`
	Paused bool `json:"paused"`
	Done   bool `json:"done"`
	Len    int  `json:"len"`
}

type feedChatsPayload struct {
	OK     bool             `json:"ok"`
	Reason string           `json:"reason"`
	Chats  []Chat           `json:"chats"`
	Loader *feedLoaderState `json:"loader"`
}

type feedLoaderEnvelope struct {
	OK      bool             `json:"ok"`
	Reason  string           `json:"reason"`
	Started bool             `json:"started"`
	Gen     string           `json:"gen"`
	Len     int              `json:"len"`
	Loader  *feedLoaderState `json:"loader"`
}

type chatListMetrics struct {
	Exists       bool `json:"exists"`
	Top          int  `json:"top"`
	Max          int  `json:"max"`
	ScrollHeight int  `json:"scrollHeight"`
	ClientHeight int  `json:"clientHeight"`
}

func decodeStringJSON(raw json.RawMessage, out any) error {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	return json.Unmarshal([]byte(s), out)
}

func (b *Browser) evalJSONString(ctx context.Context, expr string, out any) error {
	raw, err := b.eval(ctx, expr)
	if err != nil {
		return err
	}
	return decodeStringJSON(raw, out)
}

func (b *Browser) readFeedChats(ctx context.Context) (feedChatsPayload, error) {
	var payload feedChatsPayload
	if err := b.evalJSONString(ctx, feedChatsJS, &payload); err != nil {
		return feedChatsPayload{}, fmt.Errorf("read feed chats: %w", err)
	}
	return payload, nil
}

func (b *Browser) chatListMetrics(ctx context.Context) (chatListMetrics, error) {
	var metrics chatListMetrics
	if err := b.evalJSONString(ctx, chatListMetricsJS, &metrics); err != nil {
		return chatListMetrics{}, err
	}
	return metrics, nil
}

func chatCacheFilePath(dir string) string {
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	return filepath.Join(dir, chatCacheFilename)
}

func loadChatCache(dir string) []Chat {
	path := chatCacheFilePath(dir)
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var payload struct {
		Chats []Chat `json:"chats"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil
	}
	return dedupeChats(payload.Chats)
}

func saveChatCache(dir string, chats []Chat) error {
	path := chatCacheFilePath(dir)
	if path == "" || len(chats) == 0 {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(struct {
		Chats []Chat `json:"chats"`
	}{Chats: chats})
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func chatKey(c Chat) string {
	if id := strings.TrimSpace(c.ID); id != "" {
		return "id:" + id
	}
	return "name:" + strings.TrimSpace(c.Name)
}

func indexChats(chats []Chat) []Chat {
	out := make([]Chat, 0, len(chats))
	for _, c := range chats {
		if strings.TrimSpace(c.Name) == "" {
			continue
		}
		c.Index = len(out)
		out = append(out, c)
	}
	return out
}

func dedupeChats(chats []Chat) []Chat {
	seen := make(map[string]bool, len(chats))
	out := make([]Chat, 0, len(chats))
	for _, c := range chats {
		k := chatKey(c)
		if k == "name:" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, c)
	}
	return indexChats(out)
}

func mergeChatsPreserveOrder(live, cached []Chat) []Chat {
	liveByKey := make(map[string]Chat, len(live))
	for _, c := range live {
		if k := chatKey(c); k != "name:" {
			liveByKey[k] = c
		}
	}
	seen := make(map[string]bool, len(cached)+len(live))
	out := make([]Chat, 0, len(cached)+len(live))
	for _, c := range cached {
		k := chatKey(c)
		if k == "name:" || seen[k] {
			continue
		}
		if lc, ok := liveByKey[k]; ok {
			c = lc
		}
		seen[k] = true
		out = append(out, c)
	}
	var extra []Chat
	for _, c := range live {
		k := chatKey(c)
		if k == "name:" || seen[k] {
			continue
		}
		seen[k] = true
		extra = append(extra, c)
	}
	if len(extra) > 0 {
		out = append(extra, out...)
	}
	return indexChats(out)
}

func (b *Browser) startFeedLoader(gen string) {
	if gen == "" {
		return
	}
	b.feedMu.Lock()
	if b.feedGen == gen && b.feedCancel != nil {
		b.feedMu.Unlock()
		return
	}
	if b.feedCancel != nil {
		b.feedCancel()
		b.feedCancel = nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), feedLoaderMaxLife)
	b.feedGen = gen
	b.feedCancel = cancel
	b.feedMu.Unlock()
	go b.runFeedLoader(ctx, gen)
}

func (b *Browser) runFeedLoader(ctx context.Context, gen string) {
	defer func() {
		b.feedMu.Lock()
		if b.feedGen == gen {
			b.feedCancel = nil
		}
		b.feedMu.Unlock()
	}()
	lastLen := -1
	lastChange := time.Now()
	for {
		if ctx.Err() != nil {
			return
		}
		raw, err := b.eval(ctx, feedLoaderStepJS)
		if err != nil {
			return
		}
		var step struct {
			OK     bool `json:"ok"`
			Done   bool `json:"done"`
			Paused bool `json:"paused"`
			Len    int  `json:"len"`
		}
		if decodeStringJSON(raw, &step) != nil || !step.OK {
			return
		}
		now := time.Now()
		if step.Paused {
			lastChange = now
		} else if step.Len != lastLen {
			lastLen = step.Len
			lastChange = now
		}
		if step.Done {
			return
		}
		if !step.Paused && step.Len > 0 && now.Sub(lastChange) >= feedLoaderIdleDone {
			stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_, _ = b.eval(stopCtx, feedLoaderMarkDoneJS)
			cancel()
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(feedLoaderStepDelay):
		}
	}
}

// FetchChats reads the main conversation list from the messenger page. The
// feeds list virtualizes and paginates, so a page-side loader scrolls to load
// older chats in the background while this reads the loaded React preview
// metadata immediately. A disk cache keeps the list stable across restarts.
func (b *Browser) FetchChats(ctx context.Context) ([]Chat, error) {
	if err := b.ensurePage(ctx); err != nil {
		return nil, err
	}
	b.chatCacheMu.Lock()
	if !b.chatCacheLoaded {
		b.chatCache = loadChatCache(b.state.Dir)
		b.chatCacheLoaded = true
	}
	cached := append([]Chat(nil), b.chatCache...)
	needWarm := !b.chatWarm && len(cached) == 0
	b.chatCacheMu.Unlock()

	usingFeed := false
	var loader feedLoaderState
	var live []Chat
	var env feedLoaderEnvelope
	if err := b.evalJSONString(ctx, feedLoaderJS, &env); err != nil {
		return nil, err
	}
	if env.OK {
		if env.Loader != nil {
			loader = *env.Loader
		}
		if !loader.Done {
			b.startFeedLoader(env.Gen)
		}
		payload, err := b.readFeedChats(ctx)
		if err != nil {
			return nil, err
		}
		if payload.Loader != nil {
			loader = *payload.Loader
		}
		if payload.OK {
			usingFeed = true
			live = payload.Chats
		}
	}
	if !usingFeed {
		domChats, err := b.fetchChatsDOM(ctx)
		if err != nil {
			return nil, err
		}
		live = domChats
		loader.Done = true
	}

	if needWarm && len(cached) == 0 && usingFeed && !loader.Done && len(live) < chatListWarmTarget {
		deadline := time.Now().Add(chatListWarmWait)
		for len(live) < chatListWarmTarget && time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(chatListWarmPoll):
			}
			payload, err := b.readFeedChats(ctx)
			if err != nil {
				break
			}
			if payload.Loader != nil {
				loader = *payload.Loader
			}
			if payload.OK {
				live = payload.Chats
			}
			if loader.Done {
				break
			}
		}
	}
	b.chatCacheMu.Lock()
	b.chatWarm = true
	b.chatCacheMu.Unlock()

	live = dedupeChats(live)
	full := usingFeed && loader.Done
	if !usingFeed && len(cached) == 0 {
		full = true
	}
	var result []Chat
	if full {
		result = live
	} else if len(cached) > 0 {
		result = mergeChatsPreserveOrder(live, cached)
	} else {
		result = live
	}
	b.chatCacheMu.Lock()
	if full && len(live) > 0 {
		b.chatCache = append([]Chat(nil), result...)
		now := time.Now()
		if b.chatCacheSavedAt.IsZero() || now.Sub(b.chatCacheSavedAt) > chatListCacheMaxAge {
			if err := saveChatCache(b.state.Dir, result); err == nil {
				b.chatCacheSavedAt = now
			} else if b.logf != nil {
				b.logf("feishu: save chat cache: %v", err)
			}
		}
	} else if len(cached) > 0 {
		b.chatCache = append([]Chat(nil), result...)
	}
	b.chatCacheMu.Unlock()
	return result, nil
}

// fetchChatsDOM is the DOM-only fallback for page variants without the feeds
// React list. It waits for two consecutive snapshots to agree, so ordering
// changes during a sidebar update cannot silently redirect a later target.
func (b *Browser) fetchChatsDOM(ctx context.Context) ([]Chat, error) {
	deadline := time.Now().Add(domWaitTimeout)
	var prev string
	hasPrev := false
	var chats []Chat
	for {
		raw, err := b.eval(ctx, chatsJS)
		if err != nil {
			return nil, err
		}
		var decoded string
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return nil, fmt.Errorf("decode chats value: %w", err)
		}
		chats, err = ParseChats(decoded)
		if err != nil {
			return nil, err
		}
		if len(chats) > 0 {
			fp := chatFingerprint(chats)
			if hasPrev && fp == prev {
				return chats, nil
			}
			prev, hasPrev = fp, true
		}
		if !time.Now().Before(deadline) {
			return chats, nil
		}
		wait := domPollInterval
		if hasPrev {
			wait = chatStableInterval
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
}

// FetchMessages selects the target conversation and returns its messages in
// chronological order, scrolling the virtualized message list to load older
// history and restoring the view to the bottom afterwards.
func (b *Browser) FetchMessages(ctx context.Context, chat Chat) ([]Message, error) {
	return b.FetchMessagesLimit(ctx, chat, 0)
}

// FetchMessagesLimit is FetchMessages with an explicit maximum message count.
// The default is defaultMessagesLimit (200), clamped to maxMessagesLimit
// (1000); when history is longer than the limit, the newest messages are kept.
func (b *Browser) FetchMessagesLimit(ctx context.Context, chat Chat, limit int) ([]Message, error) {
	maxMessages, err := normalizeMessagesLimit(limit)
	if err != nil {
		return nil, err
	}
	if err := b.clickChat(ctx, chat); err != nil {
		return nil, err
	}
	return fetchMessagesDOM(ctx, b.eval, maxMessages)
}

type messageEvalFunc func(context.Context, string) (json.RawMessage, error)

type messageScrollerInfo struct {
	Exists       bool `json:"exists"`
	OK           bool `json:"ok"`
	Top          int  `json:"top"`
	Max          int  `json:"max"`
	ScrollHeight int  `json:"scrollHeight"`
	ClientHeight int  `json:"clientHeight"`
}

func evalMessageRecords(ctx context.Context, eval messageEvalFunc, expr string, max int) ([]messageRecord, error) {
	raw, err := eval(ctx, expr)
	if err != nil {
		return nil, err
	}
	var decoded string
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, fmt.Errorf("decode messages value: %w", err)
	}
	return parseMessageRecords(decoded, max)
}

func evalJSONStringValue(ctx context.Context, eval messageEvalFunc, expr string, out any) error {
	raw, err := eval(ctx, expr)
	if err != nil {
		return err
	}
	var decoded string
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return fmt.Errorf("decode DOM value: %w", err)
	}
	if strings.TrimSpace(decoded) == "" || decoded == "null" {
		return nil
	}
	return json.Unmarshal([]byte(decoded), out)
}

type messageHistory struct {
	records []messageRecord
	index   map[string]int
}

func newMessageHistory(initial []messageRecord) *messageHistory {
	h := &messageHistory{index: make(map[string]int)}
	for _, rec := range initial {
		if _, ok := h.index[rec.Key]; ok {
			continue
		}
		h.index[rec.Key] = len(h.records)
		h.records = append(h.records, rec)
	}
	return h
}

func (h *messageHistory) len() int { return len(h.records) }

func (h *messageHistory) reindex() {
	h.index = make(map[string]int, len(h.records))
	for i, rec := range h.records {
		h.index[rec.Key] = i
	}
}

// mergeOlder merges a snapshot taken at the top of the message list into the
// accumulated history. New records are placed relative to known overlap; a
// snapshot with no overlap is treated as an older page and prepended.
func (h *messageHistory) mergeOlder(snapshot []messageRecord) int {
	if len(snapshot) == 0 {
		return 0
	}
	unique := make([]messageRecord, 0, len(snapshot))
	seen := make(map[string]struct{}, len(snapshot))
	for _, rec := range snapshot {
		if _, ok := seen[rec.Key]; ok {
			continue
		}
		seen[rec.Key] = struct{}{}
		unique = append(unique, rec)
	}
	insertBefore := make(map[int][]messageRecord)
	pending := make([]messageRecord, 0)
	hasKnown := false
	lastKnown := -1
	for _, rec := range unique {
		if pos, ok := h.index[rec.Key]; ok {
			if len(pending) > 0 {
				insertBefore[pos] = append(insertBefore[pos], pending...)
				pending = pending[:0]
			}
			hasKnown = true
			lastKnown = pos
			continue
		}
		pending = append(pending, rec)
	}
	if len(pending) > 0 {
		if !hasKnown {
			insertBefore[0] = append(insertBefore[0], pending...)
		} else {
			insertBefore[lastKnown+1] = append(insertBefore[lastKnown+1], pending...)
		}
	}
	records := make([]messageRecord, 0, len(h.records)+len(unique))
	added := 0
	addedKeys := make(map[string]struct{})
	for i := 0; i <= len(h.records); i++ {
		for _, rec := range insertBefore[i] {
			if _, exists := h.index[rec.Key]; exists {
				continue
			}
			if _, dup := addedKeys[rec.Key]; dup {
				continue
			}
			addedKeys[rec.Key] = struct{}{}
			records = append(records, rec)
			added++
		}
		if i < len(h.records) {
			records = append(records, h.records[i])
		}
	}
	if added == 0 {
		return 0
	}
	h.records = records
	h.reindex()
	return added
}

func (h *messageHistory) finalize(limit int) []Message {
	records := h.records
	if limit > 0 && len(records) > limit {
		records = records[len(records)-limit:]
	}
	return recordsToMessages(records)
}

func recordsToMessages(records []messageRecord) []Message {
	messages := make([]Message, len(records))
	for i, rec := range records {
		msg := rec.Message
		msg.Index = i
		messages[i] = msg
	}
	return messages
}

// mergeOlderPage merges a top-of-list snapshot for lazy paging and returns only
// the newly discovered older prefix. Unknown records after the first known
// message are ignored so callers can safely prepend the returned slice.
func (h *messageHistory) mergeOlderPage(snapshot []messageRecord) []messageRecord {
	if len(snapshot) == 0 {
		return nil
	}
	unique := make([]messageRecord, 0, len(snapshot))
	seen := make(map[string]struct{}, len(snapshot))
	for _, rec := range snapshot {
		if _, ok := seen[rec.Key]; ok {
			continue
		}
		seen[rec.Key] = struct{}{}
		unique = append(unique, rec)
	}
	cut := len(unique)
	for i, rec := range unique {
		if _, ok := h.index[rec.Key]; ok {
			cut = i
			break
		}
	}
	older := make([]messageRecord, 0, cut)
	for _, rec := range unique[:cut] {
		if _, ok := h.index[rec.Key]; ok {
			continue
		}
		older = append(older, rec)
	}
	if len(older) == 0 {
		return nil
	}
	h.mergeOlder(older)
	return older
}

func waitMessageRecords(ctx context.Context, eval messageEvalFunc, expr string) ([]messageRecord, error) {
	deadline := time.Now().Add(domWaitTimeout)
	for {
		records, err := evalMessageRecords(ctx, eval, expr, maxMessagesLimit)
		if err != nil {
			return nil, err
		}
		if len(records) > 0 || !time.Now().Before(deadline) {
			return records, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}

func fetchLatestMessagesDOM(ctx context.Context, eval messageEvalFunc) ([]messageRecord, bool, error) {
	records, err := waitMessageRecords(ctx, eval, messagesJS)
	if err != nil {
		return nil, false, err
	}
	if len(records) == 0 {
		return records, false, nil
	}
	var metrics messageScrollerInfo
	if err := evalJSONStringValue(ctx, eval, messageScrollerMetricsJS, &metrics); err != nil {
		return nil, false, err
	}
	return records, metrics.Exists && metrics.Max > 0, nil
}

// FetchLatestMessages selects chat, waits for the latest visible messages and
// reports whether the message scroller has overflow that may hold older
// history. It does not scroll through history or preload other conversations.
func (b *Browser) FetchLatestMessages(ctx context.Context, chat Chat) ([]messageRecord, bool, error) {
	if err := b.clickChat(ctx, chat); err != nil {
		return nil, false, err
	}
	return fetchLatestMessagesDOM(ctx, b.eval)
}

func fetchOlderMessageSnapshotDOM(ctx context.Context, eval messageEvalFunc) ([]messageRecord, bool, error) {
	var metrics messageScrollerInfo
	if err := evalJSONStringValue(ctx, eval, messageScrollerMetricsJS, &metrics); err != nil {
		return nil, false, err
	}
	if !metrics.Exists || metrics.Max <= 0 {
		return nil, false, nil
	}
	var step messageScrollerInfo
	if err := evalJSONStringValue(ctx, eval, messageScrollTopJS, &step); err != nil {
		return nil, false, err
	}
	if !step.Exists {
		return nil, false, nil
	}
	if err := waitScrollDelay(ctx, messageHistoryStepWait); err != nil {
		return nil, false, err
	}
	records, err := evalMessageRecords(ctx, eval, messagesHistoryJS, maxMessagesLimit)
	if err != nil {
		return nil, false, err
	}
	_ = evalJSONStringValue(ctx, eval, messageScrollBottomJS, &metrics)
	return records, true, nil
}

// FetchOlderMessageSnapshot scrolls the active conversation's message scroller
// to the top to trigger lazy history loading, reads the rendered snapshot, and
// restores the view to the bottom.
func (b *Browser) FetchOlderMessageSnapshot(ctx context.Context) ([]messageRecord, bool, error) {
	return fetchOlderMessageSnapshotDOM(ctx, b.eval)
}

func fetchMessagesDOM(ctx context.Context, eval messageEvalFunc, limit int) ([]Message, error) {
	initial, err := waitMessageRecords(ctx, eval, messagesJS)
	if err != nil {
		return nil, err
	}
	history := newMessageHistory(initial)
	if history.len() == 0 || history.len() >= limit {
		return history.finalize(limit), nil
	}
	var metrics messageScrollerInfo
	if err := evalJSONStringValue(ctx, eval, messageScrollerMetricsJS, &metrics); err != nil {
		return nil, err
	}
	if !metrics.Exists || metrics.Max <= 0 {
		return history.finalize(limit), nil
	}
	start := time.Now()
	stableRounds := 0
	prevHeight := metrics.ScrollHeight
	scrolled := false
	for rounds := 0; rounds < messageHistoryMaxRounds && time.Since(start) < messageHistoryMaxDuration; rounds++ {
		if history.len() >= limit {
			break
		}
		var step messageScrollerInfo
		if err := evalJSONStringValue(ctx, eval, messageScrollTopJS, &step); err != nil {
			return nil, err
		}
		if !step.Exists {
			break
		}
		scrolled = true
		if err := waitScrollDelay(ctx, messageHistoryStepWait); err != nil {
			return nil, err
		}
		snapshot, err := evalMessageRecords(ctx, eval, messagesHistoryJS, maxMessagesLimit)
		if err != nil {
			return nil, err
		}
		added := history.mergeOlder(snapshot)
		if err := evalJSONStringValue(ctx, eval, messageScrollerMetricsJS, &metrics); err != nil {
			return nil, err
		}
		if !metrics.Exists {
			break
		}
		if added == 0 && metrics.ScrollHeight == prevHeight {
			stableRounds++
		} else {
			stableRounds = 0
		}
		prevHeight = metrics.ScrollHeight
		if stableRounds >= messageHistoryStableRounds {
			break
		}
	}
	if scrolled {
		_ = evalJSONStringValue(ctx, eval, messageScrollBottomJS, &metrics)
	}
	return history.finalize(limit), nil
}

// SendMessage selects the target conversation (verifying its title), focuses
// the composer, inserts text and presses Enter. The real page performs sending
// with its own session and protocol.
func (b *Browser) SendMessage(ctx context.Context, chat Chat, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("message text is empty")
	}
	if err := b.clickChat(ctx, chat); err != nil {
		return err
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

type chatPoint struct {
	X    int    `json:"x"`
	Y    int    `json:"y"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (b *Browser) chatPointForTarget(ctx context.Context, target chatTarget) (chatPoint, bool, error) {
	raw, err := b.eval(ctx, chatPointJSForTarget(target))
	if err != nil {
		return chatPoint{}, false, err
	}
	var point string
	if err := json.Unmarshal(raw, &point); err != nil {
		return chatPoint{}, false, fmt.Errorf("locate chat %s: %w", target.label(), err)
	}
	if point == "" || point == "null" {
		return chatPoint{}, false, nil
	}
	var pt chatPoint
	if err := json.Unmarshal([]byte(point), &pt); err != nil {
		return chatPoint{}, false, fmt.Errorf("decode chat %s position: %w", target.label(), err)
	}
	return pt, true, nil
}

func waitScrollDelay(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func (b *Browser) locateChatPoint(ctx context.Context, target chatTarget, deadline time.Time) (chatPoint, error) {
	if pt, ok, err := b.chatPointForTarget(ctx, target); err != nil {
		return chatPoint{}, err
	} else if ok {
		return pt, nil
	}
	raw, err := b.eval(ctx, chatListJumpToTargetJS(target))
	if err == nil {
		var jump struct {
			Exists     bool `json:"exists"`
			FoundIndex bool `json:"foundIndex"`
			Max        int  `json:"max"`
		}
		if decodeStringJSON(raw, &jump) == nil && jump.Exists && jump.FoundIndex {
			if err := waitScrollDelay(ctx, 100*time.Millisecond); err != nil {
				return chatPoint{}, err
			}
			if pt, ok, err := b.chatPointForTarget(ctx, target); err != nil {
				return chatPoint{}, err
			} else if ok {
				return pt, nil
			}
			if metrics, err := b.chatListMetrics(ctx); err == nil && metrics.Exists {
				step := (metrics.ClientHeight * 3) / 4
				if step < 120 {
					step = 120
				}
				start := metrics.Top
				for i := 1; i <= 12; i++ {
					for _, offset := range []int{i * step, -i * step} {
						top := start + offset
						if top < 0 {
							top = 0
						}
						if top > metrics.Max {
							top = metrics.Max
						}
						if err := b.evalJSONString(ctx, chatListSetTopJS(top), &struct{}{}); err != nil {
							break
						}
						if err := waitScrollDelay(ctx, 80*time.Millisecond); err != nil {
							return chatPoint{}, err
						}
						if pt, ok, err := b.chatPointForTarget(ctx, target); err != nil {
							return chatPoint{}, err
						} else if ok {
							return pt, nil
						}
					}
				}
			}
		}
	}
	if _, err := b.eval(ctx, chatListScrollTopJS); err != nil {
		return chatPoint{}, err
	}
	if err := waitScrollDelay(ctx, 80*time.Millisecond); err != nil {
		return chatPoint{}, err
	}
	rounds := 0
	for time.Now().Before(deadline) {
		if pt, ok, err := b.chatPointForTarget(ctx, target); err != nil {
			return chatPoint{}, err
		} else if ok {
			return pt, nil
		}
		raw, err := b.eval(ctx, chatListScrollStepJS(0.7))
		if err != nil {
			break
		}
		var metrics chatListMetrics
		if decodeStringJSON(raw, &metrics) != nil || !metrics.Exists {
			break
		}
		if metrics.Top >= metrics.Max-1 {
			rounds++
			if err := waitScrollDelay(ctx, 160*time.Millisecond); err != nil {
				return chatPoint{}, err
			}
			next, nextErr := b.chatListMetrics(ctx)
			if nextErr == nil && next.Exists && next.Max > metrics.Max {
				rounds = 0
				continue
			}
			if rounds >= 3 {
				break
			}
		}
		if err := waitScrollDelay(ctx, 80*time.Millisecond); err != nil {
			return chatPoint{}, err
		}
	}
	return chatPoint{}, fmt.Errorf("chat %s is not in the visible conversation list", target.label())
}

// clickChat selects the target conversation with CDP press/release events and
// verifies the page's chat title before returning. mouseMoved is intentionally
// omitted: headless Chrome delays its reply by about 5 seconds.
func (b *Browser) clickChat(ctx context.Context, chat Chat) error {
	if err := b.ensurePage(ctx); err != nil {
		return err
	}
	target := targetFromChat(chat)
	if target.empty() {
		return fmt.Errorf("chat target is required")
	}
	_, _ = b.eval(ctx, feedLoaderPauseJS)
	defer func() {
		rctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _ = b.eval(rctx, feedLoaderResumeJS)
	}()
	deadline := time.Now().Add(domWaitTimeout)
	pt, err := b.locateChatPoint(ctx, target, deadline)
	if err != nil {
		return err
	}
	if target.Name != "" && pt.Name != "" && pt.Name != target.Name {
		return fmt.Errorf("chat target changed before click: page has %q, want %q", pt.Name, target.Name)
	}
	if target.ID != "" && pt.ID != "" && pt.ID != target.ID {
		return fmt.Errorf("chat id mismatch before click: page has %q, want %q", pt.ID, target.ID)
	}
	steps := []map[string]any{
		{"type": "mousePressed", "x": pt.X, "y": pt.Y, "button": "left", "buttons": 1, "clickCount": 1},
		{"type": "mouseReleased", "x": pt.X, "y": pt.Y, "button": "left", "buttons": 0, "clickCount": 1},
	}
	for _, params := range steps {
		if err := b.ws.call(ctx, b.sessionID, "Input.dispatchMouseEvent", params, nil); err != nil {
			return fmt.Errorf("click chat %s: %w", target.label(), err)
		}
	}
	if target.Name == "" {
		return nil
	}
	if err := b.waitChatTitle(ctx, target.Name, 1500*time.Millisecond); err != nil {
		if _, jerr := b.eval(ctx, chatClickJSForTarget(target)); jerr == nil {
			if werr := b.waitChatTitle(ctx, target.Name, 2*time.Second); werr == nil {
				return nil
			}
		}
		return err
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
