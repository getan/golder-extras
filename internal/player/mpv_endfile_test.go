package player

import "testing"

func TestEndFileOnlyCountsNaturalEnd(t *testing.T) {
	tests := []struct {
		reason string
		want   bool
	}{
		{"eof", true},
		{"error", true},
		{"stop", false},
		{"quit", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := naturalEnd(tt.reason); got != tt.want {
			t.Errorf("naturalEnd(%q) = %v, want %v", tt.reason, got, tt.want)
		}
	}
}
