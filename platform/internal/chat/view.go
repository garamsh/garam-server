package chat

import (
	"context"
	"time"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/grn"
)

// How the person of a conversation sees the works of a bot (ADR-0418
// decisions 5 and 6).
const (
	// WorksPageSize is the most works a page of a conversation's holds.
	WorksPageSize = 50
	// WorkRecent is how long an ended work stays among the current ones.
	WorkRecent = time.Hour
	// WorkWatched is how long a turn stays watched after a stream of it
	// was last heard of.
	WorkWatched = 15 * time.Second
)

// WorkState is how a work stands.
type WorkState string

// The states of a work.
const (
	WorkRunning WorkState = "running"
	WorkWaiting WorkState = "waiting"
	WorkDone    WorkState = "done"
	WorkFailed  WorkState = "failed"
	WorkStopped WorkState = "stopped"
)

// ViewedWork is a turn's work as its person sees it.
type ViewedWork struct {
	// Message is the person's message the work is for, Answer the bot's
	// that answered it, empty where none did.
	Message string
	Answer  string
	Bot     string
	State   WorkState
	// Work holds no step unless steps were asked for. One that waits has
	// no name, and began when its message was sent.
	Work Work
	// Stamp changes whenever anything of the work, its steps apart, is
	// written.
	Stamp string
}

// StepStamp changes whenever its step is written.
type StepStamp struct{ ID, Stamp string }

// WorkViews is the person's side of the works. Every call names the
// organization and the person, and reaches no other person's turn.
type WorkViews interface {
	// Works answers a page of the works of the person's conversation
	// with bot, the latest first and without their steps, and the token
	// of the next, nil on the last. A bot the person has no chat with is
	// ErrNoChat.
	Works(ctx context.Context, org, person grn.GRN, bot string, p listfilter.Page) ([]ViewedWork, *string, error)
	// CurrentWorks answers, by bot, the works of the person's
	// conversations with bots that are in hand, wait, or ended within
	// WorkRecent, the latest first and without their steps.
	CurrentWorks(ctx context.Context, org, person grn.GRN, bots []string) (map[string][]ViewedWork, error)
	// WorkOf answers the work of the person's message with the steps
	// named by only, all of them where it is nil, or ErrNoTurn where
	// there is none of theirs.
	WorkOf(ctx context.Context, org, person grn.GRN, message string, only map[string]bool) (ViewedWork, error)
	// StepStamps answers the stamps of the kept steps of the work of the
	// person's message, in the order they were first reported.
	StepStamps(ctx context.Context, org, person grn.GRN, message string) ([]StepStamp, error)
	// Watch counts the turn of the person's message watched for
	// WorkWatched, where it is in hand.
	Watch(ctx context.Context, org, person grn.GRN, message string) error
	// Stop stops the turn of the person's message: one that waits ends,
	// one in hand is marked for its process, and one that ended is left
	// as it is. A message that is not theirs or has no turn is ErrNoTurn.
	Stop(ctx context.Context, org, person grn.GRN, message string) error
}
