package xcli

import (
	"encoding/json"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"
)

// ParseTimeline extracts posts from one X GraphQL timeline response. The
// response shape varies by endpoint and feature flag, so this walks the JSON and
// recognises timeline entries instead of binding to one operation name.
func ParseTimeline(body []byte) ([]Post, error) {
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, fmt.Errorf("decode timeline: %w", err)
	}
	var posts []Post
	var walk func(any)
	walk = func(v any) {
		switch n := v.(type) {
		case map[string]any:
			if entries, ok := n["entries"].([]any); ok {
				for _, e := range entries {
					posts = append(posts, parseEntry(e)...)
				}
			}
			if entry, ok := n["entry"].(map[string]any); ok {
				posts = append(posts, parseEntry(entry)...)
			}
			for _, child := range n {
				walk(child)
			}
		case []any:
			for _, child := range n {
				walk(child)
			}
		}
	}
	walk(root)
	return dedupePosts(posts), nil
}

func parseEntry(v any) []Post {
	entry, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	id := stringValue(entry["entryId"])
	if strings.HasPrefix(id, "cursor") || strings.HasPrefix(id, "promoted") ||
		strings.HasPrefix(id, "who-to-follow") || strings.HasPrefix(id, "message") {
		return nil
	}
	content := mapValue(entry, "content")
	if content == nil {
		return nil
	}
	// A conversation module carries its posts in items[].item.itemContent.
	if items, ok := content["items"].([]any); ok && len(items) > 0 {
		var out []Post
		for _, raw := range items {
			item, _ := raw.(map[string]any)
			inner := mapValue(item, "item")
			if inner == nil {
				continue
			}
			if ic := mapValue(inner, "itemContent"); ic != nil {
				if p, ok := parseItemContent(ic); ok {
					out = append(out, p)
				}
				continue
			}
			out = append(out, parseEntry(inner)...)
		}
		return out
	}
	if ic := mapValue(content, "itemContent"); ic != nil {
		if p, ok := parseItemContent(ic); ok {
			return []Post{p}
		}
	}
	return nil
}

func parseItemContent(ic map[string]any) (Post, bool) {
	results := mapValue(ic, "tweet_results")
	if results == nil {
		return Post{}, false
	}
	return parseTweetResult(results["result"])
}

func parseTweetResult(v any) (Post, bool) {
	m, _ := v.(map[string]any)
	if m == nil {
		return Post{}, false
	}
	if stringValue(m["__typename"]) == "TweetWithVisibilityResults" {
		m = mapValue(m, "tweet")
	}
	if m == nil {
		return Post{}, false
	}
	legacy := mapValue(m, "legacy")
	if legacy == nil {
		legacy = map[string]any{}
	}
	id := stringValue(m["rest_id"])
	if id == "" {
		id = stringValue(legacy["id_str"])
	}
	if id == "" {
		return Post{}, false
	}
	userResults := mapValue(mapValue(m, "core"), "user_results")
	if userResults == nil {
		userResults = mapValue(legacy, "user_results")
	}
	name, handle := userName(mapValue(userResults, "result"))

	// A retweet entry points at the original post. Show the original, but keep
	// who retweeted it so the list does not silently change authorship.
	if rt := mapValue(legacy, "retweeted_status_result"); rt != nil {
		if original, ok := parseTweetResult(rt["result"]); ok {
			original.Repost = true
			if original.RepostedBy == "" {
				original.RepostedBy = handle
			}
			return original, true
		}
	}

	details := mapValue(m, "details")
	counts := mapValue(m, "counts")
	text := stringValue(details["full_text"])
	if text == "" {
		text = stringValue(legacy["full_text"])
	}
	if note := mapValue(mapValue(m, "note_tweet"), "note_tweet_results"); note != nil {
		if body := mapValue(note, "result"); body != nil {
			if long := stringValue(body["text"]); long != "" {
				text = long
			}
		}
	}
	post := Post{
		ID:        id,
		Author:    name,
		Handle:    handle,
		CreatedAt: parseTweetCreatedAt(details, legacy),
		Text:      html.UnescapeString(text),
		Replies:   countValue(counts, legacy, "reply_count"),
		Reposts:   countValue(counts, legacy, "retweet_count"),
		Likes:     countValue(counts, legacy, "favorite_count"),
		Quotes:    countValue(counts, legacy, "quote_count"),
		Media:     parseMedia(legacy),
	}
	if views := mapValue(m, "views"); views != nil {
		post.Views = intValue(views["count"])
	}
	if handle != "" {
		post.URL = "https://x.com/" + handle + "/status/" + id
	} else {
		post.URL = "https://x.com/i/web/status/" + id
	}
	return post, true
}

func userName(user map[string]any) (name, handle string) {
	if user == nil {
		return "", ""
	}
	core := mapValue(user, "core")
	name = stringValue(core["name"])
	handle = stringValue(core["screen_name"])
	if name == "" || handle == "" {
		legacy := mapValue(user, "legacy")
		if name == "" {
			name = stringValue(legacy["name"])
		}
		if handle == "" {
			handle = stringValue(legacy["screen_name"])
		}
	}
	return name, handle
}

func parseMedia(legacy map[string]any) []Media {
	entities := mapValue(legacy, "extended_entities")
	if entities == nil {
		entities = mapValue(legacy, "entities")
	}
	raw, _ := entities["media"].([]any)
	var out []Media
	for _, item := range raw {
		m, _ := item.(map[string]any)
		if m == nil {
			continue
		}
		switch stringValue(m["type"]) {
		case "photo":
			if url := stringValue(m["media_url_https"]); url != "" {
				out = append(out, Media{Type: "photo", URL: url})
			}
		case "video", "animated_gif":
			if url := bestVideoURL(m); url != "" {
				poster := stringValue(m["media_url_https"])
				out = append(out, Media{Type: stringValue(m["type"]), URL: url, Poster: poster})
			}
		}
	}
	return out
}

func bestVideoURL(m map[string]any) string {
	info := mapValue(m, "video_info")
	variants, _ := info["variants"].([]any)
	best := ""
	bestBitrate := -1
	for _, raw := range variants {
		variant, _ := raw.(map[string]any)
		if variant == nil || stringValue(variant["content_type"]) != "video/mp4" {
			continue
		}
		url := stringValue(variant["url"])
		if url == "" {
			continue
		}
		bitrate := intValue(variant["bitrate"])
		if bitrate > bestBitrate {
			best, bestBitrate = url, bitrate
		}
	}
	return best
}

func parseTimelineTime(raw string) time.Time {
	for _, layout := range []string{"Mon Jan 02 15:04:05 -0700 2006", time.RFC3339} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t
		}
	}
	return time.Time{}
}

func parseTweetCreatedAt(details, legacy map[string]any) time.Time {
	if details != nil {
		if ms := intValue(details["created_at_ms"]); ms > 0 {
			return time.UnixMilli(int64(ms))
		}
	}
	return parseTimelineTime(stringValue(legacy["created_at"]))
}

func countValue(counts, legacy map[string]any, key string) int {
	if counts != nil {
		if v, ok := counts[key]; ok {
			return intValue(v)
		}
	}
	return intValue(legacy[key])
}

func dedupePosts(posts []Post) []Post {
	seen := make(map[string]bool, len(posts))
	out := posts[:0]
	for _, post := range posts {
		if post.ID == "" || seen[post.ID] {
			continue
		}
		seen[post.ID] = true
		out = append(out, post)
	}
	return out
}

func mapValue(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	v, _ := m[key].(map[string]any)
	return v
}

func stringValue(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case json.Number:
		return s.String()
	case float64:
		return strconv.FormatFloat(s, 'f', -1, 64)
	}
	return ""
}

func intValue(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	case string:
		i, _ := strconv.Atoi(n)
		return i
	}
	return 0
}
