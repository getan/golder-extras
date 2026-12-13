package wbapi

import "testing"

// TestCleanText pins what the reader needs: weibo stores HTML fragments, so a
// terminal must see paragraphs, not tags, and links as their label only.
func TestCleanText(t *testing.T) {
	in := `<a href="http://t.cn/x">链接</a><br/>第二段&amp;更多<p>结束</p>`
	got := CleanText(in)
	for _, bad := range []string{"<a", "<br", "&amp;", "<p>", "href"} {
		if contains(got, bad) {
			t.Fatalf("CleanText left %q in %q", bad, got)
		}
	}
	if !contains(got, "链接\n第二段&更多") {
		t.Fatalf("paragraphs were not preserved: %q", got)
	}
}

func TestStatusFromPrefersRawText(t *testing.T) {
	var w wireStatus
	w.IDStr = "5375597047974196"
	w.Text = `<a href="x">短</a>`
	w.TextRaw = "完整正文"
	w.User.ScreenName = "测试"
	s := statusFrom(w)
	if s.ID != 5375597047974196 {
		t.Fatalf("id = %d", s.ID)
	}
	if s.Text != "完整正文" {
		t.Fatalf("text = %q", s.Text)
	}
	if s.UserName != "测试" {
		t.Fatalf("user = %q", s.UserName)
	}
}

func TestFormatAgo(t *testing.T) {
	if got := FormatAgo("not a date"); got != "not a date" {
		t.Fatalf("unparseable date = %q", got)
	}
	// A fixed date in the past must not be reported as "刚刚".
	if got := FormatAgo("Mon Jan 02 15:04:05 +0800 2020"); got == "刚刚" {
		t.Fatalf("old date = %q", got)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
