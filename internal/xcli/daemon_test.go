package xcli

import (
	"context"
	"os"
	"testing"
	"time"
)

// The daemon must answer status without starting Chrome: only login/home may
// open a browser window.
func TestDaemonStatusRPCWithoutBrowser(t *testing.T) {
	dir, err := os.MkdirTemp("", "gx-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	state, err := OpenState(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- Daemon{State: state}.Run(ctx, nil)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		var st Status
		callCtx, callCancel := context.WithTimeout(ctx, 500*time.Millisecond)
		err := CallOnce(callCtx, state, "status", nil, &st)
		callCancel()
		if err == nil {
			if st.Browser || st.LoggedIn {
				t.Fatalf("status started a browser or claimed login: %+v", st)
			}
			if st.Message == "" {
				t.Fatal("status must explain how to log in")
			}
			var prep Status
			prepCtx, prepCancel := context.WithTimeout(ctx, 500*time.Millisecond)
			prepErr := CallOnce(prepCtx, state, "prepare", nil, &prep)
			prepCancel()
			if prepErr != nil {
				t.Fatalf("prepare without profile: %v", prepErr)
			}
			if prep.Browser || prep.LoggedIn {
				t.Fatalf("prepare without profile started a browser or claimed login: %+v", prep)
			}
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("daemon did not serve status: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("daemon returned: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("daemon did not stop")
	}
}
