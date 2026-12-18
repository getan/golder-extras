package feishucli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func jsStringRaw(s string) json.RawMessage {
	raw, _ := json.Marshal(s)
	return raw
}

func overrideMessageHistoryTiming(t *testing.T) {
	t.Helper()
	oldWait := messageHistoryStepWait
	oldDuration := messageHistoryMaxDuration
	oldRounds := messageHistoryMaxRounds
	oldStable := messageHistoryStableRounds
	messageHistoryStepWait = time.Millisecond
	messageHistoryMaxDuration = 2 * time.Second
	messageHistoryMaxRounds = 10
	messageHistoryStableRounds = 2
	t.Cleanup(func() {
		messageHistoryStepWait = oldWait
		messageHistoryMaxDuration = oldDuration
		messageHistoryMaxRounds = oldRounds
		messageHistoryStableRounds = oldStable
	})
}

func TestFetchMessagesDOMScrollsLoadsHistoryAndRestoresBottom(t *testing.T) {
	overrideMessageHistoryTiming(t)
	initial := `[{"id":"m2","sender":"B","time":"10:02","text":"newer"},{"id":"m3","sender":"C","time":"10:03","text":"newest"}]`
	top1 := `[{"id":"m0","sender":"A","time":"10:00","text":"oldest"},{"id":"m1","sender":"A","time":"10:01","text":"same"},{"id":"m2","sender":"B","time":"10:02","text":"newer"}]`
	top2 := `[{"id":"m0","sender":"A","time":"10:00","text":"oldest"},{"id":"m1","sender":"A","time":"10:01","text":"same"}]`
	var topCalls, bottomCalls, historyCalls, metricCalls int
	eval := func(ctx context.Context, expr string) (json.RawMessage, error) {
		switch expr {
		case messagesJS:
			return jsStringRaw(initial), nil
		case messageScrollerMetricsJS:
			metricCalls++
			if metricCalls == 1 {
				return jsStringRaw(`{"exists":true,"top":1600,"max":1000,"scrollHeight":1600,"clientHeight":600}`), nil
			}
			return jsStringRaw(`{"exists":true,"top":0,"max":1600,"scrollHeight":2200,"clientHeight":600}`), nil
		case messageScrollTopJS:
			topCalls++
			return jsStringRaw(`{"ok":true,"exists":true,"top":0,"max":1600,"scrollHeight":2200,"clientHeight":600}`), nil
		case messagesHistoryJS:
			historyCalls++
			if historyCalls == 1 {
				return jsStringRaw(top1), nil
			}
			return jsStringRaw(top2), nil
		case messageScrollBottomJS:
			bottomCalls++
			return jsStringRaw(`{"ok":true,"exists":true,"top":1600,"max":1600}`), nil
		default:
			return nil, fmt.Errorf("unexpected eval expression: %.80s", expr)
		}
	}
	got, err := fetchMessagesDOM(context.Background(), eval, defaultMessagesLimit)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"oldest", "same", "newer", "newest"}
	if len(got) != len(want) {
		t.Fatalf("got %d messages, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Index != i || got[i].Text != want[i] {
			t.Fatalf("message[%d] = %+v, want text %q with index %d", i, got[i], want[i], i)
		}
	}
	if topCalls != 3 {
		t.Fatalf("scroll top calls = %d, want 3 (until stable history)", topCalls)
	}
	if historyCalls != 3 {
		t.Fatalf("history snapshot calls = %d, want 3", historyCalls)
	}
	if bottomCalls != 1 {
		t.Fatalf("scroll bottom calls = %d, want 1", bottomCalls)
	}
}

func TestFetchMessagesDOMLimitKeepsNewestMessages(t *testing.T) {
	overrideMessageHistoryTiming(t)
	initial := `[{"id":"m3","sender":"D","text":"three"},{"id":"m4","sender":"E","text":"four"},{"id":"m5","sender":"F","text":"five"}]`
	all := `[{"id":"m0","sender":"A","text":"zero"},{"id":"m1","sender":"B","text":"one"},{"id":"m2","sender":"C","text":"two"},{"id":"m3","sender":"D","text":"three"},{"id":"m4","sender":"E","text":"four"},{"id":"m5","sender":"F","text":"five"}]`
	var topCalls, bottomCalls int
	eval := func(ctx context.Context, expr string) (json.RawMessage, error) {
		switch expr {
		case messagesJS:
			return jsStringRaw(initial), nil
		case messageScrollerMetricsJS:
			return jsStringRaw(`{"exists":true,"top":1600,"max":1000,"scrollHeight":1600,"clientHeight":600}`), nil
		case messageScrollTopJS:
			topCalls++
			return jsStringRaw(`{"ok":true,"exists":true,"top":0,"max":1600,"scrollHeight":2200,"clientHeight":600}`), nil
		case messagesHistoryJS:
			return jsStringRaw(all), nil
		case messageScrollBottomJS:
			bottomCalls++
			return jsStringRaw(`{"ok":true,"exists":true,"top":1600,"max":1600}`), nil
		default:
			return nil, fmt.Errorf("unexpected eval expression: %.80s", expr)
		}
	}
	got, err := fetchMessagesDOM(context.Background(), eval, 4)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"two", "three", "four", "five"}
	if len(got) != len(want) {
		t.Fatalf("got %d messages, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Index != i || got[i].Text != want[i] {
			t.Fatalf("message[%d] = %+v, want text %q with index %d", i, got[i], want[i], i)
		}
	}
	if topCalls != 1 || bottomCalls != 1 {
		t.Fatalf("scroll calls = top %d bottom %d, want 1 and 1", topCalls, bottomCalls)
	}
}

func TestFetchMessagesDOMLimitSkipsScrollWhenVisibleEnough(t *testing.T) {
	initial := `[{"id":"m0","text":"zero"},{"id":"m1","text":"one"},{"id":"m2","text":"two"}]`
	eval := func(ctx context.Context, expr string) (json.RawMessage, error) {
		if expr == messagesJS {
			return jsStringRaw(initial), nil
		}
		return nil, fmt.Errorf("unexpected eval expression after limit already satisfied: %.80s", expr)
	}
	got, err := fetchMessagesDOM(context.Background(), eval, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Text != "one" || got[1].Text != "two" {
		t.Fatalf("got %+v, want newest two messages", got)
	}
}

func TestFetchMessagesDOMNoScrollerReturnsVisibleMessages(t *testing.T) {
	initial := `[{"id":"m0","text":"zero"},{"id":"m1","text":"one"}]`
	eval := func(ctx context.Context, expr string) (json.RawMessage, error) {
		switch expr {
		case messagesJS:
			return jsStringRaw(initial), nil
		case messageScrollerMetricsJS:
			return jsStringRaw(`{"exists":false}`), nil
		default:
			return nil, fmt.Errorf("unexpected eval expression without scroller: %.80s", expr)
		}
	}
	got, err := fetchMessagesDOM(context.Background(), eval, defaultMessagesLimit)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Text != "zero" || got[1].Text != "one" {
		t.Fatalf("got %+v, want visible messages", got)
	}
}

func TestFetchMessagesDOMDeduplicatesByDOMIDAcrossSnapshots(t *testing.T) {
	overrideMessageHistoryTiming(t)
	messageHistoryStableRounds = 1
	initial := `[{"id":"new","sender":"A","time":"10:00","text":"same"}]`
	older := `[{"id":"old","sender":"A","time":"10:00","text":"same"},{"id":"new","sender":"A","time":"10:00","text":"same"}]`
	eval := func(ctx context.Context, expr string) (json.RawMessage, error) {
		switch expr {
		case messagesJS:
			return jsStringRaw(initial), nil
		case messageScrollerMetricsJS:
			return jsStringRaw(`{"exists":true,"top":100,"max":100,"scrollHeight":700,"clientHeight":600}`), nil
		case messageScrollTopJS:
			return jsStringRaw(`{"ok":true,"exists":true,"top":0,"max":100,"scrollHeight":700,"clientHeight":600}`), nil
		case messagesHistoryJS:
			return jsStringRaw(older), nil
		case messageScrollBottomJS:
			return jsStringRaw(`{"ok":true,"exists":true,"top":100,"max":100}`), nil
		default:
			return nil, fmt.Errorf("unexpected eval expression: %.80s", expr)
		}
	}
	got, err := fetchMessagesDOM(context.Background(), eval, defaultMessagesLimit)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d messages, want both duplicate-text messages with distinct DOM IDs: %+v", len(got), got)
	}
	if got[0].Sender != "A" || got[1].Sender != "A" || got[0].Text != "same" || got[1].Text != "same" {
		t.Fatalf("unexpected dedup result: %+v", got)
	}
}

func TestMessageHistoryMergeOlderFillsGapsAndDeduplicates(t *testing.T) {
	rec := func(key string) messageRecord {
		return messageRecord{Message: Message{Text: key}, Key: key}
	}
	h := newMessageHistory([]messageRecord{rec("m1"), rec("m3")})
	if added := h.mergeOlder([]messageRecord{rec("m0"), rec("m1"), rec("m2"), rec("m3")}); added != 2 {
		t.Fatalf("added = %d, want 2", added)
	}
	if got := h.finalize(10); len(got) != 4 || got[0].Text != "m0" || got[1].Text != "m1" || got[2].Text != "m2" || got[3].Text != "m3" {
		t.Fatalf("merged messages = %+v", got)
	}
	if added := h.mergeOlder([]messageRecord{rec("m0"), rec("m1")}); added != 0 {
		t.Fatalf("duplicate merge added = %d, want 0", added)
	}
}

func TestMessageHistoryJSIncludesScrollerAndHiddenSnapshots(t *testing.T) {
	for _, want := range []string{".js-message-item", "idOf", "data-message-id", "items.push({id: idOf(el)"} {
		if !strings.Contains(messagesHistoryJS, want) {
			t.Errorf("messagesHistoryJS missing %q", want)
		}
	}
	if !strings.Contains(messagesJS, "els = els.filter(visible);") {
		t.Error("readiness messagesJS must keep the visible filter")
	}
	if strings.Contains(messagesHistoryJS, "els = els.filter(visible);") {
		t.Error("messagesHistoryJS must include hidden .js-message-item nodes")
	}
	for _, want := range []string{".scroller", "scrollHeight > p.clientHeight", "overflowY"} {
		if !strings.Contains(messageScrollerFinderJS, want) {
			t.Errorf("messageScrollerFinderJS missing %q", want)
		}
	}
	for _, want := range []string{".scroller", "scrollTop = 0", "Event('scroll'", "WheelEvent", "deltaY: -600"} {
		if !strings.Contains(messageScrollTopJS, want) {
			t.Errorf("messageScrollTopJS missing %q", want)
		}
	}
	for _, want := range []string{".scroller", "scrollTop = max", "Event('scroll'", "WheelEvent", "deltaY: 600"} {
		if !strings.Contains(messageScrollBottomJS, want) {
			t.Errorf("messageScrollBottomJS missing %q", want)
		}
	}
}

func TestNormalizeMessagesLimit(t *testing.T) {
	for _, tc := range []struct {
		in   int
		want int
	}{
		{0, defaultMessagesLimit},
		{1, 1},
		{50, 50},
		{maxMessagesLimit, maxMessagesLimit},
		{maxMessagesLimit + 500, maxMessagesLimit},
	} {
		got, err := normalizeMessagesLimit(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("normalizeMessagesLimit(%d) = %d, %v; want %d, nil", tc.in, got, err, tc.want)
		}
	}
	if _, err := normalizeMessagesLimit(-1); err == nil {
		t.Fatal("negative limit must fail")
	}
}

func TestMCPMessagesSchemaIncludesLimit(t *testing.T) {
	if !strings.Contains(feishuMessagesSchema, `"limit":{"type":"integer","minimum":1,"maximum":1000}`) {
		t.Fatalf("feishuMessagesSchema missing limit constraint: %s", feishuMessagesSchema)
	}
}

func TestChatParamsDecodesLimit(t *testing.T) {
	var p chatParams
	if err := json.Unmarshal([]byte(`{"chat_id":"chat-1","limit":25}`), &p); err != nil {
		t.Fatal(err)
	}
	if p.ChatID != "chat-1" || p.Limit != 25 {
		t.Fatalf("chatParams = %+v", p)
	}
}
