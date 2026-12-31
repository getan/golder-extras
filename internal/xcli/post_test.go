package xcli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseCreateTweet(t *testing.T) {
	body := `{"data":{"create_tweet":{"tweet_results":{"result":{
      "__typename":"Tweet","rest_id":"123","legacy":{"full_text":"hello &amp; world"},
      "core":{"user_results":{"result":{"core":{"name":"Alice","screen_name":"alice"}}}}
    }}}}}`
	posted, ok, err := parseCreateTweet([]byte(body))
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if posted.ID != "123" || posted.URL != "https://x.com/alice/status/123" ||
		posted.Text != "hello & world" {
		t.Fatalf("posted = %+v", posted)
	}
}

func TestParseCreateTweetError(t *testing.T) {
	_, ok, err := parseCreateTweet([]byte(`{"errors":[{"message":"Something went wrong"}]}`))
	if ok || err == nil || !strings.Contains(err.Error(), "Something went wrong") {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestIsCreateTweetResponse(t *testing.T) {
	if !isCreateTweetResponse("https://x.com/i/api/graphql/abc/CreateTweet") {
		t.Fatal("CreateTweet URL must match")
	}
	if !isCreateTweetResponse("https://x.com/i/api/graphql/abc/CreateNoteTweet") {
		t.Fatal("CreateNoteTweet URL must match")
	}
	if isCreateTweetResponse("https://x.com/i/api/graphql/abc/HomeTimeline") {
		t.Fatal("HomeTimeline URL must not match")
	}
}

func TestParseCreateNoteTweet(t *testing.T) {
	body := `{"data":{"create_note_tweet":{"tweet_results":{"result":{
      "__typename":"Tweet","rest_id":"456","legacy":{"full_text":"long &amp; text"},
      "core":{"user_results":{"result":{"core":{"name":"Alice","screen_name":"alice"}}}}
    }}}}}`
	posted, ok, err := parseCreateTweet([]byte(body))
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if posted.ID != "456" || posted.URL != "https://x.com/alice/status/456" ||
		posted.Text != "long & text" {
		t.Fatalf("posted = %+v", posted)
	}
}

func TestReplyTargetID(t *testing.T) {
	cases := []struct{ raw, want string }{
		{"https://x.com/alice/status/123", "123"},
		{"https://twitter.com/alice/status/456/photo/1", "456"},
		{"https://x.com/i/web/status/789", "789"},
		{"987", "987"},
	}
	for _, tc := range cases {
		got, err := replyTargetID(tc.raw)
		if err != nil || got != tc.want {
			t.Fatalf("replyTargetID(%q) = %q, %v; want %q", tc.raw, got, err, tc.want)
		}
	}
	for _, raw := range []string{"", "https://example.com/alice/status/1", "https://x.com/alice", "https://x.com/alice/status/nope", "not a url"} {
		if got, err := replyTargetID(raw); err == nil {
			t.Fatalf("replyTargetID(%q) = %q, want error", raw, got)
		}
	}
}

func TestParsePausedCreateTweet(t *testing.T) {
	params := json.RawMessage(`{"requestId":"job-1","request":{"url":"https://x.com/i/api/graphql/abc/CreateTweet","method":"POST"},"responseStatusCode":200}`)
	got, ok := parsePausedCreateTweet(params)
	if !ok || got.RequestID != "job-1" || got.Status != 200 {
		t.Fatalf("paused CreateTweet = %+v ok=%v", got, ok)
	}
	if _, ok := parsePausedCreateTweet(json.RawMessage(`{"requestId":"job-2","request":{"url":"https://x.com/i/api/graphql/abc/HomeTimeline"}}`)); ok {
		t.Fatal("HomeTimeline must not match paused CreateTweet")
	}
	params = json.RawMessage(`{"requestId":"job-3","request":{"url":"https://x.com/i/api/graphql/abc/CreateNoteTweet","method":"POST"},"responseStatusCode":200}`)
	if got, ok := parsePausedCreateTweet(params); !ok || got.RequestID != "job-3" {
		t.Fatalf("paused CreateNoteTweet = %+v ok=%v", got, ok)
	}
}

func TestDecodeCDPBody(t *testing.T) {
	data, ok, err := decodeCDPBody(json.RawMessage(`{"body":"{\"a\":1}"}`))
	if err != nil || !ok || string(data) != `{"a":1}` {
		t.Fatalf("plain body = %q ok=%v err=%v", data, ok, err)
	}
	data, ok, err = decodeCDPBody(json.RawMessage(`{"body":"aGVsbG8=","base64Encoded":true}`))
	if err != nil || !ok || string(data) != "hello" {
		t.Fatalf("base64 body = %q ok=%v err=%v", data, ok, err)
	}
}

func TestIsMediaFinalizeResponse(t *testing.T) {
	if !isMediaFinalizeResponse("https://upload.twitter.com/1.1/media/upload.json?command=FINALIZE&media_id=1") {
		t.Fatal("FINALIZE URL must match")
	}
	if isMediaFinalizeResponse("https://upload.twitter.com/1.1/media/upload.json?command=INIT&total_bytes=3") {
		t.Fatal("INIT URL must not match")
	}
}

func TestDaemonPostRequiresConfirmation(t *testing.T) {
	dir, err := os.MkdirTemp("", "gx-post-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	state, err := OpenState(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- Daemon{State: state, Confirm: NewConfirmer()}.Run(ctx, nil)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		callCtx, callCancel := context.WithTimeout(ctx, 500*time.Millisecond)
		var st Status
		err = CallOnce(callCtx, state, "status", nil, &st)
		callCancel()
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("daemon did not start: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}

	var conf Confirmation
	if err := CallOnce(ctx, state, "post", map[string]any{"text": "hello world"}, &conf); err != nil {
		t.Fatal(err)
	}
	if conf.ID == "" || !strings.Contains(conf.Summary, "hello world") {
		t.Fatalf("ticket = %+v", conf)
	}
	if _, err := os.Stat(filepath.Join(dir, "chrome-profile")); err == nil {
		t.Fatal("requesting a post ticket must not start the browser")
	}
	var pending []Confirmation
	if err := CallOnce(ctx, state, "confirmations", nil, &pending); err != nil {
		t.Fatal(err)
	}
	if len(pending) != 1 || pending[0].ID != conf.ID {
		t.Fatalf("pending = %+v", pending)
	}
	var posted Posted
	if err := CallOnce(ctx, state, "post",
		map[string]any{"text": "hello world", "confirm_id": conf.ID}, &posted); err == nil {
		t.Fatal("an unapproved ticket must not post")
	}
	var ok map[string]bool
	if err := CallOnce(ctx, state, "confirm",
		map[string]any{"id": conf.ID, "approve": true}, &ok); err != nil {
		t.Fatal(err)
	}
	if err := CallOnce(ctx, state, "post",
		map[string]any{"text": "different text", "confirm_id": conf.ID}, &posted); err == nil ||
		!strings.Contains(err.Error(), "different post") {
		t.Fatalf("wrong text with approved ticket: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "chrome-profile")); err == nil {
		t.Fatal("a mismatched ticket must not start the browser")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("daemon returned: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("daemon did not stop")
	}
}

func TestDaemonReplyRequiresConfirmation(t *testing.T) {
	dir, err := os.MkdirTemp("", "gx-reply-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	state, err := OpenState(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- Daemon{State: state, Confirm: NewConfirmer()}.Run(ctx, nil)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		callCtx, callCancel := context.WithTimeout(ctx, 500*time.Millisecond)
		var st Status
		err = CallOnce(callCtx, state, "status", nil, &st)
		callCancel()
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("daemon did not start: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}

	const target = "https://x.com/alice/status/1"
	var conf Confirmation
	if err := CallOnce(ctx, state, "reply",
		map[string]any{"url": target, "text": "nice post"}, &conf); err != nil {
		t.Fatal(err)
	}
	if conf.ID == "" || !strings.Contains(conf.Summary, target) || !strings.Contains(conf.Summary, "nice post") {
		t.Fatalf("ticket = %+v", conf)
	}
	if _, err := os.Stat(filepath.Join(dir, "chrome-profile")); err == nil {
		t.Fatal("requesting a reply ticket must not start the browser")
	}
	var posted Posted
	if err := CallOnce(ctx, state, "reply",
		map[string]any{"url": target, "text": "nice post", "confirm_id": conf.ID}, &posted); err == nil {
		t.Fatal("an unapproved reply ticket must not post")
	}
	var ok map[string]bool
	if err := CallOnce(ctx, state, "confirm",
		map[string]any{"id": conf.ID, "approve": true}, &ok); err != nil {
		t.Fatal(err)
	}
	if err := CallOnce(ctx, state, "reply",
		map[string]any{"url": "https://x.com/alice/status/2", "text": "nice post", "confirm_id": conf.ID}, &posted); err == nil ||
		!strings.Contains(err.Error(), "different reply") {
		t.Fatalf("wrong target with approved reply ticket: %v", err)
	}
	if err := CallOnce(ctx, state, "reply",
		map[string]any{"url": "https://example.com/alice/status/1", "text": "hi"}, &conf); err == nil {
		t.Fatal("non-X reply target must be rejected")
	}
	if _, err := os.Stat(filepath.Join(dir, "chrome-profile")); err == nil {
		t.Fatal("invalid or mismatched reply must not start the browser")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("daemon returned: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("daemon did not stop")
	}
}
