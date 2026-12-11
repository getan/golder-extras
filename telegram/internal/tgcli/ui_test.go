package tgcli

import "testing"

// TestSendTarget pins the two ways a person addresses a chat: a numeric id
// from /chats or /contacts, or an @username for someone who is neither a
// contact nor a dialog. Accepting neither (or a bare 0) must be rejected
// before a ticket is created.
func TestSendTarget(t *testing.T) {
	if p, ok := sendTarget("@alice"); !ok || p.Username != "@alice" || p.ChatID != 0 {
		t.Fatalf("username target = %+v, ok=%v", p, ok)
	}
	if p, ok := sendTarget("42"); !ok || p.ChatID != 42 || p.Username != "" {
		t.Fatalf("id target = %+v, ok=%v", p, ok)
	}
	for _, bad := range []string{"", "0", "alice", "@"} {
		if p, ok := sendTarget(bad); ok {
			t.Errorf("sendTarget(%q) accepted %+v", bad, p)
		}
	}
}
