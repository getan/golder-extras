package xqapi

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestEmbeddedStatusBalancesBraces is the reason this is a scanner and not a
// regexp: post text routinely contains braces and escaped quotes, and a
// non-greedy match would stop at the first "}".
func TestEmbeddedStatusBalancesBraces(t *testing.T) {
	page := `<html><script>window.SNOWMAN_STATUS = {"id":42,"text":"a } b { c \" quoted","user":{"id":7}};</script></html>`
	raw, err := embeddedStatus(page)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		ID   int64  `json:"id"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("extracted JSON does not parse: %v\n%s", err, raw)
	}
	if got.ID != 42 || !strings.Contains(got.Text, "a } b { c") {
		t.Fatalf("decoded %+v", got)
	}
}

func TestEmbeddedStatusMissing(t *testing.T) {
	if _, err := embeddedStatus("<html>no status here</html>"); err == nil {
		t.Fatal("a page without SNOWMAN_STATUS should fail")
	}
	if _, err := embeddedStatus(`SNOWMAN_STATUS = {"id":1`); err == nil {
		t.Fatal("an unterminated object should fail")
	}
}
