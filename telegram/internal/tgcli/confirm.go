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
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	ChatID int64  `json:"chat_id"`
	// Approved records that a person answered yes. The ticket stays live so the
	// sender can consume it and act on exactly what was approved; Consume
	// refuses an unapproved ticket.
	Approved bool `json:"approved,omitempty"`
	// ReplyTo is the message being answered, 0 for a plain send. It travels
	// with the ticket so the second phase replies to what was approved.
	ReplyTo int       `json:"reply_to,omitempty"`
	Summary string    `json:"summary"`
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
}

// confirmTTL bounds how long a pending send waits for a human. An unanswered
// ticket is not a queued message: it expires and the sender must ask again.
const confirmTTL = 10 * time.Minute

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
	return c.request(kind, chatID, summary, 0)
}

// RequestSend registers a send, remembering which message it answers.
func (c *Confirmer) RequestSend(chatID int64, text string, replyTo int) (Confirmation, error) {
	return c.request("send", chatID, text, replyTo)
}

func (c *Confirmer) request(kind string, chatID int64, summary string, replyTo int) (Confirmation, error) {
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
	conf := Confirmation{ID: id, Kind: kind, ChatID: chatID, ReplyTo: replyTo, Summary: summary,
		Created: now, Expires: now.Add(confirmTTL)}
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

// Consume removes and returns an approved ticket. Approve is the UI-side verb (a
// person said yes); Consume is the sender-side verb, which must also learn what
// was approved so it can send that text and not the caller's second guess.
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
