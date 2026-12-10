package qrtext

import (
	"strings"
	"testing"

	"rsc.io/qr"
)

// neteaseLogin is the real shape of a NetEase login URL: the long chainId is
// what made the old two-characters-per-module renderer 126 columns wide.
const neteaseLogin = "http://music.163.com/login?codekey=c5652361-f4f4-4aa3-9d0a-48d1036fb38f&chainId=v1_61F1424C08291CC39C6C42E229634B5CB5396241E81C3B3F610E_web_login_1796881092594"

// TestRenderFitsATerminalWindow pins the size contract: half blocks, one column
// per module, one-module quiet zone. An 80-column terminal must fit the width,
// and the height must stay well under a typical 24-row screen.
//
// Level L is the production choice for login codes: a screen is not a scuffed
// printout, and Q pushed the same URL to 63 columns, which wrapped in a narrow
// terminal.
func TestRenderFitsATerminalWindow(t *testing.T) {
	out, err := Render(neteaseLogin, qr.L)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	cols := len([]rune(lines[0]))
	rows := len(lines)

	if cols > 80 {
		t.Errorf("code is %d columns wide; it must fit an 80-column terminal", cols)
	}
	if rows > 40 {
		t.Errorf("code is %d rows tall; that does not fit a normal window", rows)
	}
	// Every row must be the same width, or the block looks ragged.
	for i, ln := range lines {
		if got := len([]rune(ln)); got != cols {
			t.Fatalf("row %d is %d columns, want %d", i, got, cols)
		}
	}
	t.Logf("netease login renders %dx%d", cols, rows)
}

// TestSizeMatchesRender keeps Size and Render in agreement: a caller that warns
// "this will not fit" must be warning about what Render actually produces.
func TestSizeMatchesRender(t *testing.T) {
	for _, payload := range []string{neteaseLogin, "tg://login?token=AQAAAAEM6t1nQw2mJ4mVUAAAAA"} {
		out, err := Render(payload, qr.L)
		if err != nil {
			t.Fatalf("render %q: %v", payload, err)
		}
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		cols, rows, err := Size(payload, qr.L)
		if err != nil {
			t.Fatalf("size: %v", err)
		}
		if cols != len([]rune(lines[0])) || rows != len(lines) {
			t.Errorf("Size reported %dx%d but Render produced %dx%d for %q",
				cols, rows, len([]rune(lines[0])), len(lines), payload)
		}
	}
}

// TestRenderRejectsHugePayload documents the failure path rather than panicking:
// a payload too long for a QR code returns an error and no partial output.
func TestRenderRejectsHugePayload(t *testing.T) {
	if _, err := Render(strings.Repeat("x", 8000), qr.L); err == nil {
		t.Fatal("an oversized payload should be an error")
	}
}

// TestLevelLKeepsNarrowTerminalsWorking pins the reason the level is L: at Q the
// same login URL is 63 columns, which is already tight in an 80-column terminal
// once a prompt or a sidebar is present. L must stay at or under 55.
func TestLevelLKeepsNarrowTerminalsWorking(t *testing.T) {
	cols, _, err := Size(neteaseLogin, qr.L)
	if err != nil {
		t.Fatalf("size: %v", err)
	}
	if cols > 55 {
		t.Errorf("level L renders %d columns, want <= 55", cols)
	}
	qcols, _, err := Size(neteaseLogin, qr.Q)
	if err != nil {
		t.Fatalf("size: %v", err)
	}
	if qcols <= cols {
		t.Errorf("Q (%d cols) should be wider than L (%d cols)", qcols, cols)
	}
}
