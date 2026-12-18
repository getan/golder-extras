package xcli

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestXPrepareWithoutProfileDoesNotStartBrowser(t *testing.T) {
	dir := t.TempDir()
	svc := NewService(State{Dir: dir}, nil)
	st, err := svc.Prepare(context.Background())
	if err != nil {
		t.Fatalf("Prepare without profile: %v", err)
	}
	if st.Browser || st.LoggedIn {
		t.Fatalf("Prepare without profile = %+v, want browser/logged_in false", st)
	}
	if st.Message == "" {
		t.Fatal("Prepare without profile must explain how to log in")
	}
	if _, err := os.Stat(filepath.Join(dir, "chrome-profile")); err == nil {
		t.Fatal("Prepare without profile must not create chrome-profile")
	}
}
