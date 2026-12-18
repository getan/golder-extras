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
