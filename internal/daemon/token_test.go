package daemon

import (
	"os"
	"testing"
	"time"
)

func TestEnsureTokenWaitsForConcurrentWriter(t *testing.T) {
	st, err := Open(t.TempDir(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(st.Token, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		time.Sleep(100 * time.Millisecond)
		_, err := f.WriteString("concurrent-token")
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		done <- err
	}()

	token, err := EnsureToken(st)
	if err != nil {
		t.Fatalf("EnsureToken failed while a concurrent writer was filling the token: %v", err)
	}
	if token != "concurrent-token" {
		t.Fatalf("token = %q, want concurrent-token", token)
	}
	if err := <-done; err != nil {
		t.Fatalf("concurrent writer failed: %v", err)
	}
}
