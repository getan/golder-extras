package daemon

import "testing"

// The token is the only credential on the socket. These cases pin the two ways
// a comparison can go wrong: accepting a shorter/longer string, and accepting
// emptiness as "no token configured".
func TestTokenEqual(t *testing.T) {
	if !tokenEqual("abc", "abc") {
		t.Fatal("equal tokens rejected")
	}
	for _, pair := range [][2]string{
		{"abc", "abd"},
		{"abc", ""},
		{"", ""},
		{"abcd", "abc"},
		{"abc", "abcd"},
	} {
		if tokenEqual(pair[0], pair[1]) {
			t.Fatalf("tokenEqual(%q,%q) accepted", pair[0], pair[1])
		}
	}
}

func TestStateFileStaysInsideDir(t *testing.T) {
	s := State{Dir: "/tmp/state"}
	for _, name := range []string{"../escape", "/etc/passwd", "a/b"} {
		if got := s.File(name); got != "/tmp/state/"+backslashSafe(name) {
			t.Fatalf("File(%q) = %q, escaped the state directory", name, got)
		}
	}
}

// backslashSafe mirrors what File's filepath.Base keeps for the same inputs.
func backslashSafe(name string) string {
	switch name {
	case "../escape":
		return "escape"
	case "/etc/passwd":
		return "passwd"
	case "a/b":
		return "b"
	}
	return name
}
