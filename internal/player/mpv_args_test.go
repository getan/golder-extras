package player

import (
	"strings"
	"testing"
)

// Video mode must open mpv's own window (gpu) and never disable video; the
// pane that launched it stays usable because frames never cross the terminal.
func TestMPVStartArgsVideo(t *testing.T) {
	args := strings.Join(mpvStartArgs("/tmp/x.sock", Options{Video: true, Title: "Clip (1080p)"}), " ")
	for _, want := range []string{"--vo=gpu", "--force-window=no", "--title=Clip (1080p)", "--input-ipc-server=/tmp/x.sock"} {
		if !strings.Contains(args, want) {
			t.Errorf("missing %q: %s", want, args)
		}
	}
	if strings.Contains(args, "--no-video") {
		t.Errorf("video mode must not pass --no-video: %s", args)
	}
}

// The default (music players) keeps the audio-only behaviour.
func TestMPVStartArgsAudioOnly(t *testing.T) {
	args := strings.Join(mpvStartArgs("/tmp/x.sock", Options{}), " ")
	if !strings.Contains(args, "--no-video") {
		t.Errorf("audio-only mode must keep --no-video: %s", args)
	}
	if strings.Contains(args, "--vo=gpu") {
		t.Errorf("audio-only mode must not ask for a video output: %s", args)
	}
}

func TestMPVStartArgsHTTPHeaders(t *testing.T) {
	args := mpvStartArgs("/tmp/x.sock", Options{HTTPHeaders: map[string]string{
		"User-Agent": "Mozilla/5.0",
		"Referer":    "https://www.bilibili.com/",
	}})
	joined := strings.Join(args, " ")
	for _, want := range []string{"--user-agent=Mozilla/5.0", "--http-header-fields=Referer: https://www.bilibili.com/"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q: %s", want, joined)
		}
	}
	if strings.Contains(joined, "User-Agent:") {
		t.Fatalf("User-Agent must not ride --http-header-fields (duplicate header): %s", joined)
	}
}

func TestMPVHTTPHeaderArgsEmpty(t *testing.T) {
	if got := MPVHTTPHeaderArgs(nil); len(got) != 0 {
		t.Fatalf("nil headers produced %v", got)
	}
	if got := MPVHTTPHeaderArgs(map[string]string{" ": "ignored", "X-Test": " "}); len(got) != 0 {
		t.Fatalf("blank headers produced %v", got)
	}
}
