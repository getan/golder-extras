package feishucli

import "github.com/getan/golder-extras/internal/daemon"

// Confirmation and Confirmer are the shared gate, aliased for this package.
type Confirmation = daemon.Confirmation

// Confirmer gates outbound Feishu messages behind a terminal approval.
type Confirmer = daemon.Confirmer

// NewConfirmer returns an empty gate.
func NewConfirmer() *Confirmer { return daemon.NewConfirmer() }
