package necli

import (
	"testing"

	"github.com/getan/golder-extras/internal/api"
)

// TestLikeWithoutSessionExplainsItself: a like is a write against the account.
// With an expired session the server rejects it, and the old code turned that
// into a click that did nothing. The guard must say why and send no command.
func TestLikeWithoutSessionExplainsItself(t *testing.T) {
	m := newTUI(nil, State{})
	m.status.Track.ID = 42
	m.status.Account = api.Account{LoggedIn: false}

	if cmd := m.toggleLike(); cmd != nil {
		t.Fatal("toggleLike sent a request without a session")
	}
	if m.message == "" {
		t.Fatal("the person got no explanation")
	}
}

// TestLikeWithoutTrackExplainsItself covers the other silent case: nothing is
// playing, so there is no id to like.
func TestLikeWithoutTrackExplainsItself(t *testing.T) {
	m := newTUI(nil, State{})
	m.status.Account = api.Account{LoggedIn: true}

	if cmd := m.toggleLike(); cmd != nil {
		t.Fatal("toggleLike sent a request with no track")
	}
	if m.message == "" {
		t.Fatal("the person got no explanation")
	}
}
