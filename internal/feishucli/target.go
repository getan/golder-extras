package feishucli

import (
	"fmt"
	"strings"
)

// chatTarget addresses one conversation. ID (stable React key) and Name are
// preferred; Index remains a legacy fallback and can shift when the sidebar
// changes.
type chatTarget struct {
	Index *int
	ID    string
	Name  string
}

func (t chatTarget) empty() bool {
	return t.Index == nil && strings.TrimSpace(t.ID) == "" && strings.TrimSpace(t.Name) == ""
}

func (t chatTarget) label() string {
	id := strings.TrimSpace(t.ID)
	name := strings.TrimSpace(t.Name)
	switch {
	case name != "" && id != "":
		return fmt.Sprintf("%s (%s)", name, id)
	case name != "":
		return name
	case id != "":
		return "id " + id
	case t.Index != nil:
		return fmt.Sprintf("#%d", *t.Index)
	default:
		return "?"
	}
}

func (t chatTarget) key() string {
	if id := strings.TrimSpace(t.ID); id != "" {
		return "id=" + id + "\nname=" + strings.TrimSpace(t.Name)
	}
	if name := strings.TrimSpace(t.Name); name != "" {
		return "name=" + name
	}
	if t.Index != nil {
		return fmt.Sprintf("index=%d", *t.Index)
	}
	return ""
}

func targetFromChat(chat Chat) chatTarget {
	t := chatTarget{ID: strings.TrimSpace(chat.ID), Name: strings.TrimSpace(chat.Name)}
	if t.ID == "" && t.Name == "" {
		idx := chat.Index
		t.Index = &idx
	}
	return t
}

func sameChat(a, b Chat) bool {
	if a.ID != "" && b.ID != "" {
		return a.ID == b.ID
	}
	return a.Name != "" && b.Name != "" && a.Name == b.Name
}

func resolveChat(chats []Chat, target chatTarget) (Chat, error) {
	id := strings.TrimSpace(target.ID)
	name := strings.TrimSpace(target.Name)
	if id != "" || name != "" {
		matches := make([]Chat, 0, 1)
		for _, c := range chats {
			if id != "" && c.ID != id {
				continue
			}
			if name != "" && c.Name != name {
				continue
			}
			matches = append(matches, c)
		}
		if len(matches) == 0 {
			return Chat{}, fmt.Errorf("chat not found: %s", target.label())
		}
		if len(matches) > 1 {
			return Chat{}, fmt.Errorf("chat target is ambiguous (%d matches): %s", len(matches), target.label())
		}
		return matches[0], nil
	}
	if target.Index == nil {
		return Chat{}, fmt.Errorf("one of chat_id, name, or chat_index is required")
	}
	for _, c := range chats {
		if c.Index == *target.Index {
			return c, nil
		}
	}
	return Chat{}, fmt.Errorf("chat_index %d is not in the visible conversation list", *target.Index)
}
