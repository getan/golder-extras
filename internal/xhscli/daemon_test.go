package xhscli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The daemon must answer status without starting Chrome: only login/home/
// search may open a browser window.
func TestDaemonStatusRPCWithoutBrowser(t *testing.T) {
	dir, err := os.MkdirTemp("", "gxhs-")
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
	svc := NewService(State{Dir: dir}, nil)
	st := svc.Status(context.Background())
	if st.Browser || st.LoggedIn {
		t.Fatalf("status without browser = %+v", st)
	}
	if st.Profile == "" {
		t.Fatal("status must report the profile path")
	}
}

func TestDaemonPostRequiresConfirmation(t *testing.T) {
	dir, err := os.MkdirTemp("", "gxhs-post-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	state, err := OpenState(dir)
	if err != nil {
		t.Fatal(err)
	}
	imagePath := filepath.Join(dir, "photo.jpg")
	if err := os.WriteFile(imagePath, []byte("fake jpg"), 0o600); err != nil {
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
	if err := CallOnce(ctx, state, "post",
		map[string]any{"title": "标题", "desc": "正文", "media": []string{imagePath}}, &conf); err != nil {
		t.Fatal(err)
	}
	if conf.ID == "" || !strings.Contains(conf.Summary, "标题") ||
		!strings.Contains(conf.Summary, "photo.jpg") {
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
		map[string]any{"title": "标题", "desc": "正文", "media": []string{imagePath}, "confirm_id": conf.ID},
		&posted); err == nil {
		t.Fatal("an unapproved ticket must not post")
	}
	var ok map[string]bool
	if err := CallOnce(ctx, state, "confirm",
		map[string]any{"id": conf.ID, "approve": true}, &ok); err != nil {
		t.Fatal(err)
	}
	if err := CallOnce(ctx, state, "post",
		map[string]any{"title": "别的标题", "desc": "正文", "media": []string{imagePath}, "confirm_id": conf.ID},
		&posted); err == nil || !strings.Contains(err.Error(), "different post") {
		t.Fatalf("wrong title with approved ticket: %v", err)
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
