// Package qrtext renders a QR code for a terminal.
//
// Both programs show a login code, and both had their own renderer: one drew each
// module as two characters ("██"), which doubles the width, and both used a
// multi-module quiet zone. A NetEase login URL is long enough that the result was
// 126 columns wide — wider than most terminal windows and awkward to scan.
//
// The rendering here is half blocks: two module rows per text row, one terminal
// column per module. That is the smallest form that still scans from a normal
// terminal, and it keeps the code inside a default 80-column window.
package qrtext

import (
	"fmt"
	"io"
	"strings"

	"rsc.io/qr"
)

// quietZone is the light border around the code, in modules. The spec asks for
// four, but a terminal already surrounds the block with blank rows and columns,
// and one module is enough for a scanner to find the edges; four would nearly
// double the width for no practical gain.
const quietZone = 1

// Render draws payload as a QR code at the given error-correction level.
func Render(payload string, level qr.Level) (string, error) {
	code, err := qr.Encode(payload, level)
	if err != nil {
		return "", err
	}
	return renderCode(code), nil
}

// Write renders payload to w, followed by a newline.
func Write(w io.Writer, payload string, level qr.Level) error {
	s, err := Render(payload, level)
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, s)
	return err
}

// renderCode turns the module grid into half blocks: two module rows share one
// text row, so the result is half as tall as the module count and exactly as
// wide.
func renderCode(code *qr.Code) string {
	size := code.Size
	dark := func(x, y int) bool {
		if x < 0 || y < 0 || x >= size || y >= size {
			return false
		}
		return code.Black(x, y)
	}
	var b strings.Builder
	b.Grow((size + 2*quietZone + 1) * (size/2 + quietZone + 1))
	for y := -quietZone; y < size+quietZone; y += 2 {
		for x := -quietZone; x < size+quietZone; x++ {
			switch top, bottom := dark(x, y), dark(x, y+1); {
			case top && bottom:
				b.WriteString("█")
			case top:
				b.WriteString("▀")
			case bottom:
				b.WriteString("▄")
			default:
				b.WriteByte(' ')
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// Size reports the text width and height a payload would occupy, so a caller can
// warn instead of printing a code wider than the window.
func Size(payload string, level qr.Level) (cols, rows int, err error) {
	code, err := qr.Encode(payload, level)
	if err != nil {
		return 0, 0, err
	}
	return code.Size + 2*quietZone, (code.Size + 2*quietZone + 1) / 2, nil
}

// String is a small debugging aid used by the tests.
func String(code *qr.Code) string { return renderCode(code) }

var _ = fmt.Sprintf
