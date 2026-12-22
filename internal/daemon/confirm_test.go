package daemon

import (
	"testing"
	"time"
)

func TestConfirmationTTLIsTenMinutes(t *testing.T) {
	if TTL != 10*time.Minute {
		t.Fatalf("TTL = %v, want 10m", TTL)
	}
	now := time.Unix(1700000000, 0)
	c := NewConfirmerAt(func() time.Time { return now })
	conf, err := c.Request("x_post", 1, "post")
	if err != nil {
		t.Fatal(err)
	}
	if !conf.Expires.Equal(now.Add(10 * time.Minute)) {
		t.Fatalf("expires = %v, want %v", conf.Expires, now.Add(10*time.Minute))
	}
	now = now.Add(9*time.Minute + 59*time.Second)
	if len(c.Pending()) != 1 {
		t.Fatalf("pending at 9m59s = %d, want 1", len(c.Pending()))
	}
	now = now.Add(time.Second)
	if len(c.Pending()) != 0 {
		t.Fatalf("pending at 10m = %d, want 0", len(c.Pending()))
	}
}
