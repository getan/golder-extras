package xhscli

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ParseFeed extracts notes from one Xiaohongshu web API response. It accepts
// the explore homefeed, search results and note detail shapes: all three carry
// note_card-style objects, while detail nests one under data.note.
func ParseFeed(body []byte) ([]Note, error) {
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, fmt.Errorf("decode xiaohongshu response: %w", err)
	}
	var notes []Note
	var walk func(any)
	walk = func(v any) {
		switch n := v.(type) {
		case map[string]any:
			if items, ok := n["items"].([]any); ok {
				for _, raw := range items {
					if note, ok := parseItem(raw); ok {
						notes = append(notes, note)
					}
				}
			}
			if detail := mapValue(n, "note"); detail != nil {
				if note, ok := parseNoteCard("", "", detail); ok {
					notes = append(notes, note)
				}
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
	return dedupeNotes(notes), nil
}

func parseItem(v any) (Note, bool) {
	item, _ := v.(map[string]any)
	if item == nil {
		return Note{}, false
	}
	modelType := stringValue(item["model_type"])
	if modelType != "" && modelType != "note" {
		return Note{}, false
	}
	noteCard := mapValue(item, "note_card")
	if noteCard == nil {
		return Note{}, false
	}
	id := stringValue(item["id"])
	if id == "" {
		id = stringValue(noteCard["note_id"])
	}
	token := stringValue(item["xsec_token"])
	if token == "" {
		token = stringValue(noteCard["xsec_token"])
	}
	return parseNoteCard(id, token, noteCard)
}

func parseNoteCard(id, token string, card map[string]any) (Note, bool) {
	if id == "" {
		id = stringValue(card["note_id"])
	}
	if id == "" {
		id = stringValue(card["id"])
	}
	if id == "" {
		return Note{}, false
	}
	if token == "" {
		token = stringValue(card["xsec_token"])
	}
	user := mapValue(card, "user")
	interact := mapValue(card, "interact_info")
	note := Note{
		ID:        id,
		XsecToken: token,
		Title:     firstNonEmpty(stringValue(card["title"]), stringValue(card["display_title"])),
		Desc:      stringValue(card["desc"]),
		Type:      stringValue(card["type"]),
		Author:    stringValue(user["nickname"]),
		AuthorID:  stringValue(user["user_id"]),
		Likes:     parseCount(interact["liked_count"]),
		Collects:  parseCount(interact["collected_count"]),
		Comments:  parseCount(interact["comment_count"]),
		Shares:    parseCount(interact["share_count"]),
	}
	if note.Type == "" {
		if mapValue(card, "video") != nil {
			note.Type = "video"
		} else {
			note.Type = "normal"
		}
	}
	if note.AuthorID != "" {
		note.AuthorURL = "https://www.xiaohongshu.com/user/profile/" + note.AuthorID
	}
	if cover := mapValue(card, "cover"); cover != nil {
		note.Cover = firstNonEmpty(stringValue(cover["url_default"]), stringValue(cover["url_pre"]))
	}
	if images, ok := card["image_list"].([]any); ok {
		for _, raw := range images {
			img, _ := raw.(map[string]any)
			if img == nil {
				continue
			}
			if u := firstNonEmpty(stringValue(img["url_default"]), stringValue(img["url_pre"])); u != "" {
				note.Images = append(note.Images, u)
			}
		}
	}
	if note.Cover == "" && len(note.Images) > 0 {
		note.Cover = note.Images[0]
	}
	note.VideoURL = videoURL(mapValue(card, "video"))
	note.Tags = parseTags(card["tag_list"])
	if ts := parsePublishedAt(card["time"]); !ts.IsZero() {
		note.PublishedAt = ts
	}
	note.URL = noteURL(note.ID, note.XsecToken)
	return note, true
}

func videoURL(video map[string]any) string {
	if video == nil {
		return ""
	}
	stream := mapValue(mapValue(video, "media"), "stream")
	items, _ := stream["h264"].([]any)
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		if item == nil {
			continue
		}
		if u := firstNonEmpty(stringValue(item["master_url"]), stringValue(item["backup_url"])); u != "" {
			return u
		}
	}
	return ""
}

func parseTags(raw any) []string {
	items, _ := raw.([]any)
	var out []string
	for _, item := range items {
		tag, _ := item.(map[string]any)
		if tag == nil {
			continue
		}
		if name := stringValue(tag["name"]); name != "" {
			out = append(out, name)
		}
	}
	return out
}

func parsePublishedAt(raw any) time.Time {
	switch v := raw.(type) {
	case float64:
		return time.UnixMilli(int64(v))
	case string:
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			if n > 1e12 {
				return time.UnixMilli(n)
			}
			return time.Unix(n, 0)
		}
	}
	return time.Time{}
}

// parseCount handles Xiaohongshu's humanized counters ("1.2万", "3.4k", "10+").
func parseCount(raw any) int {
	if n, ok := raw.(float64); ok {
		return int(n)
	}
	s := strings.TrimSpace(stringValue(raw))
	if s == "" {
		return 0
	}
	s = strings.TrimSuffix(s, "+")
	multiplier := 1.0
	switch {
	case strings.HasSuffix(s, "万"):
		s, multiplier = strings.TrimSuffix(s, "万"), 10000
	case strings.HasSuffix(s, "w"), strings.HasSuffix(s, "W"):
		s, multiplier = s[:len(s)-1], 10000
	case strings.HasSuffix(s, "k"), strings.HasSuffix(s, "K"):
		s, multiplier = s[:len(s)-1], 1000
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return int(f * multiplier)
}

func noteURL(id, token string) string {
	u := "https://www.xiaohongshu.com/explore/" + id
	if token != "" {
		u += "?xsec_token=" + url.QueryEscape(token) + "&xsec_source=pc_feed"
	}
	return u
}

func dedupeNotes(notes []Note) []Note {
	seen := make(map[string]bool, len(notes))
	out := notes[:0]
	for _, note := range notes {
		if note.ID == "" || seen[note.ID] {
			continue
		}
		seen[note.ID] = true
		out = append(out, note)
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

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
