package feishucli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The daemon must answer status without starting Chrome: only login/chats/
// messages/send may open a browser window.
func TestDaemonStatusRPCWithoutBrowser(t *testing.T) {
	dir, err := os.MkdirTemp("", "gfs-")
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
		done <- Daemon{State: state}.Run(ctx, nil)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		var st Status
		callCtx, callCancel := context.WithTimeout(ctx, 500*time.Millisecond)
		err := CallOnce(callCtx, state, "status", nil, &st)
		callCancel()
		if err == nil {
			if st.Browser || st.LoggedIn {
				t.Fatalf("status started a browser or claimed login: %+v", st)
			}
			if st.Message == "" {
				t.Fatal("status must explain how to log in")
			}
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("daemon did not serve status: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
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

func TestServiceStatusWithoutBrowser(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GOLDER_FEISHU_URL", "")
	svc := NewService(State{Dir: dir}, nil)
	st := svc.Status(context.Background())
	if st.Browser || st.LoggedIn {
		t.Fatalf("status without browser = %+v", st)
	}
	if st.Profile == "" {
		t.Fatal("status must report the profile path")
	}
	if st.URL != "" {
		t.Fatalf("status URL without configuration = %q, want empty", st.URL)
	}
	if !strings.Contains(st.Message, "messenger URL") {
		t.Fatalf("status must explain how to configure the messenger URL: %q", st.Message)
	}
	t.Setenv("GOLDER_FEISHU_URL", "https://example.feishu.cn/next/messenger/")
	st = svc.Status(context.Background())
	if st.URL != "https://example.feishu.cn/next/messenger/" {
		t.Fatalf("status URL = %q", st.URL)
	}
}

func TestDaemonPrepareWithoutURL(t *testing.T) {
	t.Setenv("GOLDER_FEISHU_URL", "")
	dir := t.TempDir()
	state, err := OpenState(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- Daemon{State: state}.Run(ctx, nil)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		callCtx, callCancel := context.WithTimeout(ctx, time.Second)
		var st Status
		err := CallOnce(callCtx, state, "prepare", nil, &st)
		callCancel()
		if err != nil && strings.Contains(err.Error(), "messenger URL") {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("prepare without a configured URL: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := os.Stat(filepath.Join(dir, "chrome-profile")); err == nil {
		t.Fatal("prepare without a configured URL must not create a Chrome profile")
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

func TestDaemonSendRequiresConfirmation(t *testing.T) {
	dir, err := os.MkdirTemp("", "gfs-send-")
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
	if err := CallOnce(ctx, state, "send",
		map[string]any{"chat_index": 2, "text": "hello feishu"}, &conf); err != nil {
		t.Fatal(err)
	}
	if conf.ID == "" || !strings.Contains(conf.Summary, "hello feishu") ||
		!strings.Contains(conf.Summary, "#2") {
		t.Fatalf("ticket = %+v", conf)
	}
	if _, err := os.Stat(filepath.Join(dir, "chrome-profile")); err == nil {
		t.Fatal("requesting a send ticket must not start the browser")
	}
	var pending []Confirmation
	if err := CallOnce(ctx, state, "confirmations", nil, &pending); err != nil {
		t.Fatal(err)
	}
	if len(pending) != 1 || pending[0].ID != conf.ID {
		t.Fatalf("pending = %+v", pending)
	}
	var sent Sent
	if err := CallOnce(ctx, state, "send",
		map[string]any{"chat_index": 2, "text": "hello feishu", "confirm_id": conf.ID}, &sent); err == nil {
		t.Fatal("an unapproved ticket must not send")
	}
	var ok map[string]bool
	if err := CallOnce(ctx, state, "confirm",
		map[string]any{"id": conf.ID, "approve": true}, &ok); err != nil {
		t.Fatal(err)
	}
	if err := CallOnce(ctx, state, "send",
		map[string]any{"chat_index": 2, "text": "different", "confirm_id": conf.ID}, &sent); err == nil ||
		!strings.Contains(err.Error(), "different message") {
		t.Fatalf("wrong text with approved ticket: %v", err)
	}
	var conf2 Confirmation
	if err := CallOnce(ctx, state, "send",
		map[string]any{"chat_index": 2, "text": "hello feishu"}, &conf2); err != nil {
		t.Fatal(err)
	}
	if err := CallOnce(ctx, state, "confirm",
		map[string]any{"id": conf2.ID, "approve": true}, &ok); err != nil {
		t.Fatal(err)
	}
	if err := CallOnce(ctx, state, "send",
		map[string]any{"chat_index": 3, "text": "hello feishu", "confirm_id": conf2.ID}, &sent); err == nil ||
		!strings.Contains(err.Error(), "different message") {
		t.Fatalf("wrong chat with approved ticket: %v", err)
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
