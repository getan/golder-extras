package bcli

import "testing"

// Ghostty exports GHOSTTY_BIN_DIR even when a multiplexer owns TERM_PROGRAM,
// which is this setup (TERM_PROGRAM=TUIOS, frames painted by Ghostty). Kitty
// does render here; screenshots simply cannot capture its image layer.
func TestVideoOutputPrefersKittyForGhostty(t *testing.T) {
	t.Setenv("GOLDER_BILI_VO", "")
	t.Setenv("TERM_PROGRAM", "TUIOS")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("GHOSTTY_BIN_DIR", "/Applications/Ghostty.app/Contents/MacOS")
	t.Setenv("GHOSTTY_RESOURCES_DIR", "/Applications/Ghostty.app/Contents/Resources/ghostty")
	if got := videoOutput(); got != "kitty" {
		t.Fatalf("videoOutput = %q, want kitty for Ghostty", got)
	}
}

// A plain xterm has no Kitty graphics: tct is the renderer that always paints.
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

// The override also reaches gpu, for a real window at native resolution.
func TestVideoOutputOverride(t *testing.T) {
	t.Setenv("GOLDER_BILI_VO", "gpu")
	if got := videoOutput(); got != "gpu" {
		t.Fatalf("videoOutput = %q, want the override gpu", got)
	}
}
