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

type chatNoticeState struct {
	preview string
	mention bool
}

func chatNoticeSnapshot(chats []Chat) map[string]chatNoticeState {
	out := make(map[string]chatNoticeState, len(chats))
	for _, c := range chats {
		out[chatNotifyKey(c)] = chatNoticeState{
			preview: strings.TrimSpace(c.Preview),
			mention: c.MentionMe || c.MentionAll,
		}
	}
	return out
}

func (m *TUI) resetChatSeen(chats []Chat) {
	m.chatSeen = chatUnreadSnapshot(chats)
	m.chatNotice = chatNoticeSnapshot(chats)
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
	nextNotice := make(map[string]chatNoticeState, len(m.chatSeen)+len(chats))
	for k, v := range m.chatNotice {
		nextNotice[k] = v
	}
	for _, c := range chats {
		key := chatNotifyKey(c)
		prev, seen := m.chatSeen[key]
		prevNotice := m.chatNotice[key]
		mention := c.MentionMe || c.MentionAll
		preview := strings.TrimSpace(c.Preview)
		next[key] = c.Unread
		nextNotice[key] = chatNoticeState{preview: preview, mention: mention}
		if !seen {
			continue
		}
		if c.Muted {
			if !mention {
				continue
			}
			if prevNotice.mention && c.Unread <= prev && preview == prevNotice.preview {
				continue
			}
			m.emitMessageNotice(c, c.Unread-prev)
			continue
		}
		if c.Unread > prev {
			m.emitMessageNotice(c, c.Unread-prev)
			continue
		}
		if mention && (!prevNotice.mention || (preview != "" && preview != prevNotice.preview)) {
			m.emitMessageNotice(c, 0)
		}
	}
	m.chatSeen = next
	m.chatNotice = nextNotice
}

func (m *TUI) emitMessageNotice(c Chat, delta int) {
	if m.notify == nil {
		return
	}
	title := "飞书"
	if name := strings.TrimSpace(c.Name); name != "" {
		title = "飞书 · " + name
	}
	body := strings.TrimSpace(c.Preview)
	if body == "" {
		switch {
		case delta == 1:
			body = "收到 1 条新消息"
		case delta > 1:
			body = fmt.Sprintf("收到 %d 条新消息", delta)
		case c.MentionAll:
			body = "有人 @ 了所有人"
		case c.MentionMe:
			body = "有人 @ 了你"
		default:
			body = "收到新消息"
		}
	}
	m.notify(title, body)
}
