package document

import (
	"context"
	"time"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// An errand is a task its assignee has a personal bot of their own do
// (garam ADR-0398, ADR-0395). The person stays the assignee; the errand
// is kept beside the page and says which bot, and where it stands.

const (
	// MaxErrands is how many live errands a person holds.
	MaxErrands = task.MaxErrands
	// MaxErrandWait is how long an errand waits for its bot's PC. One
	// that waited longer is stopped, by the clock.
	MaxErrandWait = task.MaxErrandWait
	// MaxErrandSilence is how long a run goes on with no word of its
	// key. One that was silent longer is stopped, by the clock.
	MaxErrandSilence = task.MaxErrandSilence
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
	// ErrErrandState is a run asked for of an errand that does not wait,
	// or a word of a run that is not the one at work.
	ErrErrandState = errorx.NewWithCode(errorx.KindFailedPrecondition, "cowork.errand_state",
		"the errand does not stand where that can be done", nil)
	// ErrErrandOver is a word of a run whose errand ended.
	ErrErrandOver = errorx.NewWithCode(errorx.KindFailedPrecondition, "cowork.errand_over",
		"the errand is over", nil)
	// ErrErrandPC is an errand of a bot another PC has.
	ErrErrandPC = errorx.NewWithCode(errorx.KindFailedPrecondition, "bot.other_pc",
		"the bot is of another PC", nil)
	ErrErrands = errorx.New(errorx.KindFailedPrecondition, "your bots have 50 tasks already")
)

// ErrandEnd is why an errand is over.
type ErrandEnd string

// Why the store ends an errand. A page that goes, a bot that goes or is
// switched off and a member who leaves end theirs in the database.
const (
	ErrandReleased   ErrandEnd = "released"
	ErrandReplaced   ErrandEnd = "replaced"
	ErrandReassigned ErrandEnd = "reassigned"
	// ErrandReturned is a task given back to whoever asked for it.
	ErrandReturned ErrandEnd = "returned"
	ErrandDone     ErrandEnd = "done"
	// ErrandUnreadable is an owner who may read the page no more.
	ErrandUnreadable ErrandEnd = "unreadable"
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
	// Bot is the personal bot, and BotName and BotLook its name and its
	// look when it was picked.
	Bot     string
	BotName string
	BotLook botlook.Look
	State   cowork.ErrandState
	Since   time.Time
	// Runs is how many runs it had, so the number of the last.
	Runs int
	// Heard is when the key of the run at work was last heard.
	Heard time.Time
	// Question is the last its owner was asked, nil for none and where
	// it was not read.
	Question *ErrandQuestion
}

// At is the errand as the clock has it at now: one that waited too
// long, or whose run was silent too long, has been stopped since then.
func (e Errand) At(now time.Time) Errand {
	var end time.Time
	switch e.State {
	case cowork.ErrandWaiting:
		end = e.Since.Add(MaxErrandWait)
	case cowork.ErrandWorking:
		end = e.Heard.Add(MaxErrandSilence)
	default:
		return e
	}
	if !now.Before(end) {
		e.State, e.Since = cowork.ErrandStopped, end
	}
	return e
}

// ErrandAuthor is a personal bot that wrote something on an errand, as
// it was named and drawn when it was picked, and whom it wrote it for. OwnerName
// is empty where the reader looks names up.
type ErrandAuthor struct {
	Bot, BotName, Owner, OwnerName string
	BotLook                        botlook.Look
}

// ErrandTaker is the PC that takes an errand: its ID as its bots'
// records name it, the session it is signed in with, and the thumbprint
// of the key the run's tokens are bound to.
type ErrandTaker struct {
	PC, Session, Key string
	// Asked is of each page the conversation has read whether the policy
	// service lets every reader of the task read it. Where one is not
	// covered the run begins a new conversation.
	Asked ErrandAsked
}

// ErrandRun is a run an errand's PC took.
type ErrandRun struct {
	Errand Errand
	// Conversation is the number of the conversation the task and the
	// bot are in, and Fresh whether this run began it.
	Conversation int
	Fresh        bool
}

// ErrandWord is what a token of a run says of itself.
type ErrandWord struct {
	Owner, Bot, ID string
	Run            int
	Session, Key   string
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

// Why a task is over for the errand's owner.
const (
	ErrandTaskDone  = "done"
	ErrandPageGone  = "page_gone"
	ErrandOwnerLeft = "left"
)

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
	// TakeErrand begins a run of an errand that waits, on the PC by. The
	// same key again answers the run it began while that is at work.
	TakeErrand(ctx context.Context, owner string, e Errand, by ErrandTaker) (ErrandRun, error)
	// RunOf answers the number of the run of an errand that is at work
	// for the bot, the session and the key of w, or ErrErrandState.
	RunOf(ctx context.Context, w ErrandWord) (int, error)
	// HearErrand counts a request in a run as a word of its key, and
	// answers the errand. It refuses a run that is not the one at work,
	// and writes down one that was silent too long as stopped. An errand
	// whose task is done or another's, which a garam of before leaves
	// live, it ends and refuses.
	HearErrand(ctx context.Context, w ErrandWord) (Errand, error)
	// Under is the store for a write made in a run of an errand. Each
	// write holds the organization's shares as they are, the task and
	// the errand, and is refused where the run is not the one at work,
	// where w.Target is no page of the errand, and with ErrErrandReaders,
	// which has the errand ask its owner, where a page the conversation
	// read is not covered. What it writes says the errand.
	Under(w ErrandWrite) NodeStore
	// AskOwner has the errand of an Under store ask its owner q, which
	// ends its run. Where q asks for a page, readers is what the policy
	// service answered of it for the readers of the task's page, and nil
	// for one the owner may not read: it is asked for all the same, with
	// nobody named.
	AskOwner(ctx context.Context, org grn.GRN, q ErrandQuestion, readers *ErrandAsked) error
	// ReadErrandQuestions gives the errand of each of tasks what its
	// owner was asked last.
	ReadErrandQuestions(ctx context.Context, org grn.GRN, tasks []TaskPage) error
	// ErrandQuestion answers a question of an errand.
	ErrandQuestion(ctx context.Context, e Errand, id string) (ErrandQuestion, error)
	// AnswerOwner keeps the owner's one answer to a question of their
	// errand, which waits for its PC again. What it lets the bot do is
	// what the question named and no more. Whether the owner may read
	// the pages of what they let, the caller asks first. session is the
	// one they answer in.
	AnswerOwner(ctx context.Context, e Errand, question, session string, a ErrandAnswer) error
	// ReadOnErrand answers which of the pages ids the run of w may read
	// by itself: the task's page, those under it that every reader of the
	// task's page may read and that covered lets through, and those its
	// owner let it read. They are kept as read by its conversation, before
	// they are answered.
	ReadOnErrand(ctx context.Context, w ErrandWord, ids []string, covered func(ids []string) (map[string]bool, error)) (map[string]bool, error)
	// MayReadOnErrand is ReadOnErrand of pages that are not answered yet:
	// it keeps none as read. KeepErrandReads keeps those that are.
	MayReadOnErrand(ctx context.Context, w ErrandWord, ids []string, covered func(ids []string) (map[string]bool, error)) (map[string]bool, error)
	// KeepErrandReads keeps pages as read by the conversation of w's run,
	// and is called before they are answered.
	KeepErrandReads(ctx context.Context, w ErrandWord, ids []string) error
	// MayReadForTask answers which of the pages ids the run t may read
	// by itself: those its task links and those under them that every
	// reader of the task may read and that covered lets through. It keeps
	// none as read: KeepTaskReads keeps those that are answered.
	MayReadForTask(ctx context.Context, t TaskReading, ids []string, covered func(ids []string) (map[string]bool, error)) (map[string]bool, error)
	// KeepTaskReads keeps pages as read by the conversation of t, and is
	// called before they are answered. It reports whether any of them, or
	// a comment on one, bears the mark of outside words.
	KeepTaskReads(ctx context.Context, t TaskReading, ids []string) (marked bool, err error)
	// ErrandStamp is what decides who reads each of the pages ids:
	// their shares and those above them, who is in the organization
	// and in its teams, and with which role, a team's own among them.
	// It is ErrandUnsettled where the policy service has yet to be
	// told of a change to any of that.
	ErrandStamp(ctx context.Context, org grn.GRN, ids []string) (string, error)
	// ErrandRead answers the pages the last conversation of the bot on
	// the task of org has read.
	ErrandRead(ctx context.Context, org grn.GRN, task, bot string) ([]string, error)
	// OrgReaders answers the active members and bots of the
	// organization, max at most.
	OrgReaders(ctx context.Context, org grn.GRN, max int) ([]ErrandReader, error)
	// StopErrand ends a run in the session that holds it. Where run is
	// not the last or not at work, or another session holds it, nothing
	// changes.
	StopErrand(ctx context.Context, owner, id, session string, run int, why ErrandStop) error
	// CheckTaskReads answers, in the transaction tx of a write on a
	// task, the pages the conversation has read that not everybody in
	// the task may, but for those the owner let the errand tell, and who
	// they are. It is [ErrErrandReadMore] where asked, what the policy
	// service answered, is no more of the pages as they are.
	CheckTaskReads(ctx context.Context, tx any, t TaskReading, owner, errand string, asked ErrandAsked) ([]ErrandPage, error)
	// TaskReads answers the pages the conversation of t has read.
	TaskReads(ctx context.Context, t TaskReading) ([]string, error)
	// LetTaskPages keeps, in the transaction tx of the owner's answer,
	// the pages asked named as let, for the readers it named.
	LetTaskPages(ctx context.Context, tx any, t TaskReading, owner, errand, question string, opens bool, pages []ErrandPage) error
	// CountTaskReaders names who of t's readers would come to read what
	// is copied from page, and reports whether it is known: of a page that
	// is not there, or one the policy service has yet to be told of, it is
	// not.
	CountTaskReaders(ctx context.Context, t TaskReading, page string, asked ErrandAsked) (ErrandPage, bool, error)
	// OrgBots is OrgReaders of the bots alone.
	OrgBots(ctx context.Context, org grn.GRN, max int) ([]ErrandReader, error)
	// ReadersAmong is OrgReaders of those of ids alone.
	ReadersAmong(ctx context.Context, org grn.GRN, ids []string) ([]ErrandReader, error)
	// ErrandsOf answers the errands of owner's that wait for a bot of the
	// PC pc or are at work in session, the longest waiting first.
	ErrandsOf(ctx context.Context, owner, pc, session string) ([]Errand, error)
	// LiveErrands answers every live errand of owner's, the oldest first.
	LiveErrands(ctx context.Context, owner string) ([]Errand, error)
	// EndErrand ends one errand of owner's, where it is live.
	EndErrand(ctx context.Context, owner, id string, why ErrandEnd) error
	// ErrandWaits reports whether an errand of owner's waits for a bot
	// that the PC reporting as runner has.
	ErrandWaits(ctx context.Context, owner, runner string) (bool, error)
	// ErrandClosed answers whether an errand's task is over for its
	// owner.
	ErrandClosed(ctx context.Context, e Errand) (ErrandClosed, error)
}
