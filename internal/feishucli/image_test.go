package feishucli

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func imageTinyPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 10, 5))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestKittyGraphicsSupported(t *testing.T) {
	t.Setenv("GOLDER_FEISHU_KITTY", "1")
	if !KittyGraphicsSupported() {
		t.Fatal("GOLDER_FEISHU_KITTY=1 should force Kitty support")
	}
	t.Setenv("GOLDER_FEISHU_KITTY", "0")
	if KittyGraphicsSupported() {
		t.Fatal("GOLDER_FEISHU_KITTY=0 should disable Kitty support")
	}
	t.Setenv("GOLDER_FEISHU_KITTY", "")
	for _, key := range []string{"GHOSTTY_BIN_DIR", "GHOSTTY_RESOURCES_DIR", "KITTY_WINDOW_ID"} {
		t.Setenv(key, "")
	}
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("TERM_PROGRAM", "ghostty")
	if !KittyGraphicsSupported() {
		t.Fatal("TERM_PROGRAM=ghostty should enable Kitty support")
	}
	t.Setenv("TERM_PROGRAM", "xterm")
	if KittyGraphicsSupported() {
		t.Fatal("plain xterm should not be detected as Kitty-capable")
	}
}

func TestWriteKittyPNGChunks(t *testing.T) {
	data := bytes.Repeat([]byte("x"), 10000)
	var buf bytes.Buffer
	if err := WriteKittyPNG(&buf, data, 12, 6); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "\x1b_Ga=T,f=100,q=2,i=1,c=12,r=6,m=1;") {
		t.Fatalf("missing first Kitty control sequence: %q", out[:min(len(out), 120)])
	}
	if !strings.Contains(out, "\x1b_Gm=1;") || !strings.Contains(out, "\x1b_Gm=0;") {
		t.Fatalf("Kitty payload was not chunked: %q", out)
	}
	if !strings.HasSuffix(out, "\x1b\\") {
		t.Fatal("Kitty sequence does not end with ST")
	}
}

func TestPreviewImageFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tiny.png")
	if err := os.WriteFile(path, imageTinyPNG(t), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOLDER_FEISHU_KITTY", "1")
	var buf bytes.Buffer
	if err := PreviewImageFile(path, nil, &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"\x1b[?1049h", "\x1b_Ga=T,f=100,q=2,i=1", "图片 10x5", "\x1b[?1049l"} {
		if !strings.Contains(out, want) {
			t.Errorf("preview output missing %q", want)
		}
	}
	t.Setenv("GOLDER_FEISHU_KITTY", "0")
	if err := PreviewImageFile(path, nil, &buf); err == nil {
		t.Fatal("unsupported terminal should return an error")
	}
}

func TestTUIViewImagePlaceholders(t *testing.T) {
	m := newTUI(context.Background(), State{})
	m.width, m.height = 100, 20
	url1 := "blob:https://feishu.cn/image-1"
	url2 := "https://cdn.example/image-2.png"
	_, _ = m.Update(tuiMessagesMsg{res: MessagesResult{
		Chat:      "产品群",
		ChatIndex: 0,
		Messages: []Message{
			{Index: 0, Sender: "张三", Text: "看截图"},
			{Index: 1, Sender: "我", Self: true, Images: []string{url1}},
			{Index: 2, Sender: "李四", Text: "两张图", Images: []string{url1, url2}},
		},
	}})
	if m.imageCursor != 2 {
		t.Fatalf("imageCursor = %d, want latest image 2", m.imageCursor)
	}
	view := m.View()
	for _, want := range []string{"[图片]", "[图片 1/2]", "[图片 2/2]", "[显示]", "图 3/3"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, url1) || strings.Contains(view, url2) {
		t.Errorf("view must show placeholders, not raw image URLs:\n%s", view)
	}
	_, hits := m.messageLinesWithImages(m.messageContentWidth(74))
	if len(hits) != 3 {
		t.Fatalf("image line hits = %d, want 3", len(hits))
	}
}

func TestTUIImageButtonAndKeyboardPreview(t *testing.T) {
	dir := t.TempDir()
	m := newTUI(context.Background(), State{Dir: dir})
	m.width, m.height = 100, 20
	url := "blob:https://feishu.cn/button-image"
	_, _ = m.Update(tuiMessagesMsg{res: MessagesResult{
		Chat:      "产品群",
		ChatIndex: 0,
		Messages:  []Message{{Index: 0, Sender: "张三", Text: "截图", Images: []string{url}}},
	}})
	path := filepath.Join(dir, "cached.png")
	if err := os.WriteFile(path, imageTinyPNG(t), 0o600); err != nil {
		t.Fatal(err)
	}
	m.imagePaths[url] = path
	var previewed string
	m.preview = func(p string) tea.Cmd {
		previewed = p
		return nil
	}

	_, contentH, _, leftW, rightW := m.layoutMetrics()
	lines, hits := m.allMessageLinesWithImages(rightW)
	start, _, _ := m.messageWindow(len(lines), contentH)
	var hit tuiImageLine
	found := false
	row := -1
	for li, h := range hits {
		if h.Ref.URL == url {
			hit, found = h, true
			row = li - start
			break
		}
	}
	if !found || row < 0 || row >= contentH {
		t.Fatalf("image button not visible: found=%v row=%d contentH=%d", found, row, contentH)
	}
	clickX := leftW + 1 + hit.ButtonCol + 1
	clickY := 2 + row
	_, cmd := m.mouse(tea.MouseEvent{
		Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: clickX, Y: clickY,
	})
	if cmd != nil {
		t.Fatal("cached preview should return the injected preview command, not a loader")
	}
	if previewed != path {
		t.Fatalf("mouse click previewed %q, want %q", previewed, path)
	}
	previewed = ""
	_, _ = m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'o'}})
	if previewed != path {
		t.Fatalf("o previewed %q, want %q", previewed, path)
	}
	_, _ = m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'['}})
	if m.imageCursor != 0 {
		t.Fatalf("imageCursor after [ = %d, want 0", m.imageCursor)
	}
}

func TestTUIImageMsgCachesPNGAndPreviews(t *testing.T) {
	dir := t.TempDir()
	m := newTUI(context.Background(), State{Dir: dir})
	url := "blob:https://feishu.cn/load-image"
	var previewed string
	m.preview = func(p string) tea.Cmd {
		previewed = p
		return nil
	}
	pngData := imageTinyPNG(t)
	_, _ = m.Update(tuiImageMsg{
		url: url,
		res: ImageResult{
			MimeType: "image/png",
			Data:     base64.StdEncoding.EncodeToString(pngData),
			Width:    10,
			Height:   5,
		},
	})
	if previewed == "" {
		t.Fatal("image message did not launch preview")
	}
	got, err := os.ReadFile(previewed)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, pngData) {
		t.Fatal("cached PNG does not match fetched image")
	}
	if m.imagePaths[url] != previewed {
		t.Fatalf("imagePaths[%q] = %q, want %q", url, m.imagePaths[url], previewed)
	}
	if m.imageLoading {
		t.Fatal("imageLoading should be cleared")
	}
}

func TestFetchImageJSUsesLoggedInFetchAndPNG(t *testing.T) {
	expr := fetchImageJS("blob:https://feishu.cn/a")
	for _, want := range []string{"credentials: 'include'", "createImageBitmap", "toDataURL('image/png')", "1600"} {
		if !strings.Contains(expr, want) {
			t.Errorf("fetchImageJS missing %q", want)
		}
	}
}
