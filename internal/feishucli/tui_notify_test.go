package feishucli

import (
	"context"
	"testing"
)

func TestTUIChatRefreshNotifiesOnNewUnreadMessages(t *testing.T) {
	m := newTUI(context.Background(), State{})
	var got []string
	m.notify = func(title, body string) {
		got = append(got, title+"|"+body)
	}
	chats := []Chat{
		{Index: 0, ID: "c1", Name: "产品群", Unread: 1},
		{Index: 1, ID: "c2", Name: "RAG产研群", Unread: 0},
	}
	_, _ = m.Update(tuiChatsMsg{res: ChatListResult{Chats: chats}})
	if len(got) != 0 {
		t.Fatalf("initial chat load must not notify: %v", got)
	}

	updated := []Chat{
		{Index: 0, ID: "c1", Name: "产品群", Unread: 3},
		{Index: 1, ID: "c2", Name: "RAG产研群", Unread: 0},
	}
	_, _ = m.Update(tuiChatsRefreshMsg{res: ChatListResult{Chats: updated}})
	if len(got) != 1 || got[0] != "飞书 · 产品群|收到 2 条新消息" {
		t.Fatalf("notifications = %v, want one unread delta notice", got)
	}
	_, _ = m.Update(tuiChatsRefreshMsg{res: ChatListResult{Chats: updated}})
	if len(got) != 1 {
		t.Fatalf("same unread snapshot notified again: %v", got)
	}

	muted := []Chat{
		{Index: 0, ID: "c1", Name: "产品群", Unread: 3},
		{Index: 1, ID: "c2", Name: "RAG产研群", Unread: 2, Muted: true},
	}
	_, _ = m.Update(tuiChatsRefreshMsg{res: ChatListResult{Chats: muted}})
	if len(got) != 1 {
		t.Fatalf("muted chat should not notify: %v", got)
	}

	preview := []Chat{
		{Index: 0, ID: "c1", Name: "产品群", Unread: 1},
		{Index: 1, ID: "c2", Name: "RAG产研群", Unread: 4, Preview: "李四: 看一下文档"},
	}
	_, _ = m.Update(tuiChatsRefreshMsg{res: ChatListResult{Chats: preview}})
	if len(got) != 2 || got[1] != "飞书 · RAG产研群|李四: 看一下文档" {
		t.Fatalf("notifications = %v, want preview body", got)
	}
}

func TestTUIChatRefreshNotifiesMentionsWithDedup(t *testing.T) {
	m := newTUI(context.Background(), State{})
	var got []string
	m.notify = func(title, body string) {
		got = append(got, title+"|"+body)
	}
	baseline := []Chat{
		{Index: 0, ID: "c1", Name: "静音群", Unread: 2, Muted: true, Preview: "旧消息"},
		{Index: 1, ID: "c2", Name: "普通群", Unread: 0, Preview: "旧消息"},
	}
	_, _ = m.Update(tuiChatsMsg{res: ChatListResult{Chats: baseline}})
	if len(got) != 0 {
		t.Fatalf("initial chat load must not notify: %v", got)
	}

	mentioned := []Chat{
		{Index: 0, ID: "c1", Name: "静音群", Unread: 2, Muted: true, Preview: "葛覃: @我 看一下", MentionMe: true},
		{Index: 1, ID: "c2", Name: "普通群", Unread: 0, Preview: "旧消息"},
	}
	_, _ = m.Update(tuiChatsRefreshMsg{res: ChatListResult{Chats: mentioned}})
	if len(got) != 1 || got[0] != "飞书 · 静音群|葛覃: @我 看一下" {
		t.Fatalf("muted mention notifications = %v", got)
	}
	_, _ = m.Update(tuiChatsRefreshMsg{res: ChatListResult{Chats: mentioned}})
	if len(got) != 1 {
		t.Fatalf("same muted mention notified again: %v", got)
	}

	mutedNoMention := []Chat{
		{Index: 0, ID: "c1", Name: "静音群", Unread: 4, Muted: true, Preview: "新消息"},
		{Index: 1, ID: "c2", Name: "普通群", Unread: 0, Preview: "旧消息"},
	}
	_, _ = m.Update(tuiChatsRefreshMsg{res: ChatListResult{Chats: mutedNoMention}})
	if len(got) != 1 {
		t.Fatalf("muted non-mention chat should not notify: %v", got)
	}

	plainMention := []Chat{
		{Index: 0, ID: "c1", Name: "静音群", Unread: 4, Muted: true, Preview: "新消息"},
		{Index: 1, ID: "c2", Name: "普通群", Unread: 0, Preview: "李四: @我 看看", MentionMe: true},
	}
	_, _ = m.Update(tuiChatsRefreshMsg{res: ChatListResult{Chats: plainMention}})
	if len(got) != 2 || got[1] != "飞书 · 普通群|李四: @我 看看" {
		t.Fatalf("unmuted mention notifications = %v", got)
	}

	mentionAll := []Chat{
		{Index: 0, ID: "c1", Name: "静音群", Unread: 4, Muted: true, Preview: "公告 @所有人", MentionAll: true},
		{Index: 1, ID: "c2", Name: "普通群", Unread: 0, Preview: "李四: @我 看看", MentionMe: true},
	}
	_, _ = m.Update(tuiChatsRefreshMsg{res: ChatListResult{Chats: mentionAll}})
	if len(got) != 3 || got[2] != "飞书 · 静音群|公告 @所有人" {
		t.Fatalf("mention-all notifications = %v", got)
	}
	_, _ = m.Update(tuiChatsRefreshMsg{res: ChatListResult{Chats: mentionAll}})
	if len(got) != 3 {
		t.Fatalf("same mention-all snapshot notified again: %v", got)
	}
}
