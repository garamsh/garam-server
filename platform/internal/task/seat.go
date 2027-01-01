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
	// order of their IDs. One that does not open is not among them.
	Seated(ctx context.Context, org grn.GRN, whom []string) ([]Seated, error)
	// Reseat moves one open task that is still of r.From, and does nothing
	// with any other. Where it may not go to the bot, stayed is who asked
	// for it, to be told.
	Reseat(ctx context.Context, org grn.GRN, id string, r Reseat) (stayed string, err error)
}

// Reseat is the task given on as its assignee would give it, in the name
// of by.
func (s State) Reseat(by, to, note string) (Change, error) {
	if s.Unreadable {
		return Change{}, errUnreadable
	}
	was := s.Head.Task
	now, err := was.Apply(rules.MoveAssign, was.Assignee, to)
	if err != nil {
		return Change{}, err
	}
	out := Change{Head: s.Head, Parts: []string{PartMove}}
	out.Head.Task = now
	out.Move = &Moved{Kind: MoveKind(rules.MoveAssign), By: by, Status: now.Status, To: to, Note: note}
	out.withdraw(was, s.Questions)
	return out, nil
}
