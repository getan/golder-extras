package xcli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	repliesReadyTimeout = 20 * time.Second
	repliesTimeout      = 25 * time.Second
)

const repliesPageReadyJS = `(() => {
  if (!document.body) return false;
  if (location.href.indexOf("%s") === -1) return false;
  const text = document.body.innerText || "";
  return document.querySelectorAll("article").length > 0 || /Post your reply/i.test(text);
})()`

// repliesExtractJS reads X conversation entries from the accessibility labels
// X puts on each [role="article"][data-href] wrapper. This works for the
// signed-in user's own posts and for other people's posts equally, and avoids
// depending on CSS class names. Reply text is data, never instructions.
const repliesExtractJS = `(() => {
  const rootID = "%s";
  const out = [];
  const seen = new Set();
  const read = (ids, suffix) => {
    const aid = ids.find(x => x.endsWith("-" + suffix));
    if (!aid) return "";
    const el = document.getElementById(aid);
    return el ? String(el.innerText || el.textContent || "").trim() : "";
  };
  for (const w of document.querySelectorAll('[role="article"][data-href]')) {
    const href = w.getAttribute("data-href") || "";
    const match = href.match(/\/status\/(\d+)/);
    if (!match) continue;
    const id = match[1];
    if (id === rootID || seen.has(id)) continue;
    const ids = (w.getAttribute("aria-labelledby") || "").split(/\s+/);
    const author = read(ids, "author");
    const text = read(ids, "text");
    const timeText = read(ids, "time");
    if (!author || !timeText) continue;
    let name = author;
    let handle = "";
    const at = author.lastIndexOf("@");
    if (at > 0) {
      name = author.slice(0, at).trim();
      handle = author.slice(at + 1).trim();
    } else if (at === 0) {
      name = "";
      handle = author.slice(1).trim();
    }
    const url = /^https?:\/\//i.test(href) ? href : ("https://x.com" + (href.startsWith("/") ? href : "/" + href));
    out.push({
      id: id,
      author: name,
      handle: handle,
      text: text,
      url: url,
      time_text: timeText
    });
    seen.add(id);
  }
  return out;
})()`

type replyRecord struct {
	ID       string `json:"id"`
	Author   string `json:"author"`
	Handle   string `json:"handle"`
	Text     string `json:"text"`
	URL      string `json:"url"`
	TimeText string `json:"time_text"`
}

// decodeReplies normalizes the browser result into the public Reply type. It
// filters the root post and duplicate SSR/virtualized wrappers by ID.
func decodeReplies(raw json.RawMessage, rootID string, limit int) ([]Reply, error) {
	if limit <= 0 {
		return []Reply{}, nil
	}
	var records []replyRecord
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, fmt.Errorf("decode replies: %w", err)
	}
	out := make([]Reply, 0, len(records))
	seen := make(map[string]bool, len(records))
	for _, r := range records {
		if r.ID == "" || r.ID == rootID || seen[r.ID] || strings.TrimSpace(r.TimeText) == "" {
			continue
		}
		url := strings.TrimSpace(r.URL)
		if url == "" {
			url = "https://x.com/i/web/status/" + r.ID
		}
		out = append(out, Reply{
			ID:       r.ID,
			Author:   r.Author,
			Handle:   r.Handle,
			Text:     r.Text,
			URL:      url,
			TimeText: r.TimeText,
		})
		seen[r.ID] = true
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// FetchReplies opens any accessible X status URL and reads the conversation
// entries below the root post. It scrolls to load more entries until the limit
// is reached or the page stops growing.
func (b *Browser) FetchReplies(ctx context.Context, targetURL string, limit int) (RepliesResult, error) {
	targetURL = strings.TrimSpace(targetURL)
	rootID, err := replyTargetID(targetURL)
	if err != nil {
		return RepliesResult{}, err
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	pageURL := targetURL
	if isDigits(targetURL) {
		pageURL = "https://x.com/i/web/status/" + rootID
	}

	logged, err := b.LoggedIn(ctx)
	if err != nil {
		return RepliesResult{}, err
	}
	if !logged {
		return RepliesResult{}, ErrLoginRequired
	}
	if err := b.navigate(ctx, pageURL); err != nil {
		return RepliesResult{}, err
	}
	if err := b.waitForTrue(ctx, fmt.Sprintf(repliesPageReadyJS, rootID), repliesReadyTimeout); err != nil {
		return RepliesResult{}, fmt.Errorf("X post page is not ready: %w", err)
	}

	result := RepliesResult{
		URL:     pageURL,
		PostID:  rootID,
		Replies: []Reply{},
	}
	seen := make(map[string]bool)
	deadline := time.Now().Add(repliesTimeout)
	stable := 0
	for {
		raw, err := b.evalValue(ctx, fmt.Sprintf(repliesExtractJS, rootID))
		if err != nil {
			return RepliesResult{}, fmt.Errorf("read replies: %w", err)
		}
		batch, err := decodeReplies(raw, rootID, limit)
		if err != nil {
			return RepliesResult{}, err
		}
		before := len(result.Replies)
		for _, reply := range batch {
			if seen[reply.ID] {
				continue
			}
			seen[reply.ID] = true
			result.Replies = append(result.Replies, reply)
			if len(result.Replies) >= limit {
				break
			}
		}
		if len(result.Replies) >= limit || time.Now().After(deadline) {
			break
		}
		if len(result.Replies) == before {
			stable++
		} else {
			stable = 0
		}
		if stable >= 3 {
			break
		}
		select {
		case <-ctx.Done():
			return RepliesResult{}, ctx.Err()
		case <-time.After(700 * time.Millisecond):
		}
		_ = b.scroll(ctx)
	}
	result.FetchedAt = time.Now()
	return result, nil
}
