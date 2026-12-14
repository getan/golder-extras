package bcli

import "testing"

// A terminal that advertises Kitty graphics is not proof that it paints them.
// This stack (Ghostty under TUIOS) answers the capability query with OK and
// renders nothing, so auto-detection produced a black pane with sound. The
// default must stay with the renderer that always paints.
func TestVideoOutputDefaultsToTCT(t *testing.T) {
	t.Setenv("GOLDER_BILI_VO", "")
	t.Setenv("TERM_PROGRAM", "TUIOS")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("GHOSTTY_BIN_DIR", "/Applications/Ghostty.app/Contents/MacOS")
	t.Setenv("GHOSTTY_RESOURCES_DIR", "/Applications/Ghostty.app/Contents/Resources/ghostty")
	if got := videoOutput(); got != "tct" {
		t.Fatalf("videoOutput = %q, want tct: a kitty reply does not mean pixels appear", got)
	}
}

// kitty remains reachable, but only when a person asks for it by name.
func TestVideoOutputKittyOnRequest(t *testing.T) {
	t.Setenv("GOLDER_BILI_VO", "kitty")
	if got := videoOutput(); got != "kitty" {
		t.Fatalf("videoOutput = %q, want the explicit kitty request", got)
	}
}

// The override also reaches gpu, for a real window at native resolution.
func TestVideoOutputOverride(t *testing.T) {
	t.Setenv("GOLDER_BILI_VO", "gpu")
	if got := videoOutput(); got != "gpu" {
		t.Fatalf("videoOutput = %q, want the override gpu", got)
	}
}
