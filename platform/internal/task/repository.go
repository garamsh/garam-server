package task

import (
	"context"

	"github.com/garamsh/garam/lib/grn"
)

// Repository keeps the tasks of organizations. Each call is one
// transaction that answers [ErrNotFound] to whoever is not in the task,
// or is no longer a member or an active bot of the organization.
//
// What a caller of it checks first, which it cannot: that the request is
// signed in, that a token's scope and the policy service let the caller
// act on the organization's tasks, and that a new task's ID is not a
// page's.
type Repository interface {
	// Make makes the task d says. The same draft sent again by its maker
	// answers the task there is, and its first version alone where the
	// maker is no longer in it. Any other draft under its ID is [ErrID].
	Make(ctx context.Context, org grn.GRN, by Actor, d Draft) (State, error)
	// Read answers the task as viewer reads it.
	Read(ctx context.Context, org grn.GRN, viewer, id string) (State, error)
	Move(ctx context.Context, org grn.GRN, by Actor, id string, step Step) (State, error)
	Answer(ctx context.Context, org grn.GRN, by Actor, id, question string, button *int, words string) (State, error)
	Withdraw(ctx context.Context, org grn.GRN, by Actor, id, question string) (State, error)
	// Moves answers at most max moves of the task, the latest first, from
	// the one before the move after names, or from the latest where after
	// is empty.
	Moves(ctx context.Context, org grn.GRN, viewer, id, after string, max int) ([]Moved, error)
}
