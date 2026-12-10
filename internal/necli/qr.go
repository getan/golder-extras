package necli

import (
	"fmt"
	"io"

	"rsc.io/qr"
)

// printQR draws the login URL as a scannable code. It is best effort: the URL
// is printed by the caller as well, so a terminal that cannot show the code
// still has a usable path.
func printQR(out io.Writer, payload string) error {
	code, err := qr.Encode(payload, qr.Q)
	if err != nil {
		return nil
	}
	size := code.Size
	const quiet = 2
	for y := -quiet; y < size+quiet; y++ {
		for x := -quiet; x < size+quiet; x++ {
			dark := x >= 0 && y >= 0 && x < size && y < size && code.Black(x, y)
			if dark {
				fmt.Fprint(out, "██")
			} else {
				fmt.Fprint(out, "  ")
			}
		}
		fmt.Fprintln(out)
	}
	return nil
}
