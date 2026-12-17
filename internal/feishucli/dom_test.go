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
		{"sender":"我","time":"10:02","text":"早\n今天开会吗"}]`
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

func TestOpenChatJSIndex(t *testing.T) {
	expr := openChatJS(7)
	if !strings.Contains(expr, "els[7]") {
		t.Fatalf("openChatJS(7) did not index els[7]: %s", expr)
	}
	for _, want := range []string{"chat-item", "conversation-item", "click()"} {
		if !strings.Contains(expr, want) {
			t.Errorf("openChatJS missing %q", want)
		}
	}
}

func TestMessengerJSSelectors(t *testing.T) {
	if !strings.Contains(chatsJS, "unread") || !strings.Contains(chatsJS, "JSON.stringify") {
		t.Error("chatsJS must extract unread counts and return JSON")
	}
	if !strings.Contains(messagesJS, "sender") || !strings.Contains(messagesJS, "JSON.stringify") {
		t.Error("messagesJS must extract sender and return JSON")
	}
	if !strings.Contains(focusEditorJS, `contenteditable="true"`) {
		t.Error("focusEditorJS must target a contenteditable editor")
	}
}
