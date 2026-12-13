package xqapi

import (
	"strings"
	"testing"
)

// TestCleanPostText pins what the full-text reader needs: Xueqiu stores HTML
// fragments, and a terminal must see paragraphs, not tags or entities.
func TestCleanPostText(t *testing.T) {
	in := "第一段<br/>第二段<br />第三段&amp;更多<p>结束</p>"
	got := CleanPostText(in)
	for _, bad := range []string{"<br", "&amp;", "<p>", "</p>"} {
		if strings.Contains(got, bad) {
			t.Fatalf("CleanPostText left %q in %q", bad, got)
		}
	}
	if !strings.Contains(got, "第一段\n第二段\n第三段&更多") {
		t.Fatalf("paragraphs were not preserved: %q", got)
	}
	if !strings.HasSuffix(got, "结束") {
		t.Fatalf("text was truncated: %q", got)
	}
}
