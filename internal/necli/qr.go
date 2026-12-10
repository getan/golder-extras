package necli

import (
	"io"

	"rsc.io/qr"

	"github.com/getan/golder-extras/internal/qrtext"
)

// printQR draws the login URL as a scannable code. It is best effort: the URL is
// printed by the caller as well, so a terminal that cannot show the code still
// has a usable path.
//
// The size lives in the shared renderer, not here. A NetEase login URL carries a
// long chainId, and drawing each module as two characters made the code 126
// columns wide — wider than the terminal it was printed into.
func printQR(out io.Writer, payload string) error {
	_ = qrtext.Write(out, payload, qr.Q)
	return nil
}
