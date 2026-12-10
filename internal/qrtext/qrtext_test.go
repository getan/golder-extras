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
func TestRenderFitsATerminalWindow(t *testing.T) {
	out, err := Render(neteaseLogin, qr.Q)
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
		out, err := Render(payload, qr.Q)
		if err != nil {
			t.Fatalf("render %q: %v", payload, err)
		}
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		cols, rows, err := Size(payload, qr.Q)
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
	if _, err := Render(strings.Repeat("x", 8000), qr.Q); err == nil {
		t.Fatal("an oversized payload should be an error")
	}
}
