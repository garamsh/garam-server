// Package botrun is the runs of an organization's bots (garam ADR-0481,
// ADR-0475): one row for each piece of work a bot is at, which garam
// makes, whose ID stands in the bot's token, and which every request
// with that token is read against.
package botrun

import (
	"context"
	"slices"
	"time"

	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Kind is what began a run.
type Kind string

// The kinds of a run.
const (
	// KindChat is a turn a person wrote to a cluster's bot.
	KindChat Kind = "chat"
	// KindOwner is a turn a registered bot's own owner wrote on their
	// computer.
	KindOwner Kind = "owner"
	// KindGiven, KindAutomation and KindWait are begun with nobody at
	// the bot: by work it was given, a schedule, and a time the bot
	// itself asked to be woken at.
	KindGiven      Kind = "given"
	KindAutomation Kind = "automation"
	KindWait       Kind = "wait"
	// KindSlack is given work too: a member's call from Slack (garam
	// ADR-0485 decision 4).
	KindSlack Kind = "slack"
)

// ByItself reports whether nobody wrote the turn that began the run. A
// kind this package does not know is read as one.
func (k Kind) ByItself() bool { return k != KindChat && k != KindOwner }

// OfRows reports whether rows of the bot's Inbox began the run, which wait
// again where it did not begin.
func (k Kind) OfRows() bool { return k == KindGiven || k == KindSlack }

// ForPerson reports whether a person asked for the run: a turn a
// person wrote, work a person gave, or the owner's own turn where the
// desktop said so. byPerson is read of an owner's run alone, and askers
// are who the run is for. A kind this package does not know is not.
func (k Kind) ForPerson(byPerson bool, askers []grn.GRN) bool {
	switch k {
	case KindChat, KindGiven, KindSlack:
		return len(askers) > 0 && !slices.ContainsFunc(askers, func(a grn.GRN) bool { return a.ServiceType != user.ServiceType })
	case KindOwner:
		return byPerson
	case KindAutomation, KindWait:
		return false
	}
	return false
}

// Ending is how a run ended.
type Ending string

// The endings of a run.
const (
	EndedDone     Ending = "done"
	EndedFailed   Ending = "failed"
	EndedStopped  Ending = "stopped"
	EndedCutOff   Ending = "cut_off"
	EndedNotBegun Ending = "not_begun"
	// EndedNotChosen is that the bot's owner did not choose somebody who
	// asked for the run.
	EndedNotChosen Ending = "not_chosen"
	// EndedSetAside is given work that did not begin in any of its
	// attempts.
	EndedSetAside Ending = "set_aside"
)

const (
	// RenewWithin is how long a desktop's run stands without being
	// renewed (ADR-0475 decision 2).
	RenewWithin = 2 * time.Minute
	// MaxOpen is how many open runs of one bot a session may have. A
	// computer runs a turn for each conversation and task its bot is at,
	// a few at once.
	MaxOpen = 100
	// MaxAskers is how many may have asked for one run (garam ADR-0481
	// decision 8).
	MaxAskers = 20
	// StopGrace is how long after it was told to stop a run is over,
	// whatever its place does (decision 11).
	StopGrace = 30 * time.Second
	// Kept is how long a run is kept once it ended (decision 1).
	Kept = 90 * 24 * time.Hour
	// Sweep is how often a process ends the runs whose place went quiet
	// and deletes the old ones, and SweepBatch how many of each at most.
	Sweep      = 30 * time.Second
	SweepBatch = 500
)

// Sentinel errors of the runs.
var (
	// ErrOver is a run that ended, is another bot's or of another place,
	// or was never made: one answer for them all.
	ErrOver = errorx.NewWithReason(errorx.KindPermissionDenied, errorx.Reason{Code: "bot.run_over"}, "the bot's run is over")
	// ErrNone is a token or an assertion that names no run, from a place
	// that has named one before.
	ErrNone = errorx.NewWithReason(errorx.KindPermissionDenied, errorx.Reason{Code: "bot.no_run"},
		"the token does not say which run of the bot it is for")
	// ErrState is a run that does not stand as the request needs it to.
	ErrState = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: "bot.run_state"},
		"the bot's run is not in a state for this")
	// ErrTooMany is a run past [MaxOpen] or past a limit of the bot or
	// its organization, and ErrTooManyAsked one past the limit of who
	// asked for it. A computer rests its bot for the first and the work
	// of that person for the second.
	ErrTooMany = errorx.NewWithReason(errorx.KindResourceExhausted, errorx.Reason{Code: "bot.limit"},
		"the bot has as many runs as it may for now")
	ErrTooManyAsked = errorx.NewWithReason(errorx.KindResourceExhausted, errorx.Reason{Code: "bot.asker_limit"},
		"somebody who asked has started the bot as often as they may for now")
	// ErrTyped is a person's turn where one nobody typed is asked for.
	ErrTyped = errorx.New(errorx.KindInvalidArgument, "a person's turn is not begun")
	// ErrNotFound is a run its caller has none of.
	ErrNotFound = errorx.New(errorx.KindNotFound, "bot run not found")
)

// Place is where a bot runs: the instance that hosts it, or the session
// of the desktop that does. One of the two is set.
type Place struct {
	Instance grn.GRN
	Session  string
}

// Standing is a run that stands now.
type Standing struct {
	ID   string
	Kind Kind
	// Follows is the run whose asks this one was begun for and whose
	// conversation it goes on in, empty for any other.
	Follows string
	// Task is the one the run is on, empty for none.
	Task string
	// Outside is whether words from outside the organization are in it.
	Outside bool
	// ByPerson is that the desktop said its owner themselves sent the
	// words of the turn, which garam cannot check. It is read by a
	// connection that is for a person's own turns, and gives no other
	// right.
	ByPerson bool
	// Stopping is that it was told to stop. It stands until StopGrace
	// has passed.
	Stopping bool
	// Rows, Askers and Conversation are of given work at a desktop, and
	// answered as it is begun: the rows it took, who asked, and what it
	// goes on in.
	Rows, Askers []string
	Conversation string
}

// ByAPerson reports whether a person's own words began the run: a chat
// turn, or a turn of a computer's that the desktop says its owner sent.
// An owner's turn with no such word may be an automation, a wait or a
// notice of the Inbox.
func (s Standing) ByAPerson() bool {
	return s.Kind == KindChat || s.Kind == KindOwner && s.ByPerson
}

// Beginning is a desktop's request for a run of its owner's bot.
type Beginning struct {
	Org     grn.GRN
	Bot     grn.GRN
	Owner   grn.GRN
	Session string
	// Request is the ID the desktop drew. The same one sent again
	// answers the run it made.
	Request string
	// After is the run of the session this one goes on in place of, once,
	// where it was cut off, and empty for a new turn of the owner's own.
	// Its mark and its ByPerson are taken.
	After string
	// SplitFrom is the run of given work of the session that this one is
	// split from, whose askers, mark, depth and conversation it takes
	// (garam ADR-0505 decision 22).
	SplitFrom string
	// Outside is that the desktop knows of outside words in it. False
	// says nothing.
	Outside bool
	// ByPerson is that the owner themselves sent the words of this turn.
	ByPerson bool
	// Rows are those of the bot's Inbox that a run of given work is asked
	// for.
	Rows []string
}

// Runs is what the issuer of the bots' tokens reads the runs through.
type Runs interface {
	// Standing answers the run id where it is the bot's, at the place,
	// and stands now, or ErrOver.
	Standing(ctx context.Context, id string, bot grn.GRN, at Place) (Standing, error)
	// Names reports whether the place has said before which run a token
	// is for.
	Names(ctx context.Context, at Place) (bool, error)
	// Named keeps that the place says it, from now on.
	Named(ctx context.Context, at Place) error
	// Stands reports whether the run id has neither ended nor been told
	// to stop. ErrNotFound is one that is not of bot at instance, or
	// whose bot is not placed there any more.
	Stands(ctx context.Context, id string, bot, instance grn.GRN) (bool, error)
	// Asked answers who asked in the run id of bot, a bot of org, in no
	// order, as each is now.
	Asked(ctx context.Context, id string, org, bot grn.GRN) ([]Asker, error)
}

// Asker is one who asked in a run.
type Asker struct {
	Who string
	// Subject and Actor are who the policy service is asked about for
	// them. Subject is empty where they cannot be named: one who left or
	// is suspended, a bot switched off, deleted or of another
	// organization, and an owned bot whose owner is one of these.
	Subject, Actor string
	// Owns is that they own the bot the run is of.
	Owns bool
}

// Holder is what a desktop does with the runs of its owner's bots, and
// what garam tells of them.
type Holder interface {
	Board
	// Begun reports whether the owner of a registered bot ever began a
	// run of it. From then on the bot's own credential, which names
	// none, is refused.
	Begun(ctx context.Context, bot grn.GRN) (bool, error)
	// Since answers since when each of the instances names its runs, and
	// since when each of the registered bots had one begun. One that
	// never did is not among them.
	Since(ctx context.Context, of []grn.GRN) (map[grn.GRN]time.Time, error)
	// ForgetInstance has the instance be one that never named its runs,
	// for an earlier connector put back in its place, and records that
	// it was, where it did.
	ForgetInstance(ctx context.Context, org, instance grn.GRN) error
	// ForgetBot has the registered bot be one whose owner never began a
	// run of it, and each session of the owner one that never named one,
	// for an earlier desktop put back, and records that where either did.
	ForgetBot(ctx context.Context, org, bot, owner grn.GRN) error
	// Begin makes the run b asks for, or answers the one it made, told to
	// stop where that is over, and keeps that the session names its runs
	// and that the bot's were begun. ErrNotFound is an After that is no
	// run of the bot and the session, and ErrState one that was not cut
	// off or was gone on from before, and a Request that made another
	// run. An After that is still open is ended as cut off. ErrTooMany
	// is one past MaxOpen.
	Begin(ctx context.Context, b Beginning) (Standing, error)
	// Askers answers who asked in the run id, in no order.
	Askers(ctx context.Context, id string) ([]string, error)
	// Mark raises the mark of the run id, which outside words are about
	// to come into. ErrOver is a run that ended.
	Mark(ctx context.Context, id string) error
	// Renew says that the run goes on, and raises its mark where outside
	// is true. ErrOver is a run that does not stand, and ErrNotFound
	// one that is not the bot's or the session's.
	Renew(ctx context.Context, id string, bot grn.GRN, session string, outside bool) (Standing, error)
	// End ends the run. One that ended before is left as it is, and
	// ErrNotFound is one that is not the bot's or the session's.
	End(ctx context.Context, id string, bot grn.GRN, session string, how Ending) error
}

// Sweeper ends the runs nobody holds and forgets the old ones.
type Sweeper interface {
	// EndQuiet ends, as cut off, the runs of a desktop that are not
	// renewed and those whose place went, and, as stopped, those told to
	// stop longer than StopGrace ago.
	EndQuiet(ctx context.Context) error
	// Forget deletes the runs that ended longer than Kept ago.
	Forget(ctx context.Context) error
}

// RunSweep sweeps every until ctx is done. A failure is handed to warn
// and the sweep goes on.
func RunSweep(ctx context.Context, s Sweeper, every time.Duration, warn func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		for _, do := range []func(context.Context) error{s.EndQuiet, s.Forget} {
			if err := do(ctx); err != nil && ctx.Err() == nil {
				warn(err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
