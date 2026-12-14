package bcli

import "testing"

// videoOutput must follow the terminal it actually runs in. Ghostty exports
// GHOSTTY_BIN_DIR even when a multiplexer owns TERM_PROGRAM, which is the setup
// here (TERM_PROGRAM=TUIOS, frames painted by Ghostty).
func TestVideoOutputPrefersKittyForGhostty(t *testing.T) {
	t.Setenv("GOLDER_BILI_VO", "")
	t.Setenv("TERM_PROGRAM", "TUIOS")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("GHOSTTY_BIN_DIR", "/Applications/Ghostty.app/Contents/MacOS")
	if got := videoOutput(); got != "kitty" {
		t.Fatalf("videoOutput = %q, want kitty for Ghostty", got)
	}
}

// A plain xterm has no Kitty graphics: tct is the only renderer that paints.
func TestVideoOutputFallsBackToTCT(t *testing.T) {
	t.Setenv("GOLDER_BILI_VO", "")
	t.Setenv("GHOSTTY_BIN_DIR", "")
	t.Setenv("GHOSTTY_RESOURCES_DIR", "")
	t.Setenv("TERM_PROGRAM", "Apple_Terminal")
	t.Setenv("TERM", "xterm-256color")
	if got := videoOutput(); got != "tct" {
		t.Fatalf("videoOutput = %q, want tct", got)
	}
}

// The override wins, so a person can ask for gpu (a real window) or force tct.
func TestVideoOutputOverride(t *testing.T) {
	t.Setenv("GOLDER_BILI_VO", "gpu")
	if got := videoOutput(); got != "gpu" {
		t.Fatalf("videoOutput = %q, want the override gpu", got)
	}
}
