package feishucli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

	if err := SaveMessengerURL(state, "https://example.feishu.cn/next/messenger/"); err != nil {
		t.Fatal(err)
	}
	if got := MessengerURL(state); got != "https://example.feishu.cn/next/messenger/" {
		t.Fatalf("MessengerURL after save = %q", got)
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

func TestClearDevToolsPort(t *testing.T) {
	dir := t.TempDir()
	portFile := filepath.Join(dir, "DevToolsActivePort")
	if err := os.WriteFile(portFile, []byte("12345\n/devtools/browser/stale\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	clearDevToolsPort(dir)
	if _, err := os.Stat(portFile); !os.IsNotExist(err) {
		t.Fatalf("DevToolsActivePort was not removed: %v", err)
	}
}

func TestServicePrepareRequiresMessengerURL(t *testing.T) {
	t.Setenv("GOLDER_FEISHU_URL", "")
	svc := NewService(State{Dir: t.TempDir()}, nil)
	if _, err := svc.Prepare(context.Background()); err == nil || !strings.Contains(err.Error(), "messenger URL") {
		t.Fatalf("Prepare without a configured URL = %v", err)
	}
	if svc.browser != nil {
		t.Fatal("Prepare must not start the browser without a configured URL")
	}
}

func TestResetChromeSession(t *testing.T) {
	profile := t.TempDir()
	def := filepath.Join(profile, "Default")
	if err := os.MkdirAll(filepath.Join(def, "Sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(def, "Sessions", "Tabs_1"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{
		"browser": map[string]any{"show_home_button": true},
		"profile": map[string]any{"exit_type": "Crashed", "name": "Default"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(def, "Preferences"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	resetChromeSession(profile)
	if _, err := os.Stat(filepath.Join(def, "Sessions")); !os.IsNotExist(err) {
		t.Fatalf("Sessions dir still exists: %v", err)
	}
	gotRaw, err := os.ReadFile(filepath.Join(def, "Preferences"))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(gotRaw, &got); err != nil {
		t.Fatal(err)
	}
	prof, _ := got["profile"].(map[string]any)
	if prof["exit_type"] != "Normal" || prof["exited_cleanly"] != true || prof["name"] != "Default" {
		t.Fatalf("profile prefs after reset = %#v", prof)
	}
	if _, ok := got["browser"]; !ok {
		t.Fatalf("unrelated preferences were dropped: %#v", got)
	}
}
