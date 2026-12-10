package tgcli

import (
	"image"
	"strings"

	"rsc.io/qr"

	"github.com/gotd/td/telegram/auth/qrlogin"
)

// Token is one QR login token rendered for the terminal.
type Token struct {
	URL     string `json:"url"`
	ASCII   string `json:"ascii"`
	Expires string `json:"expires"`
}

func renderToken(t qrlogin.Token) Token {
	img, err := t.Image(qr.Q)
	if err != nil {
		return Token{URL: t.URL(), Expires: t.Expires().Format("15:04:05")}
	}
	return Token{URL: t.URL(), ASCII: renderQR(img), Expires: t.Expires().Format("15:04:05")}
}

const qrQuietZone = 2

// renderQR draws the code as half blocks: two module rows per terminal row, so
// it fits a normal window. The quiet zone is part of the scannable area.
func renderQR(img image.Image) string {
	b := img.Bounds()
	var sb strings.Builder
	for y := b.Min.Y - qrQuietZone; y < b.Max.Y+qrQuietZone; y += 2 {
		for x := b.Min.X - qrQuietZone; x < b.Max.X+qrQuietZone; x++ {
			top, bottom := darkAt(img, x, y), darkAt(img, x, y+1)
			switch {
			case top && bottom:
				sb.WriteString("█")
			case top:
				sb.WriteString("▀")
			case bottom:
				sb.WriteString("▄")
			default:
				sb.WriteByte(' ')
			}
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

func darkAt(img image.Image, x, y int) bool {
	b := img.Bounds()
	if x < b.Min.X || x >= b.Max.X || y < b.Min.Y || y >= b.Max.Y {
		return false
	}
	r, g, bl, a := img.At(x, y).RGBA()
	if a < 0x4000 {
		return false
	}
	return (299*r+587*g+114*bl)/1000 < 0x8000
}
