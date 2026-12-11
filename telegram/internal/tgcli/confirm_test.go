package tgcli

import (
	"testing"
	"time"
)

// The gate exists so that a client cannot send a message by itself. These tests
// pin the three properties that make it a gate rather than a suggestion.

func TestConfirmTicketIsSingleUse(t *testing.T) {
	c := NewConfirmer()
	conf, err := c.Request("send", 42, "hello")
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if _, ok := c.Consume(conf.ID); ok {
		t.Fatal("an unapproved ticket must not be consumable")
	}
	if !c.Approve(conf.ID) {
		t.Fatal("approve: ticket missing")
	}
	if _, ok := c.Consume(conf.ID); !ok {
		t.Fatal("an approved ticket must be consumable")
	}
	if _, ok := c.Consume(conf.ID); ok {
		t.Fatal("a ticket must not be consumable twice")
	}
}

func TestConfirmCarriesTheApprovedAction(t *testing.T) {
	c := NewConfirmer()
	conf, err := c.Request("send", 7, "the approved text")
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if !c.Approve(conf.ID) {
		t.Fatal("approve: ticket missing")
	}
	got, ok := c.Consume(conf.ID)
	if !ok {
		t.Fatal("ticket missing")
	}
	// The sender must send what was approved, not what a second call supplies.
	if got.Summary != "the approved text" || got.ChatID != 7 {
		t.Fatalf("ticket lost its approved action: %+v", got)
	}
}

func TestConfirmExpires(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	c := &Confirmer{now: func() time.Time { return now }}
	conf, err := c.Request("send", 1, "late")
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	now = now.Add(confirmTTL + time.Second)
	if _, ok := c.Consume(conf.ID); ok {
		t.Fatal("an expired ticket must not be consumable")
	}
	if n := len(c.Pending()); n != 0 {
		t.Fatalf("expired tickets must be pruned, %d left", n)
	}
}

func TestConfirmRejectsUnknownIDs(t *testing.T) {
	c := NewConfirmer()
	if _, ok := c.Consume("nope"); ok {
		t.Fatal("an unknown id must not be consumable")
	}
	if c.Approve("nope") {
		t.Fatal("an unknown id must not be approvable")
	}
}

func TestConfirmBoundsPending(t *testing.T) {
	c := NewConfirmer()
	for i := 0; i < 8; i++ {
		if _, err := c.Request("send", int64(i), "x"); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	if _, err := c.Request("send", 99, "overflow"); err == nil {
		t.Fatal("the gate must refuse unbounded pending requests")
	}
}

func TestFormatHitsNamesTheOrigin(t *testing.T) {
	hits := []SearchHit{{ChatID: 5, ChatName: "Team", MessageID: 90, Text: "deploy",
		Date: 1_700_000_000}}
	got := formatHits(searchParams{Query: "deploy"}, hits)
	for _, want := range []string{"Team", "chat 5", "message 90", "deploy"} {
		if !contains(got, want) {
			t.Errorf("formatted hits missing %q:\n%s", want, got)
		}
	}
}

func TestFormatHitsEmpty(t *testing.T) {
	got := formatHits(searchParams{Query: "nothing"}, nil)
	if !contains(got, "no matches") {
		t.Fatalf("empty result should say so: %q", got)
	}
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
