package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readSource returns one file from this package's directory.
func readSource(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(".", name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(b)
}

// The bug this guards: a successful scan returned 803, the state machine said
// "confirmed", and then a second "code must be 200" check rejected it — a
// success reported as "server returned 803".
//
// The check is now structural: the login loop must not re-interpret the code
// after the state machine. There is no exported seam to call, so the property is
// pinned by reading the source of the function that owns the loop. That is
// deliberately a source assertion: the failure mode was a control-flow mistake,
// and a behavioural test would need a fake provider to reproduce it.
func TestLoginLoopDoesNotSecondGuessConfirmed(t *testing.T) {
	src := readSource(t, "login.go")

	// The state machine must map 803 to confirmed.
	if !strings.Contains(src, "case 803:") || !strings.Contains(src, "qrConfirmed") {
		t.Fatal("login.go no longer maps 803 to qrConfirmed")
	}

	// After the state machine there must be no `code != 200` gate: the library
	// returns the same JSON code field, so that gate is the bug itself.
	if strings.Contains(src, "code != 200") {
		// GetKey legitimately checks its own 200; only the loop is forbidden.
		if idx := strings.Index(src, "qr.CheckQR()"); idx >= 0 {
			tail := src[idx:]
			if strings.Contains(tail, "code != 200") {
				t.Fatal("login loop still rejects a non-200 code after the state machine; 803 is success")
			}
		}
	}

	// Success must be proven by the session cookie, not by the status code alone.
	if !strings.Contains(src, "HasCookies()") {
		t.Fatal("success must be gated on the session cookie, not just the code")
	}
}
