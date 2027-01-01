package orgservice

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam/lib/grn"
)

// The kinds of event a service tells (garam ADR-0475 decision 12).
const (
	Mentioned = "mentioned"
	Replied   = "replied"
	Shared    = "shared"
	// Gone takes an earlier event back.
	Gone = "gone"
)

// Event is one thing a service tells one reader: a number, a kind, whom
// and a link, and no word of it.
type Event struct {
	// Service is the one that told it, whose numbers its Number is of.
	Service string
	Number  int64
	// Org is zero for an event of no organization.
	Org    grn.GRN
	Kind   string
	Reader string
	// Link is without its locator, and Locator empty where it has none.
	Link, Locator string
	At            time.Time
}

// MustBeAsked reports whether whether e's reader may read it is still to
// be asked as it is taken: a mention in a page's body, and a share, are
// written where the policy service is not asked.
func (e Event) MustBeAsked() bool {
	return !e.Org.IsZero() && (e.Kind == Shared || e.Kind == Mentioned && e.Locator == "")
}

// ErrUnanswered is a question about an event that nothing answered, which
// is no failure of the event.
var ErrUnanswered = errors.New("the policy service did not answer")

// Waiting is how the events a service has not handed over stand.
type Waiting struct {
	// Oldest is the age of the oldest, zero where none waits.
	Oldest time.Duration
	// SetAside is how many failed ten times.
	SetAside int
}

// Comment is what a service reads of a comment an event links.
type Comment struct {
	// On is the ID of the page or the copy it is on.
	On, By, Body     string
	EditedAt         *time.Time
	Deleted, Outside bool
	// Unreadable is one whose words did not open.
	Unreadable bool
}

// Sayings is what a service reads of what its events link, as the row is
// shown. Who may read the thing is the caller's to have asked.
type Sayings interface {
	// SaidComments answers those of ids on a page of org, or on a copy where
	// org is zero, by their IDs.
	SaidComments(ctx context.Context, org grn.GRN, ids []string) (map[string]Comment, error)
	// Sharers answers who shared with reader each of the pages or copies
	// ids, by name, for those shared with them so.
	Sharers(ctx context.Context, reader string, ids []string) (map[string]string, error)
	// StillMentions reports whether the page id of org still mentions who.
	// A page that is not there mentions nobody.
	StillMentions(ctx context.Context, org grn.GRN, id, who string) (bool, error)
}

// Events is a service's events, as the base takes them (ADR-0467
// decision 13).
type Events interface {
	// TakeEvent gives the first event that may be taken to give, in one
	// transaction with marking it taken, and answers false where there is
	// none or another process is taking. An error of give leaves the
	// event to be tried again later, and is answered with true where the
	// event was put off, so that the next may be taken. An error of give
	// that is [ErrUnanswered] is not counted towards setting the event
	// aside. askNobody leaves those that [Event.MustBeAsked] for later.
	TakeEvent(ctx context.Context, askNobody bool, give func(context.Context, pgx.Tx, Event) error) (bool, error)
	// EventsWaiting answers how the events not taken stand.
	EventsWaiting(ctx context.Context) (Waiting, error)
	// SweepEvents deletes the events taken long ago.
	SweepEvents(ctx context.Context) error
}

// Notices says where a service keeps the notices of an organization that
// is moving to the Inbox: as events once moved, and in the records the
// release before reads until then. org is zero for the notices of no
// organization. The answer holds until tx ends.
type Notices interface {
	HoldNotices(ctx context.Context, tx pgx.Tx, org grn.GRN) (moved bool, err error)
}
