package tgcli

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"strings"
)

// inline protocol support. The terminal is asked, not guessed: an unsupported
// escape is garbage on screen, so each branch is gated on the environment
// variable the terminal itself sets.
type inlineProtocol int

const (
	inlineNone inlineProtocol = iota
	inlineKitty
	inlineIterm2
	inlineSixel
)

func detectInline() inlineProtocol {
	switch {
	case os.Getenv("KITTY_WINDOW_ID") != "" || os.Getenv("TERM_PROGRAM") == "ghostty":
		return inlineKitty
	case os.Getenv("TERM_PROGRAM") == "iTerm.app" || os.Getenv("LC_TERMINAL") == "iTerm2":
		return inlineIterm2
	case strings.Contains(os.Getenv("TERM"), "sixel") || os.Getenv("GOLDER_SIXEL") == "1":
		return inlineSixel
	}
	return inlineNone
}

// showInline prints a photo into the terminal when the terminal supports it. It
// reports false so the caller can print the path instead.
func showInline(out io.Writer, path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	if len(data) > 8<<20 {
		return false
	}
	switch detectInline() {
	case inlineKitty:
		return printKitty(out, data)
	case inlineIterm2:
		return printIterm2(out, data)
	case inlineSixel:
		// Sixel needs a decoder; without one, fall back to the path.
		return false
	}
	return false
}

// printKitty uses the kitty graphics protocol with a direct (base64) payload,
// chunked and transmitted only within one write to avoid a torn image.
func printKitty(out io.Writer, img []byte) bool {
	const chunk = 4096
	enc := base64.StdEncoding.EncodeToString(img)
	var b bytes.Buffer
	for first := true; len(enc) > 0; first = false {
		n := min(chunk, len(enc))
		if first {
			fmt.Fprintf(&b, "\x1b_Ga=T,f=100,m=%d;%s\x1b\\", more(n < len(enc)), enc[:n])
		} else {
			fmt.Fprintf(&b, "\x1b_Gm=%d;%s\x1b\\", more(n < len(enc)), enc[:n])
		}
		enc = enc[n:]
	}
	b.WriteString("\n")
	_, err := out.Write(b.Bytes())
	return err == nil
}

func more(hasMore bool) int {
	if hasMore {
		return 1
	}
	return 0
}

// printIterm2 uses the OSC 1337 inline-image extension.
func printIterm2(out io.Writer, img []byte) bool {
	enc := base64.StdEncoding.EncodeToString(img)
	_, err := fmt.Fprintf(out, "\x1b]1337;File=inline=1;size=%d;preserveAspectRatio=1:%s\a\n", len(img), enc)
	return err == nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
