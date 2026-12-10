package tgcli

import (
	"rsc.io/qr"

	"github.com/getan/golder-extras/internal/qrtext"

	"github.com/gotd/td/telegram/auth/qrlogin"
)

// Token is one QR login token rendered for the terminal.
type Token struct {
	URL     string `json:"url"`
	ASCII   string `json:"ascii"`
	Expires string `json:"expires"`
}

// renderToken encodes the login URL with the shared renderer. Drawing it here
// keeps both programs on one implementation and one size: half blocks, one
// column per module, so the code stays inside a normal terminal window instead
// of pushing the prompt off screen.
func renderToken(t qrlogin.Token) Token {
	tok := Token{URL: t.URL(), Expires: t.Expires().Format("15:04:05")}
	// Level L keeps the code narrow; a terminal is not a damaged printout, so the
	// extra redundancy of Q/M buys nothing here and costs columns.
	if ascii, err := qrtext.Render(t.URL(), qr.L); err == nil {
		tok.ASCII = ascii
	}
	return tok
}
