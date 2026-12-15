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
