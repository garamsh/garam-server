// Package orgservice keeps which services an organization has on.
// garam is the base and is always there; a service is what an
// organization turns on over it, and Cowork is the first (garam
// ADR-0475 decisions 1 and 16).
package orgservice

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Cowork is the service of pages, folders, files and editing together.
const Cowork = "cowork"

var (
	// ErrOff is a route of a service the organization has turned off.
	ErrOff = errorx.NewWithCode(errorx.KindPermissionDenied, "service.off",
		"the organization has this service off", nil)
	// ErrTasksNotMoved refuses the switch before the organization's
	// tasks are moved, which the old task routes of Cowork still serve.
	ErrTasksNotMoved = errorx.NewWithCode(errorx.KindFailedPrecondition, "org.tasks_not_moved",
		"the organization's tasks are not moved yet", nil)
)

// Change is who last turned a service on or off, and when.
type Change struct {
	On bool
	By string
	At time.Time
}

// Store keeps the services somebody changed. One nobody changed is on.
type Store interface {
	// Changes answers the services of org somebody changed, by name.
	Changes(ctx context.Context, org grn.GRN) (map[string]Change, error)
	// On reports whether org has the service on.
	On(ctx context.Context, org grn.GRN, service string) (bool, error)
	// Set turns the service of org on or off. Saying what already holds
	// writes nothing.
	Set(ctx context.Context, org grn.GRN, service string, on bool, by string) error
}
