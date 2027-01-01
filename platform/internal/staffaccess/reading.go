package staffaccess

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/grn"
)

// SignedInWithin is how long ago at most a member of staff signed in
// where they read.
const SignedInWithin = 12 * time.Hour

// Opened is a thing that a grant opens now.
type Opened struct {
	Scope
	// Name is a team's or a project's, and empty for a task, which the
	// grant was not given by a title.
	Name string
	// Grant is the grant's ID, and EndsAt when it ends by itself.
	Grant  string
	EndsAt time.Time
}

// The kinds of what staff are answered, as a line names them.
const (
	KindAccess    = "access"
	KindDocuments = "documents"
	KindDocument  = "document"
	KindComments  = "comments"
	KindFile      = "file"
	KindTask      = "task"
	KindBots      = "bots"
	KindBot       = "bot"
	KindRuns      = "runs"
	KindRecords   = "records"
)

// StandingBot is a bot that stands in a team or a project.
type StandingBot struct {
	GRN  grn.GRN
	Name string
}

// Line is one answer that a member of staff is given.
type Line struct {
	Org   grn.GRN
	Grant string
	// Staff is who reads, and Name the name they go by then.
	Staff grn.GRN
	Name  string
	// Item is what is answered. Of a list it is what the list is of, and
	// Listed how many it names.
	Item   grn.GRN
	Kind   string
	Listed *int
}

// Readings is what decides what staff read, and keeps what they were
// answered.
type Readings interface {
	// Opened answers what the grants of org open now, by the database's
	// clock: nothing in an organization that is being deleted, and no team
	// or project that was made after its grant.
	Opened(ctx context.Context, org grn.GRN) ([]Opened, error)
	// BotsOf answers at most most of the bots that stand in thing, a team
	// or a project of org, after the one whose GRN is after, by GRN.
	BotsOf(ctx context.Context, org, thing grn.GRN, after string, most int) ([]StandingBot, error)
	// BotStandsIn answers those of things that bot stands in.
	BotStandsIn(ctx context.Context, org, bot grn.GRN, things []string) ([]string, error)
	// Keep commits l, or answers ErrNotFound where its grant has ended.
	Keep(ctx context.Context, l Line) error
}
