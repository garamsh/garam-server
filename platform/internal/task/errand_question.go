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
	ErrandHandedBack   ErrandAsk = "handed_back"
)

// ErrandHandBack is what a bot did, what is left and why.
type ErrandHandBack struct{ Done, Left, Why string }

// ErrandQuestion is what an errand's owner is asked, as it was then.
type ErrandQuestion struct {
	ID         string
	Kind       ErrandAsk
	Asks       rules.Question
	HandedBack *ErrandHandBack
	At         time.Time
	Answer     *ErrandAnswer
}

// ErrandAnswer is the owner's one answer: a button of garam's own, one
// of the bot's by its place, or words.
type ErrandAnswer struct {
	Press  string
	Button *int
	Words  string
	At     time.Time
}

// Takes refuses an answer that is not one q takes. Garam's own buttons
// answer what no bot of a task asks here.
func (q ErrandQuestion) Takes(a ErrandAnswer) error {
	// One whose words did not open has no kind.
	if q.Kind == "" || a.Press != "" || q.Asks.CheckAnswer(a.Button, a.Words) != nil {
		return ErrErrandAnswer
	}
	return nil
}

// ErrandQuestions keeps what the errands of tasks ask their owners.
type ErrandQuestions interface {
	// AskOwner has the errand of the run w, which is e, wait on its
	// owner, who is asked q. A run that is not the one at work asks
	// nothing.
	AskOwner(ctx context.Context, e OwnErrand, w ErrandWord, q ErrandQuestion) error
	// AnswerOwner keeps the owner's one answer to the question of e,
	// which then waits for its PC again.
	AnswerOwner(ctx context.Context, e OwnErrand, question string, a ErrandAnswer) error
}
