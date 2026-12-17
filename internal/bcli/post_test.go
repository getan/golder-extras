package bcli

import (
	"context"
	"strings"
	"testing"

	"github.com/getan/golder-extras/internal/bapi"
)

func TestPostActionRequiresConfirmation(t *testing.T) {
	ctx := context.Background()
	confirmer := NewConfirmer()
	called := 0
	post := func(_ context.Context, text string) (bapi.DynamicPost, error) {
		called++
		return bapi.DynamicPost{ID: 42, IDStr: "42", URL: "https://t.bilibili.com/42", Text: text}, nil
	}

	res, err := postAction(ctx, confirmer, post, "hello", "")
	if err != nil {
		t.Fatal(err)
	}
	ticket, ok := res.(Confirmation)
	if !ok || ticket.ID == "" || !strings.Contains(ticket.Summary, "hello") {
		t.Fatalf("res = %+v", res)
	}
	if called != 0 {
		t.Fatal("post must not run before approval")
	}
	if _, err := postAction(ctx, confirmer, post, "hello", ticket.ID); err == nil {
		t.Fatal("an unapproved ticket must not post")
	}
	if !confirmer.Approve(ticket.ID) {
		t.Fatal("approve failed")
	}
	if _, err := postAction(ctx, confirmer, post, "other", ticket.ID); err == nil ||
		!strings.Contains(err.Error(), "different post") {
		t.Fatalf("wrong text err = %v", err)
	}
	if called != 0 {
		t.Fatal("a mismatched ticket must not post")
	}

	res, err = postAction(ctx, confirmer, post, "hello world", "")
	if err != nil {
		t.Fatal(err)
	}
	ticket = res.(Confirmation)
	if !confirmer.Approve(ticket.ID) {
		t.Fatal("approve failed")
	}
	res, err = postAction(ctx, confirmer, post, "hello world", ticket.ID)
	if err != nil {
		t.Fatal(err)
	}
	if posted, ok := res.(bapi.DynamicPost); !ok || posted.ID != 42 || called != 1 {
		t.Fatalf("res=%+v called=%d", res, called)
	}
}
