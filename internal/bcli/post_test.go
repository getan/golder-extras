package bcli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/getan/golder-extras/internal/bapi"
)

func TestPostActionRequiresConfirmation(t *testing.T) {
	ctx := context.Background()
	confirmer := NewConfirmer()
	called := 0
	post := func(_ context.Context, text string, _ []string) (bapi.DynamicPost, error) {
		called++
		return bapi.DynamicPost{ID: 42, IDStr: "42", URL: "https://t.bilibili.com/42", Text: text}, nil
	}

	res, err := postAction(ctx, confirmer, post, "hello", nil, "")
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
	if _, err := postAction(ctx, confirmer, post, "hello", nil, ticket.ID); err == nil {
		t.Fatal("an unapproved ticket must not post")
	}
	if !confirmer.Approve(ticket.ID) {
		t.Fatal("approve failed")
	}
	if _, err := postAction(ctx, confirmer, post, "other", nil, ticket.ID); err == nil ||
		!strings.Contains(err.Error(), "different post") {
		t.Fatalf("wrong text err = %v", err)
	}
	if called != 0 {
		t.Fatal("a mismatched ticket must not post")
	}

	res, err = postAction(ctx, confirmer, post, "hello world", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	ticket = res.(Confirmation)
	if !confirmer.Approve(ticket.ID) {
		t.Fatal("approve failed")
	}
	res, err = postAction(ctx, confirmer, post, "hello world", nil, ticket.ID)
	if err != nil {
		t.Fatal(err)
	}
	if posted, ok := res.(bapi.DynamicPost); !ok || posted.ID != 42 || called != 1 {
		t.Fatalf("res=%+v called=%d", res, called)
	}
}

func TestPostActionBindsMedia(t *testing.T) {
	ctx := context.Background()
	confirmer := NewConfirmer()
	imagePath := filepath.Join(t.TempDir(), "cat.jpg")
	if err := os.WriteFile(imagePath, []byte("fake jpg"), 0o600); err != nil {
		t.Fatal(err)
	}
	post := func(_ context.Context, text string, media []string) (bapi.DynamicPost, error) {
		return bapi.DynamicPost{ID: 9, IDStr: "9", URL: "https://t.bilibili.com/9", Text: text}, nil
	}
	res, err := postAction(ctx, confirmer, post, "caption", []string{imagePath}, "")
	if err != nil {
		t.Fatal(err)
	}
	ticket, ok := res.(Confirmation)
	if !ok || !strings.Contains(ticket.Summary, "cat.jpg") {
		t.Fatalf("ticket = %+v", res)
	}
	if !confirmer.Approve(ticket.ID) {
		t.Fatal("approve failed")
	}
	if _, err := postAction(ctx, confirmer, post, "caption", nil, ticket.ID); err == nil ||
		!strings.Contains(err.Error(), "different post") {
		t.Fatalf("missing media with approved ticket: %v", err)
	}
}
