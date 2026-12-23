package seat

import (
	"context"

	"github.com/garamsh/garam/lib/grn"
)

// Tasks are a seat's open tasks that are still to be moved: to the bot
// that came, or back to who gave them where the seat is deleted.
type Tasks struct {
	ID           string
	Seat         grn.GRN
	Organization grn.GRN
	// To is the bot, or the zero GRN for back.
	To grn.GRN
	// By is the administrator who confirmed the bot or deleted the seat,
	// in whose name each is moved, or the zero GRN where none is known.
	By grn.GRN
	// Of are whose tasks they are: the seat's address, and every bot that
	// was in it but To.
	Of []string
	// After is the last page that was moved.
	After string
}

// Notice is mail from a seat's address.
type Notice struct {
	To   grn.GRN
	Body string
}

// TaskStore keeps which seats' tasks are still to be moved.
type TaskStore interface {
	// TakeTasks holds one seat's for a minute from each step on, so that
	// another process goes on where one stopped, or returns nil where
	// none are due.
	TakeTasks(ctx context.Context) (*Tasks, error)
	// TaskPast records that page is done with, and tells notice where it
	// is not nil. It returns ErrChanged where the tasks are another
	// process's by now, or go elsewhere.
	TaskPast(ctx context.Context, t *Tasks, page string, notice *Notice) error
	// TasksMoved ends them.
	TasksMoved(ctx context.Context, t *Tasks) error
}
