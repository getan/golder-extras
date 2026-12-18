package feishucli

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/png"
	"io"
	"math"
	"os"
	"strings"

	"golang.org/x/term"
)

const kittyPreviewImageID = 1

// KittyGraphicsSupported reports whether the terminal paints direct Kitty
// graphics transmissions. Ghostty underneath TUIOS sets GHOSTTY_*; checking it
// first matches the bilibili renderer (TERM_PROGRAM reports TUIOS there).
func KittyGraphicsSupported() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("GOLDER_FEISHU_KITTY"))) {
	case "0", "false", "no", "off":
		return false
	case "1", "true", "yes", "on":
		return true
	}
	if os.Getenv("GHOSTTY_BIN_DIR") != "" || os.Getenv("GHOSTTY_RESOURCES_DIR") != "" || os.Getenv("KITTY_WINDOW_ID") != "" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("TERM_PROGRAM"))) {
	case "ghostty", "kitty", "wezterm":
		return true
	}
	termName := strings.ToLower(os.Getenv("TERM"))
	for _, name := range []string{"kitty", "ghostty", "wezterm"} {
		if strings.Contains(termName, name) {
			return true
		}
	}
	return false
}

// WriteKittyPNG transmits a PNG image using the Kitty graphics protocol. Direct
// base64 transmission is used because the Ghostty+TUIOS stack cannot read
// kitty's shared-memory path.
func WriteKittyPNG(out io.Writer, pngData []byte, cols, rows int) error {
	const chunk = 4096
	enc := base64.StdEncoding.EncodeToString(pngData)
	ctrl := fmt.Sprintf("a=T,f=100,q=2,i=%d", kittyPreviewImageID)
	if cols > 0 {
		ctrl += fmt.Sprintf(",c=%d", cols)
	}
	if rows > 0 {
		ctrl += fmt.Sprintf(",r=%d", rows)
	}
	var b bytes.Buffer
	for first := true; len(enc) > 0; first = false {
		n := min(chunk, len(enc))
		m := 0
		if n < len(enc) {
			m = 1
		}
		if first {
			fmt.Fprintf(&b, "\x1b_G%s,m=%d;%s\x1b\\", ctrl, m, enc[:n])
		} else {
			fmt.Fprintf(&b, "\x1b_Gm=%d;%s\x1b\\", m, enc[:n])
		}
		enc = enc[n:]
	}
	_, err := out.Write(b.Bytes())
	return err
}

// PreviewImageFile draws one PNG in the terminal with Kitty graphics and waits
// for a key. The TUI runs it via tea.ExecProcess so this process owns the
// terminal while the image is visible.
func PreviewImageFile(path string, in *os.File, out io.Writer) error {
	if !KittyGraphicsSupported() {
		return fmt.Errorf("当前终端不支持 Kitty 图形协议（可设置 GOLDER_FEISHU_KITTY=1 强制尝试）")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(data) < 8 || !bytes.Equal(data[:8], []byte("\x89PNG\r\n\x1a\n")) {
		return fmt.Errorf("preview file is not PNG")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("decode preview PNG: %w", err)
	}
	cols, rows := 80, 24
	if f, ok := out.(*os.File); ok {
		if c, r, err := term.GetSize(int(f.Fd())); err == nil && c > 0 && r > 0 {
			cols, rows = c, r
		}
	}
	const margin = 2
	maxCols := maxInt(cols-2*margin, 4)
	maxRows := maxInt(rows-4, 3)
	aspect := float64(cfg.Width) / float64(maxInt(cfg.Height, 1))
	imgCols := maxCols
	imgRows := int(math.Round(float64(imgCols) / (2 * aspect)))
	if imgRows > maxRows {
		imgRows = maxRows
		imgCols = int(math.Round(float64(imgRows) * 2 * aspect))
	}
	if imgCols < 1 {
		imgCols = 1
	}
	if imgRows < 1 {
		imgRows = 1
	}
	padX := maxInt((cols-imgCols)/2, 0)
	padY := maxInt((rows-2-imgRows)/2, 0)

	var b bytes.Buffer
	b.WriteString("\x1b[?1049h\x1b[?25l\x1b[2J\x1b[H")
	fmt.Fprintf(&b, "\x1b[%d;%dH", padY+1, padX+1)
	if err := WriteKittyPNG(&b, data, imgCols, imgRows); err != nil {
		return err
	}
	fmt.Fprintf(&b, "\x1b[%d;1H\x1b[2m图片 %dx%d · 按任意键返回…\x1b[0m", maxInt(rows-1, 1), cfg.Width, cfg.Height)
	if _, err := out.Write(b.Bytes()); err != nil {
		return err
	}

	if in != nil {
		fd := int(in.Fd())
		if term.IsTerminal(fd) {
			if old, err := term.MakeRaw(fd); err == nil {
				var one [1]byte
				_, _ = in.Read(one[:])
				_ = term.Restore(fd, old)
			}
		}
	}
	_, err = io.WriteString(out, "\x1b_Ga=d,d=a,q=2\x1b\\\x1b[2J\x1b[H\x1b[?25h\x1b[?1049l")
	return err
}
