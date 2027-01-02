package call

import (
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/slackapp"
	"github.com/garamsh/garam/lib/grn"
)

// Call is a call as a row of the bot's Inbox.
type Call struct {
	ID, Row uuid.UUID
	// Link is the thread, without a locator.
	Link   string
	Caller grn.GRN
	// Workspace and Channel are where it was, both zero once the workspace
	// is connected no more.
	Workspace slackapp.Workspace
	Channel   uuid.UUID
	At        time.Time
	// Read, Done, Later and Started are the row's.
	Read, Done, Started bool
	Later               *time.Time
	// Messages are what was asked and what the bot was given beside it, the
	// earliest first, and NotGiven how many more there are in the thread.
	// Both are there for who is told the call whole.
	Messages []Message
	NotGiven int
}

// Listing is which calls of a bot are listed, and for whom.
type Listing struct {
	// Run is the run that asks, which is told its own call and no other.
	// Without one Reader asks, who is told whole what they called for, and of
	// any other call that there was one.
	Run    string
	Reader grn.GRN

	Done, Unread bool
	Started      *bool
	// Link keeps to the calls of one thread, each listed for itself.
	Link string
	// After is the place of a thread's newest row, zero for the start.
	After    time.Time
	AfterRow uuid.UUID
	// Max is how many threads are listed, and PerLink how many of each.
	Max, PerLink int
}

// Whole reports whether l is told c whole.
func (l Listing) Whole(c Call) bool { return l.Run != "" || c.Caller == l.Reader }

// Message is what a member wrote in the thread of a call, as Slack writes
// it.
type Message struct {
	Who  grn.GRN
	Text string
	At   time.Time
	// Asks is that it is the call, and LeftOut that Slack sent more with it.
	Asks, LeftOut bool
}
