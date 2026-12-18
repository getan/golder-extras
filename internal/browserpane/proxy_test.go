package browserpane

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteChromeWrapper(t *testing.T) {
	dir := t.TempDir()
	chrome := "/Applications/Chromium.app/Contents/MacOS/Chromium"
	path, err := writeChromeWrapper(dir, chrome, "http://127.0.0.1:7897",
		[]string{"--force-webrtc-ip-handling-policy=disable_non_proxied_udp"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	if !strings.HasPrefix(script, "#!/bin/sh\n") {
		t.Fatalf("wrapper must be a sh script: %q", script)
	}
	if !strings.Contains(script, chrome) || !strings.Contains(script, "--proxy-server=") ||
		!strings.Contains(script, "http://127.0.0.1:7897") ||
		!strings.Contains(script, "--force-webrtc-ip-handling-policy=disable_non_proxied_udp") ||
		!strings.Contains(script, `"$@"`) {
		t.Fatalf("wrapper script missing chrome/proxy/args: %q", script)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("wrapper mode = %o, want 700", info.Mode().Perm())
	}
	if filepath.Base(path) != "chrome-wrapper.sh" {
		t.Fatalf("wrapper path = %s", path)
	}
}
