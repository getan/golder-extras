package xhscli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreatorPublishPageTargets(t *testing.T) {
	if got := creatorPublishURL(false); got != creatorImagePublishURL || !strings.Contains(got, "target=image") {
		t.Fatalf("image publish url = %q", got)
	}
	if got := creatorPublishURL(true); got != creatorVideoPublishURL || !strings.Contains(got, "target=video") {
		t.Fatalf("video publish url = %q", got)
	}
	if got := creatorFileInputSelector(false); got != `input[type="file"][accept*=".jpg"]` {
		t.Fatalf("image file selector = %q", got)
	}
	if got := creatorFileInputSelector(true); got != `input[type="file"][accept*=".mp4"]` {
		t.Fatalf("video file selector = %q", got)
	}
}

func TestParseCreatorPublishResponse(t *testing.T) {
	const publishURL = "https://edith.xiaohongshu.com/web_api/sns/v2/note"
	posted, ok, err := parseCreatorPublishResponse(publishURL,
		[]byte(`{"success":true,"code":0,"data":{"id":"note123"}}`))
	if err != nil || !ok || posted.ID != "note123" ||
		posted.URL != "https://www.xiaohongshu.com/explore/note123" {
		t.Fatalf("success response: posted=%+v ok=%v err=%v", posted, ok, err)
	}
	if _, ok, err := parseCreatorPublishResponse(publishURL,
		[]byte(`{"success":false,"code":-1,"msg":"risk control"}`)); err == nil || !ok {
		t.Fatalf("failure response must report the API error: ok=%v err=%v", ok, err)
	}
	if _, ok, err := parseCreatorPublishResponse(publishURL,
		[]byte(`{"success":true,"code":0,"data":{}}`)); err != nil || !ok {
		t.Fatalf("success response without id on publish endpoint: ok=%v err=%v", ok, err)
	}
}

func TestNormalizeCreatorText(t *testing.T) {
	if got := normalizeCreatorText("第一段\n\n第二段 \t"); got != "第一段第二段" {
		t.Fatalf("normalized = %q", got)
	}
}

func TestClassifyMediaMatchesCreatorFormats(t *testing.T) {
	dir := t.TempDir()
	webp := filepath.Join(dir, "cover.webp")
	gif := filepath.Join(dir, "anim.gif")
	if err := os.WriteFile(webp, []byte("webp"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gif, []byte("gif"), 0o600); err != nil {
		t.Fatal(err)
	}
	images, videos, err := classifyMedia([]string{webp})
	if err != nil || len(images) != 1 || len(videos) != 0 {
		t.Fatalf("webp: images=%v videos=%v err=%v", images, videos, err)
	}
	if _, _, err := classifyMedia([]string{gif}); err == nil {
		t.Fatal("creator page does not accept gif; it must be rejected before upload")
	}
}

func TestFindCreatorPublishButton(t *testing.T) {
	tree := creatorDOMNodeInfo{
		NodeName: "XHS-PUBLISH-BTN",
		ShadowRoots: []creatorDOMNodeInfo{{
			Children: []creatorDOMNodeInfo{
				{NodeName: "BUTTON", Attributes: []string{"class", "ce-btn white"}, BackendNodeID: 1},
				{NodeName: "BUTTON", Attributes: []string{"class", "ce-btn bg-red"}, BackendNodeID: 42},
			},
		}},
	}
	got, ok := findCreatorPublishButton(tree)
	if !ok || got != 42 {
		t.Fatalf("publish button backend id = %d ok=%v, want 42/true", got, ok)
	}
}
