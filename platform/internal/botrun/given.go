package botrun

import (
	"time"

	"github.com/garamsh/garam/lib/errorx"
)

// MaxDepth is how long a chain of work starting work may grow (garam
// ADR-0481 decision 16).
const MaxDepth = 10

// GivenAttempts is how often given work that does not begin is handed
// out.
const GivenAttempts = 3

// WaitedLong is how long given work waits before it goes before a
// person's turn that came after it.
const WaitedLong = 30 * time.Minute

// GivenFor is how long given work lasts at most (ADR-0475 decision 9).
const GivenFor = time.Hour

// Limits are how much given work begins in the last hour (garam
// ADR-0481 decision 16).
type Limits struct {
	// Org is over all bots of an organization, Bot over one bot, and
	// Asker over one bot and one who asked, a person or another bot.
	Org, Bot, Asker int
	// Slack is over the calls of one organization's Slack workspace, in
	// the last minute (ADR-0478 decision 15).
	Slack int
}

// DefaultLimits are the numbers of the ADRs.
var DefaultLimits = Limits{Org: 600, Bot: 60, Asker: 20, Slack: 60}

// Candidate is work of one task that waits for a bot: the rows of its
// Inbox that one run would start on, and who asked for them.
type Candidate struct {
	Task   string
	Rows   []string
	Askers []string
	// Also are those who are asked for the right to start the bot and do
	// not count as having asked: who finished or returned the task.
	Also  []string
	Depth int
}

// Handed is a turn nobody typed, as it is handed to its bot's process.
type Handed struct {
	Turn, Claim, Run, Task, Traceparent string
	Attempt                             int
	// Conversation is what the run goes on in, Continued whether a run of
	// it was done before, and On the link of what it is on.
	Conversation string
	Continued    bool
	On           string
	// Moves and Comments are how many of each the run was started for.
	Moves, Comments int
	Askers          []string
	At              time.Time
}

// GivenStanding is how a turn nobody typed stands as it is begun.
type GivenStanding struct {
	Stop, Gone bool
}

// Why a computer's bot is not started on a row.
var (
	// ErrNoRow is a row that the bot's Inbox does not hold.
	ErrNoRow = errorx.New(errorx.KindNotFound, "the bot's Inbox has no such row")
	// ErrStarted is a row that has started a run or starts none any more.
	ErrStarted = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: "bot.started"},
		"the row starts no run any more")
	ErrOutsideWords = errorx.NewWithReason(errorx.KindPermissionDenied, errorx.Reason{Code: "bot.outside_words"},
		"words from outside the organization are in it")
	ErrNoAsker = errorx.NewWithReason(errorx.KindPermissionDenied, errorx.Reason{Code: "bot.no_asker"},
		"who asked for it may not start the bot, or is not known")
	ErrMixedRows = errorx.New(errorx.KindInvalidArgument, "rows of calls are every one that waits of one run that asked")
	ErrTooDeep   = errorx.NewWithReason(errorx.KindPermissionDenied, errorx.Reason{Code: "bot.too_deep"},
		"the chain of work starting work is too long")
)

// Limited is a refusal past a limit, with how long until it may be
// asked again.
type Limited struct {
	Err   error
	After time.Duration
}

func (l *Limited) Error() string { return l.Err.Error() }

// Unwrap answers which limit it is.
func (l *Limited) Unwrap() error { return l.Err }

// Answered is a run whose asks were answered, which another is to
// begin for.
type Answered struct {
	Run    string
	Askers []string
	// Task is the task the run that asked was on, empty for none.
	Task string
}

// Before is a run of given work that another goes on in place of.
type Before struct {
	Kind         Kind
	Task         string
	Rows, Askers []string
	// OfCall is a run begun for rows of calls.
	OfCall bool
}
