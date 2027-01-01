package task

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// Seated is an open task given to a seat or to a bot of one.
type Seated struct {
	ID       string
	Assignee string
	MovedAt  time.Time
	// Unreadable is a task that does not open, whose assignee is not
	// known: it names one of those asked about.
	Unreadable bool
}

// Reseat gives a task on where a seat changes hands.
type Reseat struct {
	// By is the administrator in whose name it is moved, empty for garam.
	By string
	// From are whose the open task must still be.
	From []string
	// To is the bot that came to the seat, empty where the seat is
	// deleted and the task goes back to whoever asked for it, or else to
	// whoever is accountable.
	To   string
	Note string
}

// SeatStore moves the tasks of seats (ADR-0467 decision 11). It asks no
// right of anybody, so only garam's own work on a seat calls it.
type SeatStore interface {
	// Seated answers the open tasks of org assigned to one of whom, in the
	// order of their IDs.
	Seated(ctx context.Context, org grn.GRN, whom []string) ([]Seated, error)
	// SeatedFor answers, of the open tasks viewer is in that name one of
	// whom, at most limit after the place after, the latest moved first.
	// It opens none: Assignee is not set, and one of them may be assigned
	// to somebody else.
	SeatedFor(ctx context.Context, org grn.GRN, viewer string, whom []string, after *Place, limit int) ([]Seated, error)
	// Reseat moves one open task that is still of r.From, and does nothing
	// with any other. Where it stays though it was to move, stayed is who
	// is to be told, as Answering has it.
	Reseat(ctx context.Context, org grn.GRN, id string, r Reseat) (stayed string, err error)
	// Answering is who is told of a task that stays where it is: who
	// asked for it, else who is accountable, each as the member who
	// answers for them and is active, and else org, for its
	// administrators. So is a task that does not open.
	Answering(ctx context.Context, org grn.GRN, id string) (string, error)
}

// Reseat is the task given on as its assignee would give it, in the name
// of by. It is ErrNoPerson where nobody who is a person would be in it.
func (s State) Reseat(by string, to Party, note string) (Change, error) {
	if s.Unreadable {
		return Change{}, errUnreadable
	}
	was := s.Head.Task
	now, err := was.Apply(rules.MoveAssign, was.Assignee, to.ID)
	if err != nil {
		return Change{}, err
	}
	if !s.keepsPerson(now, &to) {
		return Change{}, ErrNoPerson
	}
	out := Change{Head: s.Head, Parts: []string{PartMove}}
	out.Head.Task = now
	out.Move = &Moved{Kind: MoveKind(rules.MoveAssign), By: by, Status: now.Status, To: to.ID, Note: note}
	out.withdraw(was, s.Questions)
	return out, nil
}
