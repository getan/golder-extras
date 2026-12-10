package necli

import "github.com/getan/golder-extras/internal/daemon"

// Confirmation and Confirmer are the shared gate, aliased so callers in this
// package read in the provider's vocabulary.
type Confirmation = daemon.Confirmation

// Confirmer gates outbound actions (liking a track) behind the terminal.
type Confirmer = daemon.Confirmer

// NewConfirmer returns an empty gate.
func NewConfirmer() *Confirmer { return daemon.NewConfirmer() }
