package task

import (
	"context"
	"time"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The runs of a task's errand: what the owner's PC asks in its session,
// and what a token of a run says of itself (garam ADR-0398; garam-server
// ADR-0467 decision 16). An owner's errands are read across their
// organizations, and only of those whose tasks are moved.

// Sentinel errors of runs.
var (
	ErrUnknownErrand = errorx.New(errorx.KindNotFound, "you have no such errand")
	// ErrErrandState is a run asked for of an errand that does not wait,
	// or a word of a run that is not the one at work.
	ErrErrandState = errorx.New(errorx.KindFailedPrecondition, "the errand does not stand where that can be done")
	// ErrErrandOver is a word of a run whose errand ended.
	ErrErrandOver = errorx.New(errorx.KindFailedPrecondition, "the errand is over")
	// ErrErrandPC is an errand of a bot another PC has.
	ErrErrandPC = errorx.New(errorx.KindFailedPrecondition, "the bot is of another PC")
	// ErrErrandSession is a run asked for in a session that ended.
	ErrErrandSession = errorx.New(errorx.KindUnauthenticated, "no session")
)

// OwnErrand is an errand as its owner has it, with where its task is.
type OwnErrand struct {
	Errand
	Org  grn.GRN
	Task string
	// Clean is whether the errand's last run holds no outside words
	// (ADR-0481).
	Clean bool
	// Conversation is the number of the conversation its last run was
	// in, 0 before the first.
	Conversation int
}

// ErrandTaker is the PC that takes an errand: its ID as its bots'
// records name it, the session it is signed in with, and the thumbprint
// of the key the run's tokens are bound to. Clean is that the PC holds
// no outside words are in what the run begins with.
type ErrandTaker struct {
	PC, Session, Key string
	Clean            bool
	// Goes is asked, in the transaction the run begins in, whether the
	// run may go on in the conversation numbered: whether everybody in
	// the task, who are people, may read all that was read in it.
	// Where unset, every run begins a conversation.
	Goes func(ctx context.Context, tx any, people []string, conversation int) (bool, error)
}

// ErrandRun is a run an errand's PC took.
type ErrandRun struct {
	Errand OwnErrand
	// Conversation is the number of the conversation the task and the
	// bot are in, and Fresh whether this run began it.
	Conversation int
	Fresh        bool
}

// ErrandWord is what a token of a run, or the exchange for one, says of
// itself. Run is zero in an exchange, which asks it.
type ErrandWord struct {
	Owner, Bot, ID string
	Run            int
	Session, Key   string
	// May, where set, is asked in the transaction of a write made in
	// the run, with who is in the task then.
	May ReadCheck
}

// ReadCheck refuses a write of a run where not everybody in its task,
// who are people, may read all that the run has read (garam-server
// ADR-0467 decision 16). tx is the write's transaction, which whoever
// keeps what was read asks in.
type ReadCheck func(ctx context.Context, tx any, people []string) error

// ErrandHeld is a run at work as a write outside the task finds it.
type ErrandHeld struct {
	Task         string
	Conversation int
	// People is who is in the task, and Links what it links.
	People []string
	Links  []Link
	// Bot is the run's bot as it was named and drawn when it was
	// picked.
	Bot ErrandBot
}

// ErrandSigned is who wrote what a run of an errand wrote: its bot, as
// it was named and drawn when it was picked, and whom it wrote it for.
type ErrandSigned struct {
	ID, Owner, Bot string
	Named          ErrandBot
}

// ErrandStop is why a PC says a run ended.
type ErrandStop string

// Why a run ended.
const (
	ErrandFailed ErrandStop = "failed"
	ErrandCutOff ErrandStop = "cut_off"
)

// ErrandClosed is why a task is over for the errand's owner, and since
// when. The empty value is a task that is not.
type ErrandClosed struct {
	Why string
	At  time.Time
}

// Why a task is over for the errand's owner. A task that was deleted
// answers as a page that is gone does.
const (
	ErrandTaskDone  = "done"
	ErrandTaskGone  = "page_gone"
	ErrandOwnerLeft = "left"
)

// ErrandUnreadable is an owner whom the policy service lets read their
// task no more.
const ErrandUnreadable ErrandEnd = "unreadable"

// ErrandBot is a bot as an errand's row keeps it, which is there
// though the bot is gone.
type ErrandBot struct {
	Name string
	Look botlook.Look
}

// ErrandRuns keeps the runs. Whether the policy service lets the owner
// have a bot on the task, the caller asks first.
type ErrandRuns interface {
	// OwnErrand answers one of owner's errands, one that is over too.
	OwnErrand(ctx context.Context, owner, id string) (OwnErrand, error)
	// LiveErrands answers every live errand of owner's, the oldest first.
	LiveErrands(ctx context.Context, owner string) ([]OwnErrand, error)
	// ErrandBots answers, of the bots among ids that had an errand over
	// a task of org, the name and look each was picked with last.
	ErrandBots(ctx context.Context, org grn.GRN, ids []string) (map[string]ErrandBot, error)
	// ErrandsOfPC answers the errands of owner's that wait for a bot of
	// the PC pc or are at work in session, the longest waiting first.
	ErrandsOfPC(ctx context.Context, owner, pc, session string) ([]OwnErrand, error)
	// LastConversation answers the number of the conversation bot's
	// last run on the task was in, 0 before the first.
	LastConversation(ctx context.Context, org grn.GRN, task, bot string) (int, error)
	// TakeErrand begins a run of an errand that waits, on the PC by. The
	// same key again answers the run it began while that is at work.
	TakeErrand(ctx context.Context, owner string, e OwnErrand, by ErrandTaker) (ErrandRun, error)
	// StopErrand ends a run in the session that holds it. Where run is
	// not the last or not at work, or another session holds it, nothing
	// changes.
	StopErrand(ctx context.Context, owner, id, session string, run int, why ErrandStop) error
	// RestartErrand has a stopped errand wait for its PC again, where
	// run is its last. Anything else changes nothing.
	RestartErrand(ctx context.Context, owner string, e OwnErrand, run int) error
	// ErrandClosed answers whether an errand's task is over for its
	// owner.
	ErrandClosed(ctx context.Context, e OwnErrand) (ErrandClosed, error)
	// RunOf answers the number of the errand's run at work for the bot,
	// the session and the key, or a refusal: [ErrUnknownErrand] for one
	// that is no task's of an organization whose tasks are moved.
	RunOf(ctx context.Context, w ErrandWord) (int, error)
	// HearErrand is RunOf for a request made in the run, which counts as
	// a word of its key.
	HearErrand(ctx context.Context, w ErrandWord) (OwnErrand, error)
	// ErrandWaits reports whether an errand of owner's waits for a bot
	// that the PC reporting as runner has.
	ErrandWaits(ctx context.Context, owner, runner string) (bool, error)
	// MarkErrand has outside words be in the errand's run from now on
	// (ADR-0481). Nothing takes that back.
	MarkErrand(ctx context.Context, owner, id string) error
	// EndErrand ends one errand of owner's, where it is live.
	EndErrand(ctx context.Context, owner, id string, why ErrandEnd) error
	// HoldErrandRun holds, in the transaction tx of a write outside the
	// task that the run of w makes, its task and then its errand until
	// that ends, and refuses a run that is not the one at work
	// (garam-server ADR-0467 decision 16). Whatever holds an
	// organization's lock has taken it before.
	HoldErrandRun(ctx context.Context, tx any, org grn.GRN, w ErrandWord) (ErrandHeld, error)
	// SignedErrands answers, of the errands ids of org's tasks, who wrote
	// in each, in the transaction tx where one is given. One that is no
	// task's is not among them.
	SignedErrands(ctx context.Context, tx any, org grn.GRN, ids []string) ([]ErrandSigned, error)
}
