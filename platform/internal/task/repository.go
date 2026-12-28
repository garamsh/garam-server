package task

import (
	"context"

	"github.com/garamsh/garam/lib/grn"
)

// Repository keeps the tasks of organizations. Each call is one
// transaction that takes the task before it reads who is in it, and
// answers [ErrNotFound] to whoever is not.
type Repository interface {
	// Make makes the task d says. The same draft sent again by its maker
	// answers the task there is.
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
