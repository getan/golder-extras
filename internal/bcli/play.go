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
		// Frames travel through shared memory instead of the pty. Without this
		// the VO writes ~2 MB/s of base64 graphics sequences; the terminal
		// multiplexer spends all its time forwarding them and stops handling
		// keys — the whole UI goes deaf until mpv exits.
		if os.Getenv("GOLDER_BILI_KITTY_SHM") != "0" {
			args = append(args, "--vo-kitty-use-shm=yes")
		}
		// Stay on the primary screen. A pane switching to the alternate screen
		// is passed through to the outer terminal, which hides TUIOS's own UI
		// and leaves the keyboard looking dead.
		args = append(args, "--vo-kitty-alt-screen=no")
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

// videoOutput picks the inline video renderer for this terminal.
//
// Precedence: GOLDER_BILI_VO (so a person can force gpu/kitty/tct), then a
// terminal known to implement the Kitty graphics protocol, then tct.
//
// Ghostty exports GHOSTTY_BIN_DIR/GHOSTTY_RESOURCES_DIR even when another
// multiplexer owns TERM_PROGRAM, which is exactly the case here (TERM_PROGRAM
// says TUIOS but the frames go to Ghostty). Terminals that only speak
// xterm-256color keep tct: kitty graphics would paint nothing there.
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
