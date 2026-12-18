package feishucli

import (
	"strings"
	"testing"
)

func TestParseChats(t *testing.T) {
	raw := `[{"name":"产品群","preview":"张三: 明天上线","time":"10:02","unread":3},
		{"name":"","preview":"skip","time":"","unread":0},
		{"name":"李四","preview":"你好","time":"昨天","unread":0}]`
	chats, err := ParseChats(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(chats) != 2 {
		t.Fatalf("got %d chats, want 2: %+v", len(chats), chats)
	}
	if chats[0].Index != 0 || chats[0].Name != "产品群" || chats[0].Preview != "张三: 明天上线" ||
		chats[0].Time != "10:02" || chats[0].Unread != 3 {
		t.Fatalf("chat[0] = %+v", chats[0])
	}
	if chats[1].Index != 1 || chats[1].Name != "李四" || chats[1].Unread != 0 {
		t.Fatalf("chat[1] = %+v", chats[1])
	}
}

func TestParseChatsEmptyAndInvalid(t *testing.T) {
	for _, raw := range []string{"", "[]", "null", "  "} {
		chats, err := ParseChats(raw)
		if err != nil || len(chats) != 0 {
			t.Fatalf("ParseChats(%q) = %v, %v", raw, chats, err)
		}
	}
	if _, err := ParseChats("not json"); err == nil {
		t.Fatal("invalid JSON must be an error")
	}
}

func TestParseMessages(t *testing.T) {
	raw := `[{"sender":"张三","time":"10:01","text":"早"},
		{"sender":"","time":"","text":"   "},
		{"sender":"我","time":"10:02","text":"早\n今天开会吗","self":true}]`
	messages, err := ParseMessages(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 {
		t.Fatalf("got %d messages, want 2: %+v", len(messages), messages)
	}
	if messages[0].Index != 0 || messages[0].Sender != "张三" || messages[0].Text != "早" {
		t.Fatalf("message[0] = %+v", messages[0])
	}
	if messages[1].Index != 1 || messages[1].Sender != "我" || messages[1].Text != "早\n今天开会吗" {
		t.Fatalf("message[1] = %+v", messages[1])
	}
	if messages[0].Self || !messages[1].Self {
		t.Fatalf("message self flags = %+v", messages)
	}
}

func TestParseMessagesEmptyAndInvalid(t *testing.T) {
	for _, raw := range []string{"", "[]", "null"} {
		if got, err := ParseMessages(raw); err != nil || len(got) != 0 {
			t.Fatalf("ParseMessages(%q) = %v, %v", raw, got, err)
		}
	}
	if _, err := ParseMessages("{"); err == nil {
		t.Fatal("invalid JSON must be an error")
	}
}

func TestParseMessagesImages(t *testing.T) {
	raw := `[{"sender":"张三","time":"10:01","text":"","self":false,"images":["blob:https://feishu.cn/a","blob:https://feishu.cn/a",""]},
		{"sender":"我","time":"10:02","text":"看图","self":true,"images":["https://cdn.example/a.png"]}]`
	messages, err := ParseMessages(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 {
		t.Fatalf("got %d messages, want 2: %+v", len(messages), messages)
	}
	if got := messages[0].Images; len(got) != 1 || got[0] != "blob:https://feishu.cn/a" {
		t.Fatalf("message[0].Images = %#v", got)
	}
	if messages[0].Text != "" {
		t.Fatalf("image-only message text = %q, want empty", messages[0].Text)
	}
	if got := messages[1].Images; len(got) != 1 || got[0] != "https://cdn.example/a.png" || messages[1].Text != "看图" {
		t.Fatalf("message[1] = %+v", messages[1])
	}
}

func TestChatPointJSIndex(t *testing.T) {
	expr := chatPointJS(7)
	if !strings.Contains(expr, "__fsChatEls()[7]") {
		t.Fatalf("chatPointJS(7) did not index __fsChatEls()[7]: %s", expr)
	}
	for _, want := range []string{
		"feed-main-list", "a11y_feed_card_item", "getBoundingClientRect", "scrollIntoView",
		"behavior: 'instant'", "elementFromPoint",
	} {
		if !strings.Contains(expr, want) {
			t.Errorf("chatPointJS missing %q", want)
		}
	}
}

func TestMessengerJSSelectors(t *testing.T) {
	if !strings.Contains(chatsJS, "unread") || !strings.Contains(chatsJS, "JSON.stringify") {
		t.Error("chatsJS must extract unread counts and return JSON")
	}
	for _, want := range []string{
		"sender", ".js-message-item", ".message-info-name", ".message-timestamp",
		".message-content", "message-self", "message-is-p2p", "chatWindow_chatName",
		"JSON.stringify", "imagesOf", "querySelectorAll('img')", "avatar", "images",
	} {
		if !strings.Contains(messagesJS, want) {
			t.Errorf("messagesJS missing %q", want)
		}
	}
	if strings.Contains(messagesJS, "__fsQuery(el, '*')") {
		t.Error("messagesJS must not walk every descendant node")
	}
	if !strings.Contains(focusEditorJS, `contenteditable="true"`) {
		t.Error("focusEditorJS must target a contenteditable editor")
	}
}

func TestFeishuHelpersDeepTraversal(t *testing.T) {
	for _, want := range []string{"shadowRoot", "IFRAME", "contentDocument", "__fsChatEls", "__fsMessageEls"} {
		if !strings.Contains(feishuHelpersJS, want) {
			t.Errorf("feishuHelpersJS missing %q", want)
		}
	}
	for _, want := range []string{"data-chat-id", "conversation_item", "__fsIn"} {
		if !strings.Contains(chatsJS, want) {
			t.Errorf("chatsJS missing %q", want)
		}
	}
	if !strings.Contains(dumpJS, "shadow-root") || !strings.Contains(dumpJS, "iframe") {
		t.Error("dumpJS must include shadow roots and iframes")
	}
	for _, want := range []string{"feed-main-list", "a11y_feed_card_item", ".js-message-item", "__fsChatList", "__fsFeedListProps"} {
		if !strings.Contains(feishuHelpersJS, want) {
			t.Errorf("feishuHelpersJS missing real messenger selector %q", want)
		}
	}
	start := strings.Index(feishuHelpersJS, "const __fsChatEls")
	end := strings.Index(feishuHelpersJS, "const __fsMessageEls")
	if start < 0 || end <= start {
		t.Fatal("feishuHelpersJS missing __fsChatEls/__fsMessageEls definitions")
	}
	chatElsBody := feishuHelpersJS[start:end]
	if strings.Contains(chatElsBody, `[class*="feed-shortcut-item"]`) {
		t.Error("__fsChatEls must not select quick-switch items")
	}
	for _, want := range []string{"__fsChatList", "a11y_feed_card_item"} {
		if !strings.Contains(chatElsBody, want) {
			t.Errorf("__fsChatEls must prefer main list (%q missing)", want)
		}
	}
	for _, want := range []string{"message-info-name", "message-timestamp", "message-content"} {
		if !strings.Contains(messagesJS, want) {
			t.Errorf("messagesJS missing real chat message selector %q", want)
		}
	}
	if !strings.Contains(focusEditorJS, ".chatEditor") {
		t.Error("focusEditorJS must target the real .chatEditor composer")
	}
}

func TestMessengerReadyJSChecksRenderedUI(t *testing.T) {
	for _, want := range []string{`input[type="password"]`, "__fsChatEls", "__fsAll", "visible > 40"} {
		if !strings.Contains(messengerReadyJS, want) {
			t.Errorf("messengerReadyJS missing %q guard", want)
		}
	}
}
