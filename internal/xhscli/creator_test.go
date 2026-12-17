package xhscli

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSignCreator(t *testing.T) {
	now := time.UnixMilli(1700000000000)
	api := "/web_api/sns/v2/note"
	body := []byte(`{"a":1}`)
	a1 := "test-a1"
	xs, xt, err := signCreator(api, body, a1, now)
	if err != nil {
		t.Fatal(err)
	}
	if xt != "1700000000000" {
		t.Fatalf("xt = %q", xt)
	}
	if !strings.HasPrefix(xs, "XYW_") {
		t.Fatalf("xs = %q, want XYW_ prefix", xs)
	}
	envBytes, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(xs, "XYW_"))
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		SignSvn     string `json:"signSvn"`
		SignType    string `json:"signType"`
		AppID       string `json:"appId"`
		SignVersion string `json:"signVersion"`
		Payload     string `json:"payload"`
	}
	if err := json.Unmarshal(envBytes, &env); err != nil {
		t.Fatal(err)
	}
	if env.SignSvn != "56" || env.SignType != "x2" || env.AppID != "ugc" || env.SignVersion != "1" {
		t.Fatalf("envelope = %+v", env)
	}
	enc, err := hex.DecodeString(env.Payload)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher([]byte(creatorAESKey))
	if err != nil {
		t.Fatal(err)
	}
	if len(enc)%aes.BlockSize != 0 {
		t.Fatalf("payload length %d is not a multiple of the AES block size", len(enc))
	}
	dec := make([]byte, len(enc))
	cipher.NewCBCDecrypter(block, []byte(creatorAESIV)).CryptBlocks(dec, enc)
	pad := int(dec[len(dec)-1])
	if pad <= 0 || pad > aes.BlockSize {
		t.Fatalf("bad padding byte %d", pad)
	}
	plain, err := base64.StdEncoding.DecodeString(string(dec[:len(dec)-pad]))
	if err != nil {
		t.Fatal(err)
	}
	sum := md5.Sum([]byte("url=" + api + string(body)))
	want := fmt.Sprintf("x1=%s;x2=%s;x3=%s;x4=1700000000000;",
		hex.EncodeToString(sum[:]), creatorX2, a1)
	if string(plain) != want {
		t.Fatalf("plaintext = %q, want %q", plain, want)
	}
}

func TestSignCreatorGetHasNoBody(t *testing.T) {
	api := "/api/media/v1/upload/web/permit?biz_name=spectrum&scene=image&file_count=1&version=1&source=web"
	xs1, xt1, err := signCreator(api, nil, "a1", time.UnixMilli(1700000000000))
	if err != nil {
		t.Fatal(err)
	}
	xs2, xt2, err := signCreator(api, nil, "a1", time.UnixMilli(1700000000000))
	if err != nil {
		t.Fatal(err)
	}
	if xs1 != xs2 || xt1 != xt2 {
		t.Fatal("signature for identical inputs and timestamps must be deterministic")
	}
	// The GET signature must differ from one that includes a body.
	xs3, _, _ := signCreator(api, []byte(`{}`), "a1", time.UnixMilli(1700000000000))
	if xs1 == xs3 {
		t.Fatal("GET signature must not include an empty body")
	}
}

func TestClassifyMedia(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "a.jpg")
	img2 := filepath.Join(dir, "b.png")
	vid := filepath.Join(dir, "c.mp4")
	bad := filepath.Join(dir, "d.txt")
	for _, p := range []string{img, img2, vid, bad} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if images, videos, err := classifyMedia([]string{img, img2}); err != nil ||
		len(images) != 2 || len(videos) != 0 {
		t.Fatalf("images: images=%v videos=%v err=%v", images, videos, err)
	}
	if images, videos, err := classifyMedia([]string{vid}); err != nil ||
		len(images) != 0 || len(videos) != 1 {
		t.Fatalf("video: images=%v videos=%v err=%v", images, videos, err)
	}
	if _, _, err := classifyMedia([]string{img, vid}); err == nil {
		t.Fatal("mixing images and video must be rejected")
	}
	if _, _, err := classifyMedia([]string{vid, vid}); err == nil {
		t.Fatal("more than one video must be rejected")
	}
	if _, _, err := classifyMedia([]string{bad}); err == nil {
		t.Fatal("unsupported extension must be rejected")
	}
	if _, _, err := classifyMedia(nil); err == nil {
		t.Fatal("empty media must be rejected")
	}
	many := make([]string, 19)
	for i := range many {
		many[i] = img
	}
	if _, _, err := classifyMedia(many); err == nil {
		t.Fatal("more than 18 images must be rejected")
	}
}

func TestBuildImageNotePayload(t *testing.T) {
	images := []uploadedImage{
		{FileID: "spectrum/abc", Width: 100, Height: 200, Size: 2048, MimeType: "image/png"},
	}
	payload, err := buildImageNotePayload("标题", "正文", images)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	common, _ := decoded["common"].(map[string]any)
	if common["type"] != "normal" || common["title"] != "标题" || common["desc"] != "正文" {
		t.Fatalf("common = %v", common)
	}
	if _, exists := common["post_loc"]; exists {
		t.Fatal("post_loc must be omitted when empty (server rejects {})")
	}
	info, _ := decoded["image_info"].(map[string]any)
	list, _ := info["images"].([]any)
	if len(list) != 1 {
		t.Fatalf("images = %v", info)
	}
	first, _ := list[0].(map[string]any)
	if first["file_id"] != "spectrum/abc" || first["width"] != float64(100) || first["height"] != float64(200) {
		t.Fatalf("image = %v", first)
	}
	if decoded["video_info"] != nil {
		t.Fatalf("video_info = %v, want null", decoded["video_info"])
	}
	if !bytes.Contains(payload, []byte(`"file_id":"spectrum/abc"`)) {
		t.Fatalf("payload = %s", payload)
	}
}

func TestSpectrumID(t *testing.T) {
	cases := map[string]string{
		"spectrum/abc":        "spectrum/abc",
		"/spectrum/abc":       "spectrum/abc",
		"abc":                 "spectrum/abc",
		"prefix/spectrum/abc": "spectrum/abc",
	}
	for in, want := range cases {
		if got := spectrumID(in); got != want {
			t.Errorf("spectrumID(%q) = %q, want %q", in, got, want)
		}
	}
}
