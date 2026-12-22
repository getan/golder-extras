package daemon

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"hash/fnv"
	"sync"
	"time"
)

// Confirmation is a pending outbound action that needs the person's approval in
// the terminal that owns the daemon.
//
// A client cannot approve its own write: the request only creates the ticket,
// and the ticket is satisfied when the person answers in the daemon's terminal.
// That is the difference between an annotation ("this tool is destructive") and
// a gate.
type Confirmation struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Target int64  `json:"target"`
	// Approved records that a person answered yes. The ticket stays live so the
	// sender can consume it and act on exactly what was approved; Consume
	// refuses an unapproved ticket, which is what makes this a gate rather than
	// an annotation.
	Approved bool      `json:"approved,omitempty"`
	Summary  string    `json:"summary"`
	Created  time.Time `json:"created"`
	Expires  time.Time `json:"expires"`
}

// TTL bounds how long a pending action waits for a human.
const TTL = 10 * time.Minute

// TargetText derives a stable confirmation target from the exact outbound text.
// A ticket approved for one body therefore cannot be replayed for another.
func TargetText(text string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(text))
	return int64(h.Sum64())
}

// Confirmer holds a bounded set of pending confirmations.
type Confirmer struct {
	mu      sync.Mutex
	pending []Confirmation
	now     func() time.Time
}

// NewConfirmer returns an empty gate.
func NewConfirmer() *Confirmer {
	return &Confirmer{now: time.Now}
}

// NewConfirmerAt returns a gate with an injected clock, for tests.
func NewConfirmerAt(now func() time.Time) *Confirmer {
	return &Confirmer{now: now}
}

// Request registers a pending action and returns its ticket.
func (c *Confirmer) Request(kind string, target int64, summary string) (Confirmation, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked()
	const maxPending = 8
	if len(c.pending) >= maxPending {
		return Confirmation{}, fmt.Errorf("too many pending confirmations; answer one or wait for it to expire")
	}
	id, err := randomID()
	if err != nil {
		return Confirmation{}, err
	}
	now := c.now()
	conf := Confirmation{ID: id, Kind: kind, Target: target, Summary: summary,
		Created: now, Expires: now.Add(TTL)}
	c.pending = append(c.pending, conf)
	return conf, nil
}

// Pending returns the live tickets still waiting for a person, oldest first.
func (c *Confirmer) Pending() []Confirmation {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked()
	out := make([]Confirmation, 0, len(c.pending))
	for _, conf := range c.pending {
		if !conf.Approved {
			out = append(out, conf)
		}
	}
	return out
}

// Approve marks a ticket as answered. It deliberately does not remove it: the
// sender still has to consume it, and only an approved ticket can be consumed.
func (c *Confirmer) Approve(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked()
	for i := range c.pending {
		if c.pending[i].ID == id && !c.pending[i].Approved {
			c.pending[i].Approved = true
			return true
		}
	}
	return false
}

// Consume removes and returns an approved ticket. A sender uses this so it
// learns what was approved and sends that, not the caller's second guess.
func (c *Confirmer) Consume(id string) (Confirmation, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked()
	for i, conf := range c.pending {
		if conf.ID != id || !conf.Approved {
			continue
		}
		c.pending = append(c.pending[:i], c.pending[i+1:]...)
		return conf, true
	}
	return Confirmation{}, false
}

// Deny drops a ticket without acting.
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
