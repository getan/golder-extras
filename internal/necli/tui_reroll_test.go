package necli

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestRKeyOnRoamRerolls: r used to only reload the visible list, leaving the
// queue playing the old batch. On the roam tab it must now ask the daemon for
// a different batch, which is what the 换一批 button does too.
func TestRKeyOnRoamRerolls(t *testing.T) {
	m := newTUI(nil, State{})
	m.view = viewRoam
	m.roamLoaded = true

	cmd := keyAction(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	if cmd != ActRoamAgain {
		t.Fatalf("r mapped to %v, want ActRoamAgain", cmd)
	}
	if got := m.rerollRoam(); got == nil {
		t.Fatal("reroll produced no command")
	} else if m.message == "" {
		t.Fatal("no feedback while the batch is fetched")
	}
}

// TestRKeyOutsideRoamDoesNothing: the key is bound to the roam tab only, so a
// stray press in 喜欢 must not replace what is playing.
func TestRKeyOutsideRoamDoesNothing(t *testing.T) {
	m := newTUI(nil, State{})
	m.view = viewLiked

	cmd, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	if m.message == "正在换一批…" {
		t.Fatal("r started a reroll outside the roam tab")
	}
	if _, ok := cmd.(tea.Model); !ok {
		t.Fatalf("unexpected model %T", cmd)
	}
}

// TestRerollMessageReloadsList: after a reroll the visible list is stale, so
// the handler must clear and refetch it (and refresh the queue).
func TestRerollMessageReloadsList(t *testing.T) {
	m := newTUI(nil, State{})
	m.view = viewRoam
	m.roam = nil
	m.roamLoaded = true

	_, cmd := m.Update(rerollMsg{})
	if m.roamLoaded {
		t.Fatal("list was not marked stale")
	}
	if cmd == nil {
		t.Fatal("reroll did not schedule a reload")
	}
}
