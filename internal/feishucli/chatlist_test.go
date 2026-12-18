package feishucli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFeedChatsJSReadsMainListPreviewMetadata(t *testing.T) {
	for _, want := range []string{
		"__fsChatList", "__fsFeedListProps", "getPreviewById",
		"feedId", "unreadCount", "isRemind", "muted",
		"digest.elements", "digest.chatterIds", "displayTime",
		"lark_messenger_", "mention_me", "mention_all", "mention_ids",
	} {
		if !strings.Contains(feedChatsJS, want) {
			t.Errorf("feedChatsJS missing %q", want)
		}
	}
	for _, want := range []string{
		"__fsChatList", "__fsFeedListProps", "gen", "started", "paused", "done",
	} {
		if !strings.Contains(feedLoaderJS, want) {
			t.Errorf("feedLoaderJS missing %q", want)
		}
	}
	for _, want := range []string{
		"__fsChatList", "__fsFeedListProps", "scrollTop", "scrollHeight",
		"WheelEvent", "paused", "nudge",
	} {
		if !strings.Contains(feedLoaderStepJS, want) {
			t.Errorf("feedLoaderStepJS missing %q", want)
		}
	}
	if strings.Contains(feedLoaderJS, "setTimeout") || strings.Contains(feedLoaderStepJS, "setTimeout") {
		t.Error("feed loading must be driven by Go, not page timers")
	}
	if !strings.Contains(feedLoaderMarkDoneJS, "done = true") {
		t.Error("feedLoaderMarkDoneJS must mark the loader done")
	}
	if !strings.Contains(feedLoaderPauseJS, "paused = true") {
		t.Error("feedLoaderPauseJS must pause the page loader")
	}
	if !strings.Contains(feedLoaderResumeJS, "paused = false") {
		t.Error("feedLoaderResumeJS must resume the page loader")
	}
}

func TestParseChatsMentionFlagsAndDigestMetadata(t *testing.T) {
	raw := `[{"id":"c1","name":"静音群","preview":"葛覃: @我 看一下","time":"10:02","unread":2,"muted":true,"mention_me":true,"mention_all":false}]`
	chats, err := ParseChats(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(chats) != 1 {
		t.Fatalf("chats = %+v", chats)
	}
	c := chats[0]
	if !c.Muted || !c.MentionMe || c.MentionAll || c.Preview != "葛覃: @我 看一下" || c.Time != "10:02" {
		t.Fatalf("parsed chat = %+v", c)
	}
}

func TestChatIDReadsFiberFeedID(t *testing.T) {
	for _, want := range []string{"feedId", "memoizedProps", "data-feed-id"} {
		if !strings.Contains(feishuHelpersJS, want) {
			t.Errorf("feishuHelpersJS missing %q", want)
		}
	}
}

func TestChatCacheRoundTripAndMerge(t *testing.T) {
	dir := t.TempDir()
	live := []Chat{
		{ID: "new", Name: "新会话", Unread: 2},
		{ID: "1", Name: "旧群", Unread: 5, Muted: true},
	}
	cached := []Chat{
		{ID: "1", Name: "旧群", Unread: 1},
		{ID: "2", Name: "缓存会话", Unread: 3},
	}
	merged := mergeChatsPreserveOrder(live, cached)
	if len(merged) != 3 {
		t.Fatalf("merged = %+v", merged)
	}
	names := make([]string, len(merged))
	for i, c := range merged {
		names[i] = c.Name
		if c.Index != i {
			t.Errorf("chat[%d] index = %d, want %d", i, c.Index, i)
		}
	}
	if got, want := strings.Join(names, ","), "新会话,旧群,缓存会话"; got != want {
		t.Fatalf("merged order = %q, want %q", got, want)
	}
	if merged[1].Unread != 5 || !merged[1].Muted {
		t.Fatalf("live metadata did not update cached chat: %+v", merged[1])
	}

	if err := saveChatCache(dir, merged); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, chatCacheFilename))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("cache mode = %o, want 600", info.Mode().Perm())
	}
	loaded := loadChatCache(dir)
	if len(loaded) != len(merged) {
		t.Fatalf("loaded = %+v", loaded)
	}
	for i := range merged {
		if loaded[i].ID != merged[i].ID || loaded[i].Name != merged[i].Name ||
			loaded[i].Unread != merged[i].Unread || loaded[i].Muted != merged[i].Muted ||
			loaded[i].Index != i {
			t.Fatalf("loaded[%d] = %+v, want %+v", i, loaded[i], merged[i])
		}
	}

	deduped := dedupeChats([]Chat{
		{ID: "a", Name: "A"},
		{ID: "a", Name: "A duplicate"},
		{Name: "B"},
		{Name: "B"},
	})
	if len(deduped) != 2 || deduped[0].Name != "A" || deduped[1].Name != "B" {
		t.Fatalf("deduped = %+v", deduped)
	}
}

func TestChatListLocateHelpersIncludeScrolling(t *testing.T) {
	jump := chatListJumpToTargetJS(chatTarget{ID: "200", Name: "RAG产研群"})
	for _, want := range []string{
		"__fsChatList", "__fsFeedListProps", "getPreviewById",
		"wantID", "wantName", "scrollTop", "WheelEvent",
	} {
		if !strings.Contains(jump, want) {
			t.Errorf("chatListJumpToTargetJS missing %q", want)
		}
	}
	for _, expr := range []string{chatListSetTopJS(300), chatListScrollStepJS(0.7)} {
		for _, want := range []string{"__fsChatList", "scrollTop", "WheelEvent"} {
			if !strings.Contains(expr, want) {
				t.Errorf("chat list scroll helper missing %q: %s", want, expr)
			}
		}
	}
}

func TestLeftChatListScrollbarGeometryAndView(t *testing.T) {
	top := newChatListScrollInfo(20, 5, 0)
	if !top.overflow() || top.maxStart != 15 || top.percent() != 0 || top.thumbH != 1 || top.thumbTop != 0 {
		t.Fatalf("top scroll info = %+v", top)
	}
	if !strings.Contains(top.barCell(0), "█") || !strings.Contains(top.barCell(4), "│") {
		t.Fatalf("top bars = %q / %q", top.barCell(0), top.barCell(4))
	}
	bottom := newChatListScrollInfo(20, 5, 15)
	if bottom.percent() != 100 || bottom.thumbTop != 4 {
		t.Fatalf("bottom scroll info = %+v", bottom)
	}
	if !strings.Contains(bottom.barCell(4), "█") || !strings.Contains(bottom.barCell(0), "│") {
		t.Fatalf("bottom bars = %q / %q", bottom.barCell(0), bottom.barCell(4))
	}
	if fit := newChatListScrollInfo(3, 5, 0); fit.overflow() || fit.barCell(0) != " " {
		t.Fatalf("short list should not show scrollbar: %+v", fit)
	}

	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 12
	for i := 0; i < 20; i++ {
		m.chats = append(m.chats, Chat{ID: string(rune('a' + i)), Index: i, Name: "会话"})
	}
	view := m.View()
	if !strings.Contains(view, "█") || !strings.Contains(view, "│") {
		t.Fatalf("left scrollbar missing from view:\n%s", view)
	}
	if !strings.Contains(view, "0%") {
		t.Errorf("left header missing position percentage:\n%s", view)
	}
}
