package feishucli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMessengerURLConfiguration(t *testing.T) {
	dir := t.TempDir()
	state := State{Dir: dir}
	t.Setenv("GOLDER_FEISHU_URL", "")

	if got := MessengerURL(state); got != "" {
		t.Fatalf("MessengerURL with nothing configured = %q, want empty", got)
	}
	if _, err := requireMessengerURL(state); err == nil {
		t.Fatal("requireMessengerURL must fail without a configured URL")
	}
	if _, err := loginPageURL(state); err == nil {
		t.Fatal("loginPageURL must fail without a configured URL")
	}

	if err := SaveMessengerURL(state, "https://example.feishu.cn/next/messenger/"); err != nil {
		t.Fatal(err)
	}
	if got := MessengerURL(state); got != "https://example.feishu.cn/next/messenger/" {
		t.Fatalf("MessengerURL after save = %q", got)
	}
	page, err := loginPageURL(state)
	if err != nil || page != "https://example.feishu.cn/login" {
		t.Fatalf("loginPageURL = %q, %v", page, err)
	}
	info, err := os.Stat(filepath.Join(dir, messengerURLFile))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("messenger_url permissions = %v, want 0600", info.Mode().Perm())
	}

	t.Setenv("GOLDER_FEISHU_URL", "https://env.example.feishu.cn/next/messenger/")
	if got := MessengerURL(state); got != "https://env.example.feishu.cn/next/messenger/" {
		t.Fatalf("env override = %q", got)
	}
}

func TestValidMessengerURL(t *testing.T) {
	good := []string{
		"https://example.feishu.cn/next/messenger/",
		"https://team.feishu.cn/next/messenger/",
	}
	for _, u := range good {
		if !ValidMessengerURL(u) {
			t.Errorf("ValidMessengerURL(%q) = false, want true", u)
		}
	}
	bad := []string{
		"",
		"http://example.feishu.cn/next/messenger/",
		"https://example.com/next/messenger/",
		"https://example.feishu.cn/next/calendar/",
		"not a url",
	}
	for _, u := range bad {
		if ValidMessengerURL(u) {
			t.Errorf("ValidMessengerURL(%q) = true, want false", u)
		}
	}
}

func TestSeedMessengerURL(t *testing.T) {
	t.Setenv("GOLDER_FEISHU_URL", "")
	src, dst := t.TempDir(), t.TempDir()
	if err := SaveMessengerURL(State{Dir: src}, "https://example.feishu.cn/next/messenger/"); err != nil {
		t.Fatal(err)
	}
	if err := seedMessengerURL(src, dst); err != nil {
		t.Fatal(err)
	}
	if got := MessengerURL(State{Dir: dst}); got != "https://example.feishu.cn/next/messenger/" {
		t.Fatalf("seedMessengerURL copied %q", got)
	}
	if err := seedMessengerURL(t.TempDir(), t.TempDir()); err != nil {
		t.Fatalf("missing source must not error: %v", err)
	}
}
