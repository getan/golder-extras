package feishucli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestMessageHistoryMergeOlderPageReturnsOnlyOldPrefix(t *testing.T) {
	rec := func(key string) messageRecord {
		return messageRecord{Message: Message{Text: key}, Key: key}
	}
	h := newMessageHistory([]messageRecord{rec("m2"), rec("m3")})
	older := h.mergeOlderPage([]messageRecord{
		rec("m0"), rec("m1"), rec("m2"), rec("m3"), rec("m4"),
	})
	if len(older) != 2 || older[0].Key != "m0" || older[1].Key != "m1" {
		t.Fatalf("older prefix = %+v, want m0,m1", older)
	}
	got := h.finalize(10)
	if len(got) != 4 || got[0].Text != "m0" || got[1].Text != "m1" || got[2].Text != "m2" || got[3].Text != "m3" {
		t.Fatalf("history after merge = %+v, want m0..m3 (ignore newer tail)", got)
	}
	if next := h.mergeOlderPage([]messageRecord{rec("m0"), rec("m1"), rec("m2"), rec("m3")}); len(next) != 0 {
		t.Fatalf("duplicate older page = %+v, want empty", next)
	}
	// A recycled virtual-list snapshot with no overlap is the next older page.
	next := h.mergeOlderPage([]messageRecord{rec("m-2"), rec("m-1")})
	if len(next) != 2 || next[0].Key != "m-2" || next[1].Key != "m-1" {
		t.Fatalf("disjoint older page = %+v, want m-2,m-1", next)
	}
	got = h.finalize(10)
	if len(got) != 6 || got[0].Text != "m-2" || got[1].Text != "m-1" || got[2].Text != "m0" {
		t.Fatalf("history after disjoint merge = %+v", got)
	}
}

func TestFetchLatestMessagesDOMDoesNotScrollHistory(t *testing.T) {
	initial := `[{"id":"m2","sender":"B","text":"newer"},{"id":"m3","sender":"C","text":"newest"}]`
	eval := func(ctx context.Context, expr string) (json.RawMessage, error) {
		switch expr {
		case messagesJS:
			return jsStringRaw(initial), nil
		case messageScrollerMetricsJS:
			return jsStringRaw(`{"exists":true,"top":1492,"max":1492,"scrollHeight":2099,"clientHeight":607}`), nil
		default:
			return nil, fmt.Errorf("unexpected eval during latest snapshot: %.80s", expr)
		}
	}
	records, hasOlder, err := fetchLatestMessagesDOM(context.Background(), eval)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[0].Message.Text != "newer" || records[1].Message.Text != "newest" {
		t.Fatalf("latest records = %+v", records)
	}
	if !hasOlder {
		t.Fatal("expected hasOlder=true for overflow scroller")
	}
	evalNoOverflow := func(ctx context.Context, expr string) (json.RawMessage, error) {
		switch expr {
		case messagesJS:
			return jsStringRaw(initial), nil
		case messageScrollerMetricsJS:
			return jsStringRaw(`{"exists":true,"top":0,"max":0,"scrollHeight":600,"clientHeight":600}`), nil
		default:
			return nil, fmt.Errorf("unexpected eval during latest snapshot: %.80s", expr)
		}
	}
	if _, hasOlder, err := fetchLatestMessagesDOM(context.Background(), evalNoOverflow); err != nil || hasOlder {
		t.Fatalf("no-overflow latest: hasOlder=%v err=%v, want false nil", hasOlder, err)
	}
}

func TestFetchOlderMessageSnapshotDOMScrollsTopAndRestoresBottom(t *testing.T) {
	overrideMessageHistoryTiming(t)
	older := `[{"id":"m0","sender":"A","text":"older"}]`
	var topCalls, bottomCalls int
	eval := func(ctx context.Context, expr string) (json.RawMessage, error) {
		switch expr {
		case messageScrollerMetricsJS:
			return jsStringRaw(`{"exists":true,"top":1492,"max":1492,"scrollHeight":2099,"clientHeight":607}`), nil
		case messageScrollTopJS:
			topCalls++
			return jsStringRaw(`{"ok":true,"exists":true,"top":0,"max":1492,"scrollHeight":2099,"clientHeight":607}`), nil
		case messagesHistoryJS:
			return jsStringRaw(older), nil
		case messageScrollBottomJS:
			bottomCalls++
			return jsStringRaw(`{"ok":true,"exists":true,"top":1492,"max":1492}`), nil
		default:
			return nil, fmt.Errorf("unexpected eval during older snapshot: %.80s", expr)
		}
	}
	records, exists, err := fetchOlderMessageSnapshotDOM(context.Background(), eval)
	if err != nil || !exists {
		t.Fatalf("fetch older snapshot: exists=%v err=%v", exists, err)
	}
	if len(records) != 1 || records[0].Message.Text != "older" {
		t.Fatalf("older records = %+v", records)
	}
	if topCalls != 1 || bottomCalls != 1 {
		t.Fatalf("scroll calls = top %d bottom %d, want 1 and 1", topCalls, bottomCalls)
	}
}

func TestFetchOlderMessageSnapshotDOMNoScrollerDoesNotClick(t *testing.T) {
	eval := func(ctx context.Context, expr string) (json.RawMessage, error) {
		if expr == messageScrollerMetricsJS {
			return jsStringRaw(`{"exists":false}`), nil
		}
		return nil, fmt.Errorf("unexpected eval without scroller: %.80s", expr)
	}
	if _, exists, err := fetchOlderMessageSnapshotDOM(context.Background(), eval); err != nil || exists {
		t.Fatalf("no-scroller older snapshot: exists=%v err=%v, want false nil", exists, err)
	}
}

func TestMessagePagerMatchesTarget(t *testing.T) {
	p := &messagePager{chat: Chat{Index: 2, ID: "c2", Name: "产品群"}}
	idx := 2
	for _, tc := range []struct {
		target chatTarget
		want   bool
	}{
		{chatTarget{ID: "c2", Name: "产品群"}, true},
		{chatTarget{ID: "c2"}, true},
		{chatTarget{Name: "产品群"}, true},
		{chatTarget{ID: "c3", Name: "产品群"}, false},
		{chatTarget{Index: &idx}, true},
	} {
		if got := p.matches(tc.target); got != tc.want {
			t.Fatalf("matches(%+v) = %v, want %v", tc.target, got, tc.want)
		}
	}
}

func TestMessagesOlderRejectsInactiveOrMissingPagerWithoutLoading(t *testing.T) {
	svc := NewService(State{Dir: t.TempDir()}, nil)
	ctx := context.Background()
	if _, err := svc.MessagesOlder(ctx, chatTarget{Name: "产品群"}); err == nil || !strings.Contains(err.Error(), "no conversation") {
		t.Fatalf("missing pager error = %v", err)
	}
	svc.messagePager = &messagePager{
		chat: Chat{Index: 0, ID: "c1", Name: "产品群"},
		history: newMessageHistory([]messageRecord{{
			Message: Message{Text: "latest"}, Key: "id:m1",
		}}),
		hasOlder: true,
	}
	if _, err := svc.MessagesOlder(ctx, chatTarget{ID: "c2", Name: "其他群"}); err == nil || !strings.Contains(err.Error(), "not the active message page") {
		t.Fatalf("inactive pager error = %v", err)
	}
	if svc.browser != nil {
		t.Fatal("rejected inactive pager must not start a browser")
	}
	svc.messagePager.hasOlder = false
	res, err := svc.MessagesOlder(ctx, chatTarget{ID: "c1", Name: "产品群"})
	if err != nil {
		t.Fatal(err)
	}
	if res.HasOlder || len(res.Messages) != 0 || svc.browser != nil {
		t.Fatalf("exhausted pager result = %+v, browser=%v", res, svc.browser)
	}
}
