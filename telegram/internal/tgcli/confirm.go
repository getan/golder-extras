package tgcli

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"
)

// Confirmation is a pending outbound action that needs the person's approval in
// the terminal that owns the daemon.
//
// An MCP client cannot approve its own send: the request only creates the
// ticket, and the ticket is satisfied when the person answers the y/n prompt in
// the daemon's terminal. That is the difference between an annotation ("this
// tool is destructive") and a gate.
type Confirmation struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"`
	ChatID  int64     `json:"chat_id"`
	Summary string    `json:"summary"`
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
}

// confirmTTL bounds how long a pending send waits for a human. An unanswered
// ticket is not a queued message: it expires and the sender must ask again.
const confirmTTL = 2 * time.Minute

// Confirmer holds at most a handful of pending confirmations. A small fixed
// capacity keeps a misbehaving client from filling memory with tickets nobody
// will ever answer.
type Confirmer struct {
	mu      sync.Mutex
	pending []Confirmation
	now     func() time.Time
}

// NewConfirmer returns an empty gate.
func NewConfirmer() *Confirmer {
	return &Confirmer{now: time.Now}
}

// Request registers a pending action and returns its ticket.
func (c *Confirmer) Request(kind string, chatID int64, summary string) (Confirmation, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked()
	const maxPending = 8
	if len(c.pending) >= maxPending {
		return Confirmation{}, fmt.Errorf("too many pending confirmations; answer or wait for one to expire")
	}
	id, err := randomID()
	if err != nil {
		return Confirmation{}, err
	}
	now := c.now()
	conf := Confirmation{ID: id, Kind: kind, ChatID: chatID, Summary: summary,
		Created: now, Expires: now.Add(confirmTTL)}
	c.pending = append(c.pending, conf)
	return conf, nil
}

// Pending returns the live tickets, oldest first.
func (c *Confirmer) Pending() []Confirmation {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked()
	out := make([]Confirmation, len(c.pending))
	copy(out, c.pending)
	return out
}

// Approve consumes a ticket. It reports false when the id is unknown or the
// ticket expired, so an approval can never satisfy a different request.
func (c *Confirmer) Approve(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked()
	for i, conf := range c.pending {
		if conf.ID != id {
			continue
		}
		c.pending = append(c.pending[:i], c.pending[i+1:]...)
		return true
	}
	return false
}

// Consume removes and returns a live ticket. Approve is the UI-side verb (a
// person said yes); Consume is the sender-side verb, which must also learn what
// was approved so it can send that text and not the caller's second guess.
func (c *Confirmer) Consume(id string) (Confirmation, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked()
	for i, conf := range c.pending {
		if conf.ID != id {
			continue
		}
		c.pending = append(c.pending[:i], c.pending[i+1:]...)
		return conf, true
	}
	return Confirmation{}, false
}

// Deny drops a ticket without sending anything.
func (c *Confirmer) Deny(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, conf := range c.pending {
		if conf.ID != id {
			continue
		}
		c.pending = append(c.pending[:i], c.pending[i+1:]...)
		return true
	}
	return false
}

func (c *Confirmer) pruneLocked() {
	now := c.now()
	kept := c.pending[:0]
	for _, conf := range c.pending {
		if now.Before(conf.Expires) {
			kept = append(kept, conf)
		}
	}
	c.pending = kept
}

func randomID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
