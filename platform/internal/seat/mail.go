package seat

import (
	"context"
	"time"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// MaxWriters is how many of those who wrote what waits a seat names.
const MaxWriters = 20

// Sentinel errors.
var (
	ErrMailNotFound = errorx.New(errorx.KindNotFound, "mail not found")
	// ErrMailGiven refuses to take back what a bot has been given.
	ErrMailGiven = errorx.New(errorx.KindFailedPrecondition, "a bot came to the seat and has been given this")
	// ErrOccupied says a bot came to the seat before the mail for its
	// next one was stored.
	ErrOccupied = errorx.New(errorx.KindAborted, "a bot came to the seat")
)

// Mail is a piece that waits at a seat for its next bot.
type Mail struct {
	ID        string
	Seat      grn.GRN
	Body      string
	CreatedAt time.Time
}

// Waiting is what waits for the next bot of a seat, and none of its
// words.
type Waiting struct {
	Messages int
	// From is at most MaxWriters of who wrote, whoever has waited longest
	// first.
	From  []Named
	Since time.Time
}

// Kept is what is kept beside a seat for those who may fill it.
type Kept struct {
	// LeftOut is what was confirmed for the bot in it and not given.
	LeftOut []Right
	Waiting Waiting
	// Bots are every bot that is or was in it, whose open tasks are the
	// seat's.
	Bots []string
}

// MailStore keeps what is written to a seat with no bot in it.
type MailStore interface {
	// Leave stores mail of a person or a bot at an empty seat, or
	// returns ErrOccupied.
	Leave(ctx context.Context, org, seat, writer grn.GRN, body string) (Mail, error)
	// Left answers what writer wrote that waits at the organization's
	// seats, the oldest first, a page of f's limit after its cursor.
	Left(ctx context.Context, org, writer grn.GRN, f listfilter.Filter) ([]Mail, error)
	// TakeMailBack deletes a piece writer left at a seat, or returns
	// ErrMailNotFound, or ErrMailGiven.
	TakeMailBack(ctx context.Context, org, seat, writer grn.GRN, id string) error
}
