package task

import (
	"cmp"
	"slices"
	"time"

	rules "github.com/garamsh/garam/lib/task"
)

// MaxDone is how many done tasks a list counts.
const MaxDone = 1000

// Place is where a task stands in a list: by stage where the list has
// stages, within one the latest time first, and then by ID.
type Place struct {
	Stage int
	At    time.Time
	ID    string
}

// Compare is negative where a is listed before b.
func (a Place) Compare(b Place) int {
	return cmp.Or(cmp.Compare(a.Stage, b.Stage), b.At.Compare(a.At), cmp.Compare(a.ID, b.ID))
}

// OpenPlace is where an open task that last moved at moved stands in
// who's list.
func (h Head) OpenPlace(who string, moved time.Time, id string) Place {
	return Place{Stage: slices.Index(rules.Stages, h.StageFor(who)), At: moved, ID: id}
}

// Listing is which tasks of an organization are asked for: those that
// name Who, the open ones in the order of their stages, or with Done the
// done ones, the latest done first.
type Listing struct {
	Who string
	// Reader asks for those Who was added to read and is no party of, in
	// place of those that name them.
	Reader bool
	Done   bool
	// From and To keep to the done ones of a time, where they are given.
	From, To time.Time
	// After is the last of the page before, nil at the start, and Max
	// how many are answered.
	After *Place
	Max   int
}

// Counts is how many tasks of a list are at each stage.
type Counts struct {
	// Yours leaves out those the caller gave themselves, has not begun
	// and is asked nothing in.
	Yours, Delivered, Doing, Waiting, Done int
}

// Count adds one open task to the counts of who's list, asked where it
// has an open question who is to answer.
func (c *Counts) Count(h Head, who string, asked bool) {
	switch h.StageFor(who) {
	case rules.StageYours:
		if h.Calls(who, asked) {
			c.Yours++
		}
	case rules.StageDelivered:
		c.Delivered++
	case rules.StageDoing:
		c.Doing++
	case rules.StageWaiting:
		c.Waiting++
	}
}

// Listed is a page of a list, in its order.
type Listed struct {
	Tasks []State
	// Counts is of the whole list, and of a list of done tasks only Done.
	Counts Counts
}

// Place is where s stands in the list l asks for.
func (s State) Place(l Listing) Place {
	switch {
	case !l.Done:
		return s.Head.OpenPlace(l.Who, s.MovedAt, s.ID)
	case s.DoneAt != nil:
		return Place{At: *s.DoneAt, ID: s.ID}
	}
	return Place{ID: s.ID}
}
