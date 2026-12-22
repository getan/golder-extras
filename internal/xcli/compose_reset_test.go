package xcli

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestResetStaleComposeLeavesComposePage(t *testing.T) {
	var navigated string
	eval := func(context.Context, string) (json.RawMessage, error) { return json.RawMessage(`true`), nil }
	navigate := func(_ context.Context, url string) error {
		navigated = url
		return nil
	}
	if err := resetStaleComposeWith(context.Background(), eval, navigate); err != nil {
		t.Fatal(err)
	}
	if navigated != homeURL {
		t.Fatalf("navigated = %q, want %q", navigated, homeURL)
	}
}

func TestResetStaleComposeIgnoresCleanPageAndEvalError(t *testing.T) {
	navigate := func(context.Context, string) error {
		t.Fatal("clean page must not navigate")
		return nil
	}
	clean := func(context.Context, string) (json.RawMessage, error) { return json.RawMessage(`false`), nil }
	if err := resetStaleComposeWith(context.Background(), clean, navigate); err != nil {
		t.Fatal(err)
	}
	evalErr := func(context.Context, string) (json.RawMessage, error) {
		return nil, errors.New("page not ready")
	}
	if err := resetStaleComposeWith(context.Background(), evalErr, navigate); err != nil {
		t.Fatal(err)
	}
}

func TestResetStaleComposeReportsNavigateFailure(t *testing.T) {
	eval := func(context.Context, string) (json.RawMessage, error) { return json.RawMessage(`true`), nil }
	navigate := func(context.Context, string) error { return errors.New("boom") }
	err := resetStaleComposeWith(context.Background(), eval, navigate)
	if err == nil || !strings.Contains(err.Error(), "reset X compose page") {
		t.Fatalf("err = %v, want reset X compose page context", err)
	}
}
