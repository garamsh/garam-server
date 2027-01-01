package task

import (
	"strings"
	"time"

	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// WorkListing is which work of an organization's bots is asked for:
// their tasks that wait for a person, or with DoneSince those that were
// done since then. The latest comes first.
type WorkListing struct {
	Bots      []string
	DoneSince time.Time
	// Who reads it. Nothing is answered to who is no longer a member or an
	// active bot of the organization.
	Who string
	// Named are those who must all be in a task for the page to hold it.
	// Where there are none, it holds no task.
	Named []string
	// After is the token of the page before, and Max how many are
	// answered.
	After string
	Max   int
}

// Of names which list it is. The token of a page is of one list, and of no
// bot's but this one's where it is a bot's.
func (l WorkListing) Of() string {
	if l.DoneSince.IsZero() {
		return "waiting"
	}
	return "done by " + strings.Join(l.Bots, " ")
}

// Worked is one piece of a bot's work.
type Worked struct {
	Bot string
	// At is when it was moved last, or was done.
	At time.Time
	// Task is the task, nil where one of [WorkListing.Named] is not in it.
	Task *State
}

// WorkListed is a page of work. Next is the token of the next, empty at
// the end.
type WorkListed struct {
	Work []Worked
	Next string
}

// WaitsForPerson reports whether h is delivered and its next step is a
// person's.
func (h Head) WaitsForPerson() bool {
	next, err := grn.Parse(h.Next)
	return err == nil && h.Status == rules.StatusReview && next.ServiceType == user.ServiceType
}

// Said is what the task waits with or was finished with, as its writer
// said it. One that waits says the question its assignee asked and that
// is open, the one asked last where there are several. What somebody else
// asked is not what it waits with. Any other says the note of its last
// move. outside is whether words from outside the organization are in it.
func (s State) Said() (words string, outside bool) {
	if s.Head.Status == rules.StatusReview {
		for i := len(s.Questions) - 1; i >= 0; i-- {
			if q := s.Questions[i]; q.Open() && q.By == s.Head.Assignee {
				return q.Question.Text, q.Outside
			}
		}
	}
	return s.Last.Note, s.Outside
}
