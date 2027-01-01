package task

import (
	"context"
	"slices"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// The refusals of a task beside those of lib/task, which holds its rules.
var (
	// ErrNotFound is a task that is not there and one the caller is not
	// in: the answer is the same.
	ErrNotFound = errorx.NewWithCode(errorx.KindNotFound, "task.unknown", "there is no such task", nil)
	ErrID       = errorx.NewWithCode(errorx.KindAlreadyExists, "task.id", "that ID is not free", nil)
	ErrMoved    = errorx.NewWithCode(errorx.KindAlreadyExists, "task.moved",
		"the task has moved since the move this one names", nil)
	ErrOrg = errorx.NewWithCode(errorx.KindInvalidArgument, "task.org",
		"a task goes to a member or a bot of its organization", nil)
	ErrNoPerson = errorx.NewWithCode(errorx.KindInvalidArgument, "task.no_person",
		"nobody in the task would be a person", nil)
	// ErrMessage is a bot naming somebody the task does not name without
	// the right to message them.
	ErrMessage = errorx.NewWithCode(errorx.KindPermissionDenied, "task.message",
		"a bot brings somebody into a task only where it may message them", nil)
	ErrAnswered = errorx.NewWithCode(errorx.KindAlreadyExists, "task.answered",
		"the question has its answer", nil)
	ErrQuestionWithdrawn = errorx.NewWithCode(errorx.KindAlreadyExists, "task.question_withdrawn",
		"the question was taken back", nil)
	ErrUnknownQuestion = errorx.NewWithCode(errorx.KindNotFound, "task.unknown_question",
		"the task has no such question", nil)
	// ErrOwnerQuestion is a question on a task a bot gives for somebody
	// else: the bot is not in that task, so it could neither take the
	// question back nor read its answer.
	ErrOwnerQuestion = errorx.NewWithCode(errorx.KindInvalidArgument, "task.owner_question",
		"a task a bot gives for somebody else carries no question", nil)
	// ErrNoAsker is a confirmation by somebody who may not chat with the
	// bot that has the task.
	ErrNoAsker = errorx.NewWithReason(errorx.KindPermissionDenied, errorx.Reason{Code: "bot.no_asker"},
		"who confirms a task may chat with its bot")
	// ErrMoving is an organization whose tasks are being moved here.
	ErrMoving = errorx.NewWithCode(errorx.KindUnavailable, "cowork.tasks_moving",
		"the organization's tasks are being moved", nil)
	// errUnreadable is a write to a task that does not open.
	errUnreadable = errorx.NewWithCode(errorx.KindFailedPrecondition, "task.unreadable",
		"the task does not open, so nothing is written over it", nil)
)

// Head is what a task says of itself apart from its text, which is all
// a list opens.
type Head struct {
	Title  string
	Due    string
	Origin string
	rules.Task
}

// Record is a task as it is kept.
type Record struct {
	Org     grn.GRN
	ID      string
	Version int64
	MadeAt  time.Time
	MovedAt time.Time
	DoneAt  *time.Time
	Head    Head
	Text    string
	// Links are what it links, the first added first.
	Links []Link
	// Readers are those added to read beside its parties.
	Readers []string
	// Comments is how many it holds.
	Comments int
	// Outside is whether outside words are in it, its moves and questions
	// among it: each write of one is a write of the task.
	Outside bool
	// Unreadable is a task whose words do not open. Its head and text are
	// then empty, and nothing is written over them.
	Unreadable bool
}

// MoveKind is what a record says happened to a task: one of lib/task's
// moves, or one of a question's.
type MoveKind string

// What happens to a task beside lib/task's moves.
const (
	MovedAssign   = MoveKind(rules.MoveAssign)
	MovedAnswer   = MoveKind("answer")
	MovedWithdraw = MoveKind("withdraw")
)

// Moved is one thing that happened to a task.
type Moved struct {
	ID   string
	Kind MoveKind
	// By is who made it, empty where garam did.
	By string
	// For is the assignee whose errand the bot in By made it on, and
	// Errand that errand's ID, both as a move is taken in.
	For    string
	Errand string
	At     time.Time
	Status rules.Status
	To     string
	Note   string
	// Question is the one the move sent, answered or took back.
	Question string
	// Outside is the mark of its task in a list of them, as a move has
	// none of its own.
	Outside bool
}

// Asked is a question as it was sent, which never changes, and what
// became of it: one answer, or taken back.
type Asked struct {
	ID          string
	By          string
	At          time.Time
	Question    rules.Question
	WithdrawnAt *time.Time
	Answer      *Answered
	// Outside is whether outside words are in the question, whatever its
	// answer says.
	Outside bool
}

// Marked reports whether outside words are in it or in its answer.
func (a Asked) Marked() bool { return a.Outside || a.Answer != nil && a.Answer.Outside }

// Open reports whether nobody answered it or took it back.
func (a Asked) Open() bool { return a.Answer == nil && a.WithdrawnAt == nil }

// Answered is the one answer to a question: a button by its place, or
// words.
type Answered struct {
	Button *int
	Words  string
	By     string
	At     time.Time
	// Outside is whether outside words are in it.
	Outside bool
}

// State is a task with what the rules of a write read of it.
type State struct {
	Record
	// Last is the latest move.
	Last      Moved
	Questions []Asked
	// Errand is the live one, nil where the task has none.
	Errand *Errand
	// People are everybody in the task: those it names, those asked in
	// it, the readers added and the owners of bots among them.
	People []string
	// Persons are those of People who are a person, or a bot that has an
	// owner.
	Persons []string
}

// ErrandState is the state of the task's live errand, empty where it has
// none.
func (s State) ErrandState() rules.ErrandState {
	if s.Errand == nil {
		return ""
	}
	return s.Errand.State
}

// Link is a link to what a service keeps, which gives nobody a right.
type Link struct {
	// Service is the name of the service that keeps it.
	Service string
	// Target is the GRN of the thing, with no locator, and Locator the
	// place in it.
	Target  string
	Locator string
}

// same reports whether o is this link. A task holds one link to a
// target and locator, whatever service is said to keep it.
func (l Link) same(o Link) bool { return l.Target == o.Target && l.Locator == o.Locator }

// String is the link as it is sent.
func (l Link) String() string {
	if l.Locator == "" {
		return l.Target
	}
	return l.Target + "#" + l.Locator
}

// Comment is one comment on a task.
type Comment struct {
	ID string
	By string
	// For is the assignee whose errand the bot in By wrote it on.
	For      string
	At       time.Time
	EditedAt *time.Time
	// Body is empty where it does not open.
	Body string
	// Outside is whether outside words are in it.
	Outside bool
	// Unreadable is a comment that does not open. Nothing is written over
	// it.
	Unreadable bool
	// Draft is the digest of the body it was first sent with.
	Draft string
	// Seq is its place among the task's comments.
	Seq int64
	// Next names the comments after this one in a list of them, though it
	// is deleted since, and tells nothing of how many there are. Empty
	// outside a list.
	Next string
}

// Party is somebody a task may name.
type Party struct {
	ID  string
	Bot bool
	// Owner is a personal bot's owner, empty for any other.
	Owner string
}

// person reports whether a person is behind p.
func (p Party) person() bool { return !p.Bot || p.Owner != "" }

// Actor is who writes: a person, or a bot as itself.
type Actor struct {
	ID  string
	Bot bool
	// Owner is a personal bot's owner.
	Owner string
	// Under is the run of an errand the write is made in, nil for every
	// other. ID is then the errand's owner, whose write the rules read,
	// and the writer kept is the run's bot.
	Under *ErrandWord
	// Messages is that the policy service lets a bot message people.
	Messages bool
	// Admit counts those a bot brings in by one write against its hourly
	// bound, and refuses them all where they pass it. One it counted for
	// this caller is not counted again. Nil counts nothing.
	Admit func(who []string) error
	// Run is the run of the bot that writes, empty for a person and for a
	// bot that names none.
	Run string
	// Starts reports whether each of who may start bot, which a write that
	// words a task asks of those it adds to a run on it. Nil lets nobody.
	Starts func(ctx context.Context, bot string, who []string) (bool, error)
	// Passing says that the write passes a task on because its seat
	// changed hands, in no words of anybody: the runs on it take nobody
	// in, and who gave it is not known.
	Passing bool
}

// Writer is whom a write of a's is kept as made by.
func (a Actor) Writer() string {
	if a.Under != nil {
		return a.Under.Bot
	}
	return a.ID
}

// For is whose errand the write is made on, empty for any other.
func (a Actor) For() string {
	if a.Under != nil {
		return a.ID
	}
	return ""
}

// errandMoves are what a run does with its task (garam ADR-0395
// decision 13): the assignee's four that keep who is in it.
var errandMoves = []rules.Move{rules.MoveProgress, rules.MoveWait, rules.MoveReturn, rules.MoveFinish}

// ErrandMoves reports whether a run may make the move.
func ErrandMoves(m rules.Move) bool { return slices.Contains(errandMoves, m) }

// ErrRunStep is a move a run does not make.
var ErrRunStep = errorx.New(errorx.KindPermissionDenied, "a run does not make this move")

// orgRun reports whether a is a bot its organization runs.
func (a Actor) orgRun() bool { return a.Bot && a.Owner == "" }

// brings reports whether a, a bot, brings who into a task that holds
// people. Its owner and itself are no news.
func (a Actor) brings(who string, people []string) bool {
	return a.Bot && who != a.ID && who != a.Owner && !slices.Contains(people, who)
}

// MayBring refuses a bot that names who, somebody people does not hold,
// without the right to message them.
func (a Actor) MayBring(who string, people []string) error {
	if a.brings(who, people) && !a.Messages {
		return ErrMessage
	}
	return nil
}

// admit counts whom of named the write brings in. It is called once every
// other check of the write has passed, so that a refused write counts
// nothing.
func (a Actor) admit(people []string, named ...string) error {
	var in []string
	for _, who := range named {
		if who != "" && a.brings(who, people) && !slices.Contains(in, who) {
			in = append(in, who)
		}
	}
	if len(in) == 0 || a.Admit == nil {
		return nil
	}
	return a.Admit(in)
}

// The parts of a task a write changes, as its change row names them
// (ADR-0470).
const (
	PartMade        = "made"
	PartTitle       = "title"
	PartText        = "text"
	PartDue         = "due"
	PartAccountable = "accountable"
	PartLinks       = "links"
	PartReaders     = "readers"
	PartMove        = "move"
	PartQuestion    = "question"
	PartAnswer      = "answer"
)

// Change is what one write does to a task. A move has a record; an edit
// has parts and none.
type Change struct {
	// Head is the task's head after the write.
	Head Head
	// Move is the record of a move.
	Move *Moved
	// Ask is the question it sends, and Addressee whom it asks.
	Ask       *rules.Question
	Addressee string
	// Withdrawn are the questions it takes back.
	Withdrawn []string
	// Answer is the answer it keeps to the question Move names.
	Answer *Answered
	// Text is the new text, nil where it stays.
	Text  *string
	Parts []string
	// Draft is the digest of the draft a task was made of, kept with its
	// first move.
	Draft string
}
