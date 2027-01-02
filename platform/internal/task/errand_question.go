package task

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	rules "github.com/garamsh/garam/lib/task"
)

// What an errand's bot asks its owner, and the owner's answer (ADR-0395
// decision 15). Asking ends the run and is no move of the task.

// The refusals of an answer.
var (
	// ErrErrandAnswer is an answer the question does not take.
	ErrErrandAnswer = errorx.NewWithCode(errorx.KindInvalidArgument, "task.errand_answer",
		"the question does not take that answer", nil)
	ErrUnknownErrandQuestion = errorx.New(errorx.KindNotFound, "the errand has no such question")
)

// ErrandAsk is what kind of thing an errand's owner is asked.
type ErrandAsk string

// What an errand's owner is asked of a task.
const (
	ErrandAsksQuestion ErrandAsk = "question"
	// ErrandAsksReaders is garam's own question, and no bot's.
	ErrandAsksReaders ErrandAsk = "readers"
	ErrandHandedBack  ErrandAsk = "handed_back"
	// ErrandAsksRead asks to read a page, and ErrandAsksCopy to copy a
	// skill or the bot's instructions to where it works.
	ErrandAsksRead ErrandAsk = "read"
	ErrandAsksCopy ErrandAsk = "copy"
)

// The buttons of garam's own: the bot goes on with what it read told
// to the task's readers, or begins a new conversation, which has read
// nothing.
const (
	ErrandLet       = "let"
	ErrandStartOver = "start_over"
)

// ErrandPage is a page a question is about, and who would come to read
// what is copied from it: a GRN or another word for readers each.
type ErrandPage struct {
	Page    string
	Readers []string
	// Task is that the entry is of the task's own words, and Page the
	// task's ID, which may be a page's too.
	Task bool
}

// ReadersError is a write refused because not everybody in the task may
// read Pages, which the run has read. Its errand waits on its owner
// from then on, who is asked.
type ReadersError struct {
	Pages []ErrandPage
	// Many is that the pages or their readers are more than the owner
	// is shown, or are not known.
	Many bool
	Err  error
}

func (e *ReadersError) Error() string { return e.Err.Error() }

// Unwrap answers the refusal.
func (e *ReadersError) Unwrap() error { return e.Err }

// ErrandHandBack is what a bot did, what is left and why.
type ErrandHandBack struct{ Done, Left, Why string }

// ErrandQuestion is what an errand's owner is asked, as it was then.
type ErrandQuestion struct {
	ID         string
	Kind       ErrandAsk
	Asks       rules.Question
	HandedBack *ErrandHandBack
	// Skill and Length are of a copy: the skill, empty for the bot's
	// instructions, and how many characters it is.
	Skill  string
	Length int
	// Pages and Many are of readers: see [ReadersError].
	Pages []ErrandPage
	Many  bool
	// NoStartOver is of readers a new conversation would meet too.
	NoStartOver bool
	// Conversation is the one the bot asked in.
	Conversation int
	At           time.Time
	Answer       *ErrandAnswer
}

// ErrandAnswer is the owner's one answer: a button of garam's own, one
// of the bot's by its place, or words.
type ErrandAnswer struct {
	Press  string
	Button *int
	Words  string
	At     time.Time
}

// Takes refuses an answer that is not one q takes. Garam's own
// question is answered by its own buttons alone, a read or a copy is
// let by one or answered in words, and a bot's own takes none.
func (q ErrandQuestion) Takes(a ErrandAnswer) error {
	// One whose words did not open has no kind.
	if q.Kind == "" {
		return ErrErrandAnswer
	}
	if a.Press == "" {
		if q.Kind == ErrandAsksReaders || q.Asks.CheckAnswer(a.Button, nil, a.Words) != nil {
			return ErrErrandAnswer
		}
		return nil
	}
	lets := !q.Many && (q.Kind == ErrandAsksRead || q.Kind == ErrandAsksReaders || q.Kind == ErrandAsksCopy)
	if a.Button != nil || a.Words != "" ||
		(a.Press != ErrandLet || !lets) && (a.Press != ErrandStartOver || q.Kind != ErrandAsksReaders || q.NoStartOver) {
		return ErrErrandAnswer
	}
	return nil
}

// ErrandLetting keeps, in the transaction tx of the owner's answer, the
// pages of q that the errand is let tell its task's readers of.
type ErrandLetting func(ctx context.Context, tx any, q ErrandQuestion) error

// ErrandQuestions keeps what the errands of tasks ask their owners.
type ErrandQuestions interface {
	// AskOwner has the errand of the run w, which is e, wait on its
	// owner, who is asked q. A run that is not the one at work asks
	// nothing.
	AskOwner(ctx context.Context, e OwnErrand, w ErrandWord, q ErrandQuestion) error
	// AnswerOwner keeps the owner's one answer to the question of e,
	// which then waits for its PC again. session is the owner's, and
	// let keeps the pages of an answer that lets the bot have them.
	AnswerOwner(ctx context.Context, e OwnErrand, question, session string, a ErrandAnswer, let ErrandLetting) error
}
