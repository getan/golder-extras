package bcli

import (
	"strings"
	"testing"

	"github.com/getan/golder-extras/internal/bapi"
)

// TestMPVArgsKeepBothStreams: DASH serves video and audio separately, and the
// audio must be bound with the same load. Dropping --audio-file is exactly the
// "picture but no sound" bug.
func TestMPVArgsKeepBothStreams(t *testing.T) {
	// Pin the renderer: which one is chosen depends on the terminal, and this
	// test is about the two DASH streams, not about video output selection.
	t.Setenv("GOLDER_BILI_VO", "tct")
	s := bapi.Stream{
		VideoURL: "https://cdn/video.m4s",
		AudioURL: "https://cdn/audio.m4s",
		Width:    852, Height: 480, Codecs: "avc1.64001F",
	}
	args := mpvArgs(s, "Title (480p)")
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--audio-file=https://cdn/audio.m4s") {
		t.Fatalf("audio track missing: %s", joined)
	}
	if args[len(args)-1] != "https://cdn/video.m4s" {
		t.Fatalf("video URL must be the last argument: %v", args)
	}
	if !strings.Contains(joined, "--vo=tct") {
		t.Fatalf("the pinned renderer must be passed through: %s", joined)
	}
}

// TestMPVArgsExposeProgressAndControls: tct paints no chrome of its own, so
// without these flags a stream runs with no seek bar and no answer to the
// transport keys.
func TestMPVArgsExposeProgressAndControls(t *testing.T) {
	args := mpvArgs(bapi.Stream{VideoURL: "https://cdn/v.m4s"}, "")
	joined := strings.Join(args, " ")
	for _, want := range []string{"--term-osd-bar", "--input-default-bindings", "--input-vo-keyboard=yes"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %s: %s", want, joined)
		}
	}
}

// TestMPVArgsWithoutAudio: an audio-less stream must not pass an empty
// --audio-file, which mpv would treat as a broken input.
func TestMPVArgsWithoutAudio(t *testing.T) {
	args := mpvArgs(bapi.Stream{VideoURL: "https://cdn/v.m4s"}, "")
	for _, a := range args {
		if strings.HasPrefix(a, "--audio-file=") {
			t.Fatalf("empty audio option leaked: %v", args)
		}
	}
}

// TestTitleFor: the mpv title is the cleaned video title plus its real height.
func TestTitleFor(t *testing.T) {
	got := TitleFor(NowPlaying{Title: `<em>原神</em> PV`, Height: 480})
	if got != "原神 PV (480p)" {
		t.Fatalf("TitleFor = %q", got)
	}
	if flat := TitleFor(NowPlaying{Title: "x"}); flat != "x" {
		t.Fatalf("height-less title = %q", flat)
	}
}

// TestMPVArgsKittyUsesSharedMemory: the pty must not carry the frames. Kitty's
// direct transmission floods the multiplexer (~10MB in 5s), which starves its
// event loop and kills key handling everywhere; shared memory cuts that to a
// few kilobytes of names.
func TestMPVArgsKittyUsesSharedMemory(t *testing.T) {
	t.Setenv("GOLDER_BILI_VO", "kitty")
	t.Setenv("GOLDER_BILI_KITTY_SHM", "")
	joined := strings.Join(mpvArgs(bapi.Stream{VideoURL: "https://cdn/v.m4s"}, ""), " ")
	for _, want := range []string{"--vo=kitty", "--vo-kitty-use-shm=yes", "--vo-kitty-alt-screen=no"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %s: %s", want, joined)
		}
	}
}

// TestMPVArgsKittyShmEscapeHatch: a terminal without shared-memory support gets
// a black picture, so the person needs a documented way back to direct frames.
func TestMPVArgsKittyShmEscapeHatch(t *testing.T) {
	t.Setenv("GOLDER_BILI_VO", "kitty")
	t.Setenv("GOLDER_BILI_KITTY_SHM", "0")
	joined := strings.Join(mpvArgs(bapi.Stream{VideoURL: "https://cdn/v.m4s"}, ""), " ")
	if strings.Contains(joined, "--vo-kitty-use-shm=yes") {
		t.Fatalf("shared memory must be off when GOLDER_BILI_KITTY_SHM=0: %s", joined)
	}
	if !strings.Contains(joined, "--vo-kitty-alt-screen=no") {
		t.Fatalf("alt-screen suppression is independent of shm: %s", joined)
	}
}

// TestMPVArgsTCTHasNoKittyFlags: tct knows none of these options; passing them
// would make mpv reject the whole command line.
func TestMPVArgsTCTHasNoKittyFlags(t *testing.T) {
	t.Setenv("GOLDER_BILI_VO", "tct")
	joined := strings.Join(mpvArgs(bapi.Stream{VideoURL: "https://cdn/v.m4s"}, ""), " ")
	if strings.Contains(joined, "--vo-kitty") {
		t.Fatalf("kitty options leaked into tct: %s", joined)
	}
}
