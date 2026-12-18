package feishucli

import (
	"bytes"
	"context"
	"encoding/base64"
	"image/png"
	"strings"
	"testing"
	"time"
)

func intPtr(v int) *int { return &v }

func TestResolveChatByIDNameAndIndex(t *testing.T) {
	chats := []Chat{
		{ID: "100", Index: 0, Name: "产品群"},
		{ID: "200", Index: 1, Name: "RAG产研群"},
		{ID: "300", Index: 2, Name: "同名群"},
		{ID: "301", Index: 3, Name: "同名群"},
	}
	cases := []struct {
		name    string
		target  chatTarget
		wantID  string
		wantErr string
	}{
		{"id", chatTarget{ID: "200"}, "200", ""},
		{"name", chatTarget{Name: "RAG产研群"}, "200", ""},
		{"both", chatTarget{ID: "200", Name: "RAG产研群"}, "200", ""},
		{"legacy index", chatTarget{Index: intPtr(1)}, "200", ""},
		{"missing name", chatTarget{Name: "不存在"}, "", "chat not found"},
		{"id name mismatch", chatTarget{ID: "200", Name: "产品群"}, "", "chat not found"},
		{"ambiguous name", chatTarget{Name: "同名群"}, "", "ambiguous"},
		{"empty target", chatTarget{}, "", "required"},
		{"bad index", chatTarget{Index: intPtr(9)}, "", "not in the visible"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveChat(chats, tc.target)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.ID != tc.wantID {
				t.Fatalf("resolved id = %q, want %q", got.ID, tc.wantID)
			}
		})
	}
}

func TestParseChatsStableID(t *testing.T) {
	chats, err := ParseChats(`[{"id":" 7554237984129826817 ","name":"RAG产研群","preview":"","time":"","unread":2,"muted":true}]`)
	if err != nil {
		t.Fatal(err)
	}
	if len(chats) != 1 || chats[0].ID != "7554237984129826817" || chats[0].Unread != 2 || !chats[0].Muted {
		t.Fatalf("chats = %+v", chats)
	}
}

func TestChatTargetJSMatchesStableTarget(t *testing.T) {
	point := chatPointJSForTarget(chatTarget{ID: "200", Name: "RAG产研群"})
	for _, want := range []string{"__fsChatID", "__fsChatName", "wantID", "wantName", "scrollIntoView", "elementFromPoint"} {
		if !strings.Contains(point, want) {
			t.Errorf("chatPointJSForTarget missing %q", want)
		}
	}
	click := chatClickJSForTarget(chatTarget{ID: "200"})
	for _, want := range []string{"pointerdown", "mousedown", "pointerup", "mouseup", "click", "target.click()"} {
		if !strings.Contains(click, want) {
			t.Errorf("chatClickJSForTarget missing %q", want)
		}
	}
}

func TestChatFingerprintTracksIdentityAndOrder(t *testing.T) {
	a := []Chat{{ID: "1", Name: "A"}, {ID: "2", Name: "B"}}
	b := []Chat{{ID: "1", Name: "A"}, {ID: "2", Name: "B"}}
	if chatFingerprint(a) != chatFingerprint(b) {
		t.Fatal("same chat list should have the same fingerprint")
	}
	c := []Chat{{ID: "2", Name: "B"}, {ID: "1", Name: "A"}}
	if chatFingerprint(a) == chatFingerprint(c) {
		t.Fatal("reordered chat list must change the fingerprint")
	}
}

func TestTUIChatCellUnreadMarker(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width = 100
	c := Chat{ID: "a", Index: 0, Name: "产品群", Unread: 3}
	cell := m.chatCell(c, 1, 26)
	if !strings.Contains(cell, "产品群") || !strings.Contains(cell, "[3]") {
		t.Fatalf("unread cell = %q", cell)
	}
	c.Unread = 120
	cell = m.chatCell(c, 1, 26)
	if !strings.Contains(cell, "[99+]") {
		t.Fatalf("large unread cell = %q", cell)
	}
}

func TestTUIChatCellMutedUnreadAndChatMuteExtraction(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width = 100
	c := Chat{ID: "m", Index: 0, Name: "免打扰群", Unread: 5, Muted: true}
	cell := m.chatCell(c, 1, 26)
	if !strings.Contains(cell, "免打扰群") || !strings.Contains(cell, "[5]") {
		t.Fatalf("muted cell = %q", cell)
	}
	for _, want := range []string{"muted", "neutral", "getComputedStyle", "backgroundColor"} {
		if !strings.Contains(chatsJS, want) {
			t.Errorf("chatsJS missing mute extraction detail %q", want)
		}
	}
}

func TestImageOpenArgs(t *testing.T) {
	cases := []struct {
		goos     string
		wantName string
	}{
		{"darwin", "open"},
		{"linux", "xdg-open"},
		{"windows", "rundll32"},
	}
	for _, tc := range cases {
		name, args := imageOpenArgs(tc.goos, "/tmp/pic.png")
		if name != tc.wantName || len(args) == 0 || args[len(args)-1] != "/tmp/pic.png" {
			t.Fatalf("imageOpenArgs(%q) = %q %v", tc.goos, name, args)
		}
	}
}

func TestTUIPreviewDoneMsgShowsOpenedPath(t *testing.T) {
	m := newTUI(context.Background(), State{})
	_, _ = m.Update(tuiPreviewDoneMsg{path: "/tmp/feishu-pic.png"})
	if !strings.Contains(m.msg, "/tmp/feishu-pic.png") {
		t.Fatalf("preview status = %q", m.msg)
	}
}

func TestTUIApplyChatsPreservesSelectionAndActiveByID(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.chats = []Chat{
		{ID: "a", Index: 0, Name: "产品群"},
		{ID: "b", Index: 1, Name: "RAG产研群", Unread: 1},
	}
	m.cursor = 1
	m.active = 1
	m.activeID = "b"
	m.activeName = "RAG产研群"
	m.applyChats([]Chat{
		{ID: "b", Index: 0, Name: "RAG产研群", Unread: 1},
		{ID: "a", Index: 1, Name: "产品群"},
	})
	if m.cursor != 0 {
		t.Fatalf("cursor = %d, want 0 (selected chat moved to top)", m.cursor)
	}
	if m.active != 0 || m.activeID != "b" {
		t.Fatalf("active = %d id=%q, want 0 / b", m.active, m.activeID)
	}
}

func TestTUITickRefreshesChatsAndUpdatesUnread(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 20
	m.status = Status{LoggedIn: true}
	if _, _ = m.Update(tuiTickMsg(time.Now())); !m.chatsRefreshing {
		t.Fatal("tick should schedule a quiet chat refresh when logged in")
	}
	_, _ = m.Update(tuiChatsRefreshMsg{res: ChatListResult{Chats: []Chat{{ID: "a", Index: 0, Name: "产品群", Unread: 2}}}})
	if m.chatsRefreshing || len(m.chats) != 1 || m.chats[0].Unread != 2 {
		t.Fatalf("chat refresh state: refreshing=%v chats=%+v", m.chatsRefreshing, m.chats)
	}
}

func TestTUIMessagesSyncsActiveByStableID(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.chats = []Chat{
		{ID: "a", Index: 0, Name: "产品群"},
		{ID: "b", Index: 1, Name: "RAG产研群"},
	}
	_, _ = m.Update(tuiMessagesMsg{res: MessagesResult{
		Chat:      "RAG产研群",
		ChatID:    "b",
		ChatIndex: 0,
		Messages:  []Message{{Text: "hi"}},
	}})
	if m.active != 1 || m.activeID != "b" {
		t.Fatalf("active = %d id=%q, want 1 / b", m.active, m.activeID)
	}
	if got := m.activeChatName(); got != "RAG产研群" {
		t.Fatalf("activeChatName = %q", got)
	}
}

func TestNormalizeImagePNGAndDataURL(t *testing.T) {
	raw := imageTinyPNG(t)
	out, w, h, err := normalizeImagePNG(raw, 1600)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if w != 10 || h != 5 || cfg.Width != 10 || cfg.Height != 5 {
		t.Fatalf("normalized size = %dx%d (cfg %dx%d)", w, h, cfg.Width, cfg.Height)
	}
	res, err := decodeImageDataURL("data:image/png;base64," + base64.StdEncoding.EncodeToString(raw))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.StdEncoding.DecodeString(res.Data)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(decoded, []byte("\x89PNG\r\n\x1a\n")) || res.Width != 10 || res.Height != 5 {
		t.Fatalf("data URL image = %+v", res)
	}
}
