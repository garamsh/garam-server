package seat

import (
	"context"
	"fmt"
	"strings"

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
	// After is the last page that was passed.
	After string
	// Walked says that every page was passed, and Again are those of them
	// that failed and are to be looked at again.
	Walked bool
	Again  []string
}

// Past is a page that is done with for now. Giver is who gave its task,
// to be told that it did not go where it was to, and the zero GRN where
// there is nothing to tell. Again says that something failed, and that
// the page is to be looked at later.
type Past struct {
	Page  string
	Giver grn.GRN
	Again bool
}

// maxPagesTold is how many pages one message names.
const maxPagesTold = 100

const (
	tasksStayed = "Tasks that you or a bot of yours gave stay with this seat. A bot came to the seat, but whoever " +
		"confirmed it may not share their pages with it. Share each page with the bot, or give its task to somebody else."
	tasksLeft = "Tasks that you or a bot of yours gave are with nobody now. The seat they were given to was deleted, " +
		"and whoever deleted it may not share their pages with you."
)

// Told is what a member is told of the tasks of pages, theirs or their
// bot's, that did not go where t has them go. A page is named by its ID,
// as its reader may not read it any more (ADR-0379).
func (t *Tasks) Told(pages []string) string {
	var out strings.Builder
	out.WriteString(tasksStayed)
	if t.To.IsZero() {
		out.Reset()
		out.WriteString(tasksLeft)
	}
	out.WriteString("\n\nThe Cowork pages:")
	for _, page := range pages[:min(len(pages), maxPagesTold)] {
		out.WriteString("\n- " + page)
	}
	if more := len(pages) - maxPagesTold; more > 0 {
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
