package bcli

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/getan/golder-extras/internal/bapi"
	"github.com/getan/golder-extras/internal/player"
)

// mpvArgs is the one place the playback command is built.
//
// The picture must be drawn by a process that owns the terminal: the daemon is
// detached and its stdout is a log file, so an mpv child of it can only lose
// its frames.
//
// Two terminal renderers are available. tct draws one coloured half-block per
// cell, so the picture is only columns x (rows*2) pixels — a 40-column pane is
// 40x50, which is the mosaic people see. kitty uses the Kitty graphics protocol
// and paints real pixels; Ghostty, kitty and WezTerm implement it. Choose by
// environment, not by guesswork: GOLDER_BILI_VO overrides, then a kitty-capable
// terminal is detected, otherwise tct.
//
// DASH serves video and audio as two URLs; --audio-file binds them on the same
// load, so no muxing step is needed.
func mpvArgs(stream bapi.Stream, title string) []string {
	vo := videoOutput()
	args := []string{
		"--vo=" + vo,
		// term-osd-bar draws a seek bar inside the terminal output. tct has no
		// window, so without this there is no progress indicator at all: the
		// terminal only shows frames.
		"--term-osd-bar",
		"--osd-bar-w=40",
		"--osd-bar-h=1",
		// Keep the terminal legible: mpv's default OSD font is sized for a
		// window, and a huge bar covers a third of a 30-row pane.
		"--osd-font-size=14",
		"--osd-bar-align-y=-0.9",
		"--really-quiet",
		"--force-window=no",
		// The person needs the transport keys and a way out; tct has no OSC
		// buttons, so the keys are the only control surface.
		"--input-default-bindings",
		"--input-vo-keyboard=yes",
	}
	if vo == "kitty" {
		// Size is in PIXELS: mpv draws the image at the requested pixel size.
		// 160x90 (the first attempt) was a thumbnail on a large pane; the old
		// terminal-size default (0) can be huge and flood the pty. Everything
		// is tunable because the right trade-off depends on the machine.
		// Measured at fps=10 over ten seconds: 160x90 1.8MB, 320x180 6.9MB,
		// uncapped 12.2MB (which starved key input). 320x180 at fps=5 keeps
		// roughly double the previous traffic for four times the area.
		args = append(args,
			"--vf=fps="+envOr("GOLDER_BILI_KITTY_FPS", "5"),
			"--vo-kitty-width="+envOr("GOLDER_BILI_KITTY_WIDTH", "320"),
			"--vo-kitty-height="+envOr("GOLDER_BILI_KITTY_HEIGHT", "180"),
			// Stay on the primary screen: a pane switching to the alternate
			// screen is passed through to the outer terminal, hiding TUIOS's UI.
			"--vo-kitty-alt-screen=no",
		)
		// Shared memory would cut the pty to a few kilobytes, but the object is
		// not visible through this terminal stack: the pane goes black. It is
		// opt-in only, for terminals that can read it.
		if os.Getenv("GOLDER_BILI_KITTY_SHM") == "1" {
			args = append(args, "--vo-kitty-use-shm=yes")
		}
	}
	if title != "" {
		args = append(args, "--title="+title)
	}
	args = append(args, player.MPVHTTPHeaderArgs(bapi.PlaybackHeaders())...)
	if stream.AudioURL != "" {
		args = append(args, "--audio-file="+stream.AudioURL)
	}
	return append(args, stream.VideoURL)
}

// PlayCommand returns the command that plays a resolved stream on this
// terminal. Callers run it attached to their own tty (tea.ExecProcess in the
// TUI, cmd.Run in the CLI), which is what makes the video appear in the pane.
func PlayCommand(stream bapi.Stream, title string) (*exec.Cmd, error) {
	if stream.VideoURL == "" {
		return nil, fmt.Errorf("bilibili: no video stream to play")
	}
	path, err := exec.LookPath("mpv")
	if err != nil {
		return nil, fmt.Errorf("playback needs mpv: install it and try again")
	}
	cmd := exec.Command(path, mpvArgs(stream, title)...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd, nil
}

// ForegroundRequested reports whether the person asked for an in-terminal
// renderer (tct or kitty). With no override, playback runs in the daemon-owned
// mpv window, so the pane that launched it stays usable and pressing Enter on
// another row simply switches the video.
func ForegroundRequested() bool {
	switch strings.TrimSpace(os.Getenv("GOLDER_BILI_VO")) {
	case "tct", "kitty":
		return true
	}
	return false
}

// PlaybackMode names where Enter sends the picture, so the UI can show the
// chosen path instead of leaving "no window" unexplained.
func PlaybackMode() string {
	switch v := strings.TrimSpace(os.Getenv("GOLDER_BILI_VO")); v {
	case "tct", "kitty":
		return "内嵌 " + v
	}
	return "独立窗口"
}

// TitleFor is the window title handed to mpv: short enough for a terminal
// title bar, and never the raw API title with its tags.
func TitleFor(np NowPlaying) string {
	t := bapi.CleanText(np.Title)
	if np.Height > 0 {
		return fmt.Sprintf("%s (%dp)", t, np.Height)
	}
	return t
}

// describeStream is used by error messages and logs.
func describeStream(s bapi.Stream) string {
	parts := []string{fmt.Sprintf("%dx%d", s.Width, s.Height)}
	if s.Codecs != "" {
		parts = append(parts, s.Codecs)
	}
	if s.AudioURL == "" {
		parts = append(parts, "no audio track")
	}
	return strings.Join(parts, " ")
}

// envOr returns the environment value or def when unset/blank.
func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// videoOutput picks the inline video renderer for this terminal.
//
// GOLDER_BILI_VO wins, then a Kitty-capable terminal, then tct.
//
// Kitty does render here: a compliant test image appears in a Ghostty+TUIOS
// pane. Two earlier conclusions about this stack were wrong, both caused by
// screenshots, which cannot capture the Kitty image layer:
//
//   - "kitty renders nothing" was false; the picture was there, the capture
//     was blind to it.
//   - The black pane came from --vo-kitty-use-shm=yes, whose shared-memory
//     object this stack cannot read. Direct transmission is the working path,
//     and mpvArgs caps its traffic with fps/size limits instead.
//
// GHOSTTY_* is checked first because TERM_PROGRAM reports TUIOS through the
// multiplexer while the frames are painted by Ghostty underneath.
func videoOutput() string {
	if v := strings.TrimSpace(os.Getenv("GOLDER_BILI_VO")); v != "" {
		return v
	}
	if os.Getenv("GHOSTTY_BIN_DIR") != "" || os.Getenv("GHOSTTY_RESOURCES_DIR") != "" {
		return "kitty"
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("TERM_PROGRAM"))) {
	case "ghostty", "kitty", "wezterm":
		return "kitty"
	}
	term := strings.ToLower(os.Getenv("TERM"))
	for _, name := range []string{"kitty", "ghostty", "wezterm"} {
		if strings.Contains(term, name) {
			return "kitty"
		}
	}
	return "tct"
}
