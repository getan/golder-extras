package feishucli

import (
	"fmt"
	"strings"
)

func chatNotifyKey(c Chat) string {
	if id := strings.TrimSpace(c.ID); id != "" {
		return "id:" + id
	}
	if name := strings.TrimSpace(c.Name); name != "" {
		return "name:" + name
	}
	return fmt.Sprintf("index:%d", c.Index)
}

func chatUnreadSnapshot(chats []Chat) map[string]int {
	out := make(map[string]int, len(chats))
	for _, c := range chats {
		out[chatNotifyKey(c)] = c.Unread
	}
	return out
}

func (m *TUI) resetChatSeen(chats []Chat) {
	m.chatSeen = chatUnreadSnapshot(chats)
}

func (m *TUI) notifyChatChanges(chats []Chat) {
	if m.chatSeen == nil {
		m.resetChatSeen(chats)
		return
	}
	next := make(map[string]int, len(m.chatSeen)+len(chats))
	for k, v := range m.chatSeen {
		next[k] = v
	}
	for _, c := range chats {
		key := chatNotifyKey(c)
		prev, seen := m.chatSeen[key]
		next[key] = c.Unread
		if !seen || c.Muted || c.Unread <= prev {
			continue
		}
		m.emitMessageNotice(c, c.Unread-prev)
	}
	m.chatSeen = next
}

func (m *TUI) emitMessageNotice(c Chat, delta int) {
	if m.notify == nil || delta <= 0 {
		return
	}
	title := "飞书"
	if name := strings.TrimSpace(c.Name); name != "" {
		title = "飞书 · " + name
	}
	body := strings.TrimSpace(c.Preview)
	if body == "" {
		if delta == 1 {
			body = "收到 1 条新消息"
		} else {
			body = fmt.Sprintf("收到 %d 条新消息", delta)
		}
	}
	m.notify(title, body)
}
