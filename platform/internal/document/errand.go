package document

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// An errand is a task its assignee has a personal bot of their own do
// (garam ADR-0398, ADR-0395). The person stays the assignee; the errand
// is kept beside the page and says which bot, and where it stands.

const (
	// MaxErrands is how many live errands a person holds.
	MaxErrands = 50
	// MaxErrandWait is how long an errand waits for its bot's PC. One
	// that waited longer is stopped, by the clock.
	MaxErrandWait = 7 * 24 * time.Hour
)

// Sentinel errors of errands.
var (
	ErrErrandBot = errorx.New(errorx.KindNotFound, "you have no such bot of your own")
	// ErrErrandBotOff is a pick of a bot that is switched off.
	ErrErrandBotOff = errorx.NewWithCode(errorx.KindFailedPrecondition, "cowork.errand_bot_off",
		"the bot is switched off", nil)
	ErrErrandOff = errorx.NewWithCode(errorx.KindPermissionDenied, "cowork.errand_off",
		"the organization does not let its members' own bots do tasks", nil)
	ErrErrandForbidden = errorx.NewWithCode(errorx.KindPermissionDenied, "cowork.errand_forbidden",
		"a policy forbids having a bot of your own do this task", nil)
	ErrErrandLive = errorx.NewWithCode(errorx.KindAlreadyExists, "cowork.errand_live",
		"another bot has the task", nil)
	ErrUnknownErrand = errorx.New(errorx.KindNotFound, "you have no such errand")
	ErrErrands       = errorx.New(errorx.KindFailedPrecondition, "your bots have 50 tasks already")
)

// ErrandEnd is why an errand is over.
type ErrandEnd string

// Why the store ends an errand. A page that goes, a bot that goes or is
// switched off and a member who leaves end theirs in the database.
const (
	ErrandReleased   ErrandEnd = "released"
	ErrandReplaced   ErrandEnd = "replaced"
	ErrandReassigned ErrandEnd = "reassigned"
	ErrandDone       ErrandEnd = "done"
)

// EndOf is why the change that left a task as after ends its errand.
func EndOf(after cowork.Task) ErrandEnd {
	if after.Is() && StatusOf(after) == cowork.StatusDone {
		return ErrandDone
	}
	return ErrandReassigned
}

// Errand is one press of the assignee's.
type Errand struct {
	ID    string
	Org   grn.GRN
	Page  string
	Owner string
	// Bot is the personal bot, and BotName its name when it was picked.
	Bot     string
	BotName string
	State   cowork.ErrandState
	Since   time.Time
	// Runs is how many runs it had, so the number of the last.
	Runs int
}

// At is the errand as the clock has it at now: one that waited too long
// has been stopped since then.
func (e Errand) At(now time.Time) Errand {
	if end := e.Since.Add(MaxErrandWait); e.State == cowork.ErrandWaiting && !now.Before(end) {
		e.State, e.Since = cowork.ErrandStopped, end
	}
	return e
}

// ErrandDraft is the pick of a bot. ID names the press, Over is the
// task's last move and Replaces the live errand, as its maker saw them.
type ErrandDraft struct {
	ID, Bot, Over, Replaces string
}

// ErrandStore keeps the errands. Whether a policy lets the owner have
// one on the page, the caller asks first.
type ErrandStore interface {
	// AssignErrand has a personal bot of owner do the task of a page,
	// which is theirs. A press that was made before, and a pick of the
	// bot that has the task, change nothing.
	AssignErrand(ctx context.Context, org grn.GRN, owner, page string, d ErrandDraft) error
	// ReleaseErrand ends the errand of a task of owner's, where it has
	// one.
	ReleaseErrand(ctx context.Context, org grn.GRN, owner, page string) error
	// Errand answers one of owner's errands, one that is over too.
	Errand(ctx context.Context, owner, id string) (Errand, error)
	// RestartErrand has a stopped errand wait for its PC again, where
	// run is its last. Anything else changes nothing.
	RestartErrand(ctx context.Context, owner string, e Errand, run int) error
}
