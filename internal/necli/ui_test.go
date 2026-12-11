package necli

import "testing"

func TestParseCommand(t *testing.T) {
	tests := []struct {
		raw string
		cmd string
		arg string
	}{
		{"/pause", "/pause", ""},
		{"/pause ", "/pause", ""},
		{"  /pause  ", "/pause", ""},
		{"/pause\r", "/pause", ""},
		{"/play 496869422", "/play", "496869422"},
		{"/play   496869422  ", "/play", "496869422"},
		{"/play\t496869422", "/play", "496869422"},
		{"/search 打上 花火", "/search", "打上 花火"},
		{"／pause", "/pause", ""},               // full-width solidus
		{"\u200b/pause", "/pause", ""},         // zero-width space
		{"\x1b[1m/pause\x1b[0m", "/pause", ""}, // ANSI from a paste
		{" /status ", "/status", ""},
		{"", "", ""},
		{"   ", "", ""},
	}
	for _, tt := range tests {
		cmd, arg := parseCommand(tt.raw)
		if cmd != tt.cmd || arg != tt.arg {
			t.Errorf("parseCommand(%q) = (%q, %q), want (%q, %q)", tt.raw, cmd, arg, tt.cmd, tt.arg)
		}
	}
}
