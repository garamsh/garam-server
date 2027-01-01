package seat

import (
	"context"
	"fmt"
	"strings"
	"time"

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
	// After is the last task that was passed. A task is recorded as a page,
	// by its ID.
	After string
	// Walked says that every task was passed, and Again are those of them
	// that failed and are to be looked at again. Last says that this is
	// the last look at any.
	Walked bool
	Again  []string
	Last   bool
	// PassedAt is when a page was last passed, or when they were first
	// due.
	PassedAt time.Time
}

// MaxTaskLooks is how often a page that fails is looked at, which takes
// about a day. It has then not gone where it was to.
const MaxTaskLooks = 30

// Past is a page that is done with for now. Giver is who is to be told
// that its task did not go where it was to, a member or the organization
// for its administrators, and the zero GRN where there is nothing to tell.
// Again says that something failed, and that the page is to be looked at
// later.
type Past struct {
	Page  string
	Giver grn.GRN
	Again bool
}

// maxTasksTold is how many tasks one message names.
const maxTasksTold = 100

const (
	tasksStayed = "Tasks stay with this seat: they could not be passed on. Give each to somebody else."
)

// Told is what a member is told of the tasks of ids, which they or a bot
// of theirs asked for or answer for, or which an organization's
// administrator is told of, that were not passed on. A task is named
// by its ID, as its reader may not read it any more (ADR-0379).
func (t *Tasks) Told(ids []string) string {
	var out strings.Builder
	out.WriteString(tasksStayed + "\n\nThe tasks:")
	for _, id := range ids[:min(len(ids), maxTasksTold)] {
		out.WriteString("\n- " + id)
	}
	if more := len(ids) - maxTasksTold; more > 0 {
		fmt.Fprintf(&out, "\nand %d more.", more)
	}
	return out.String()
}

// TaskStore keeps which seats' tasks are still to be moved.
type TaskStore interface {
	// TakeTasks holds one seat's for a minute from each step on, so that
	// another process goes on where one stopped, or returns nil where
	// none are due.
	TakeTasks(ctx context.Context) (*Tasks, error)
	// TaskPast records a page as p has it. It returns ErrChanged where
	// the tasks are another process's by now, or go elsewhere.
	TaskPast(ctx context.Context, t *Tasks, p Past) error
	// TasksMoved ends them once every page was passed: it tells each
	// member in one message what did not go, and leaves the pages that
	// failed to be looked at later.
	TasksMoved(ctx context.Context, t *Tasks) error
}
