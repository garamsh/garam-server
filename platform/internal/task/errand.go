package task

import (
	"context"
	"time"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// The refusals of a task's errand (garam ADR-0398).
var (
	// ErrErrandBot is a bot that is not the caller's personal bot, which
	// answers as one that is not there.
	ErrErrandBot    = errorx.New(errorx.KindNotFound, "you have no such bot of your own")
	ErrErrandBotOff = errorx.NewWithCode(errorx.KindFailedPrecondition, "task.errand_bot_off",
		"the bot is switched off", nil)
	ErrErrandOff = errorx.NewWithCode(errorx.KindPermissionDenied, "task.errand_off",
		"the organization does not let its members' own bots do tasks", nil)
	ErrErrandForbidden = errorx.NewWithCode(errorx.KindPermissionDenied, "task.errand_forbidden",
		"a policy forbids having a bot of your own do tasks", nil)
	ErrErrandLive = errorx.NewWithCode(errorx.KindAlreadyExists, "task.errand_live",
		"another bot has the task", nil)
	ErrErrands = errorx.New(errorx.KindFailedPrecondition, "your bots have 50 tasks already")
)

// ErrandEnd is why a write of its task ends an errand.
type ErrandEnd string

// The ends a write makes. The database makes the others, of what is
// deleted, switched off or suspended.
const (
	ErrandReleased   ErrandEnd = "released"
	ErrandReplaced   ErrandEnd = "replaced"
	ErrandReassigned ErrandEnd = "reassigned"
	// ErrandReturned is a task given back to whoever asked for it.
	ErrandReturned ErrandEnd = "returned"
	ErrandDone     ErrandEnd = "done"
)

// The clock of an errand, and how many a person's bots hold at once
// (garam ADR-0398 decisions 14 to 16).
const (
	MaxErrandWait    = 7 * 24 * time.Hour
	MaxErrandSilence = 10 * time.Minute
	MaxErrands       = 50
)

// Errand is a task's live errand: a personal bot of its assignee's does
// it for them.
type Errand struct {
	ID string
	// Owner is the assignee who gave it.
	Owner   string
	Bot     string
	BotName string
	BotLook botlook.Look
	State   rules.ErrandState
	Since   time.Time
	// Runs is how many it had.
	Runs int
	// Heard is when the run at work was last heard.
	Heard time.Time
	// Question is what its owner was asked last, nil where nothing was.
	Question *ErrandQuestion
}

// At is the errand as it stands at now: one nobody took in time, and a
// run not heard from, stopped, though no write says so yet.
func (e Errand) At(now time.Time) Errand {
	var end time.Time
	switch e.State {
	case rules.ErrandWaiting:
		end = e.Since.Add(MaxErrandWait)
	case rules.ErrandWorking:
		end = e.Heard.Add(MaxErrandSilence)
	default:
		return e
	}
	if now.Before(end) {
		return e
	}
	e.State, e.Since = rules.ErrandStopped, end
	return e
}

// ErrandDraft is one press that gives a task to a bot.
type ErrandDraft struct {
	// ID names the press: the same one again changes nothing.
	ID  string
	Bot string
	// Over is the ID of the task's last move as the assignee saw it.
	Over string
	// Replaces is the ID of the live errand the press takes over, empty
	// where the task has none.
	Replaces string
}

// ErrandStore keeps the errands of tasks. Like [Repository], each call
// is one transaction that answers [ErrNotFound] to whoever is not in the
// task.
type ErrandStore interface {
	ErrandRuns
	ErrandQuestions

	// GiveErrand has a personal bot of owner's do the task id, which
	// names owner as assignee, and begins the task where it is planned.
	// A press made before, and the bot that has the task, change nothing.
	// The caller checks that owner signed in themselves and that the
	// policy service lets them.
	GiveErrand(ctx context.Context, org grn.GRN, owner, id string, d ErrandDraft) (State, error)
	// TakeBackErrand ends the errand of the task id, which names owner as
	// assignee, where it has a live one.
	TakeBackErrand(ctx context.Context, org grn.GRN, owner, id string) error
}
