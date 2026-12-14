package bcli

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/getan/golder-extras/internal/bapi"
)

// mpvArgs is the one place the playback command is built.
//
// The picture must be drawn by a process that owns the terminal: the daemon is
// detached and its stdout is a log file, so an mpv child of it can only lose
// its frames. vo=tct is used because it is the only inline video that renders
// here (kitty graphics answers the protocol query but never paints).
//
// DASH serves video and audio as two URLs; --audio-file binds them on the same
// load, so no muxing step is needed.
func mpvArgs(stream bapi.Stream, title string) []string {
	args := []string{
		"--vo=tct",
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
	if title != "" {
		args = append(args, "--title="+title)
	}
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
