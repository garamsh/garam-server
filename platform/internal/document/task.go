package document

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// A task is a page with an assignee (garam ADR-0377, ADR-0381). The
// page's values are the task; what happened to it, what was asked with
// it and who put it off are kept beside the page, by lib/cowork's rules.

// The limits of the tasks a call answers.
const (
	// TasksPerPage is how many tasks, or moves of one, a list answers.
	TasksPerPage = 100
	// MaxBodyTasks is how many of the tasks a body links are answered.
	MaxBodyTasks = 200
	// MaxDoneTasks is how many done tasks a list of open ones counts.
	MaxDoneTasks = 1000
	// MaxOpenTasks is how many open tasks that name one principal are
	// read, the latest moved first.
	MaxOpenTasks = 2000
	// MaxLater is how far ahead a task is put off.
	MaxLater = 366 * 24 * time.Hour
)

// Sentinel errors of tasks, beside lib/cowork's.
var (
	ErrServerProperty = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.server_property",
		"next, requested_by and origin change by a task's moves alone", nil)
	ErrTaskMoved = errorx.NewWithCode(errorx.KindAlreadyExists, "cowork.task_moved",
		"the task has moved since the move this one names", nil)
	// ErrTasksLeft is an old operation on tasks asked of an organization
	// whose tasks have moved to the base (garam-server ADR-0467
	// decision 21).
	ErrTasksLeft = errorx.NewWithCode(errorx.KindFailedPrecondition, "app.update_needed",
		"tasks have moved: update the app", nil)
	ErrTaskOrg = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.task_org",
		"a task goes to a member or a bot of its organization", nil)
	// ErrTaskUnshared is a task for someone who may not open its page,
	// from someone who may not share it.
	ErrTaskUnshared = errorx.NewWithCode(errorx.KindPermissionDenied, "cowork.task_unshared",
		"whoever the task goes to may not open its page, and you may not share it with them", nil)
	// ErrTaskOrigin is an origin the caller may not read, and one that
	// does not exist: the answer is the same.
	ErrTaskOrigin = errorx.NewWithCode(errorx.KindNotFound, "cowork.origin",
		"there is nothing here of that origin", nil)
	ErrTaskLater = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.task_later",
		"a task is put off until a time to come within a year", nil)
	// ErrForOwner is a task for an owner from a caller who has none.
	ErrForOwner = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.for_owner",
		"only a bot signed in for its owner gives a task for them", nil)
	ErrAnswered = errorx.NewWithCode(errorx.KindAlreadyExists, "cowork.answered",
		"the question has its answer", nil)
	ErrQuestionWithdrawn = errorx.NewWithCode(errorx.KindAlreadyExists, "cowork.question_withdrawn",
		"the question was taken back", nil)
	ErrUnknownQuestion = errorx.NewWithCode(errorx.KindNotFound, "cowork.unknown_question",
		"the page has no such question", nil)
)

// serverProperties are the values a task's moves alone write.
var serverProperties = []string{
	string(cowork.PropertyNext), string(cowork.PropertyRequestedBy), string(cowork.PropertyOrigin),
}

// CheckNamed refuses a write that names a value a task's moves alone
// write, to set it or to clear it, whoever makes it.
func CheckNamed[V any](named map[string]V) error {
	for _, id := range serverProperties {
		if _, ok := named[id]; ok {
			return ErrServerProperty
		}
	}
	return nil
}

// checkDeclared refuses a sheet that declares one of them.
func checkDeclared(sheet *cowork.Sheet) error {
	server := func(d cowork.Definition) bool {
		return slices.Contains(serverProperties, string(d.ID))
	}
	if sheet != nil && (slices.ContainsFunc(sheet.Properties, server) || slices.ContainsFunc(sheet.Own, server)) {
		return ErrServerProperty
	}
	return nil
}

// KeepServer answers next with the values a task's moves alone write as
// held has them: what takes a page back leaves them.
func KeepServer(held, next Properties) Properties {
	out := Properties{}
	for id, raw := range next {
		if !slices.Contains(serverProperties, id) {
			out[id] = raw
		}
	}
	for _, id := range serverProperties {
		if raw, ok := held[id]; ok {
			out[id] = raw
		}
	}
	return out
}

// MoveKind is what a record says happened to a task: one of
// lib/cowork's moves, or one of these.
type MoveKind string

// What happens to a task beside lib/cowork's moves.
const (
	MovedAssign   = MoveKind(cowork.MoveAssign)
	MovedAnswer   = MoveKind("answer")
	MovedWithdraw = MoveKind("withdraw")
	// MovedUnassign and MovedChange are values set in the page's
	// properties or by taking a change back.
	MovedUnassign = MoveKind("unassign")
	MovedChange   = MoveKind("change")
)

// Moved is one thing that happened to a task.
type Moved struct {
	ID   string
	Kind MoveKind
	By   string
	// On is the errand By made it on, nil on any other.
	On     *ErrandAuthor
	At     time.Time
	Status cowork.Status
	To     string
	Note   string
	// Question is the one the move sent, answered or took back.
	Question string
}

// Asked is a question as it was sent, which never changes, and what
// became of it: one answer, or taken back.
type Asked struct {
	ID          string
	Page        string
	Question    cowork.Question
	By          string
	At          time.Time
	WithdrawnAt *time.Time
	Answer      *Answered
}

// Open says whether nobody answered it or took it back.
func (a Asked) Open() bool { return a.Answer == nil && a.WithdrawnAt == nil }

// Answered is the one answer to a question: a button by its place, or
// words.
type Answered struct {
	Button *int
	Words  string
	By     string
	At     time.Time
}

// QuestionLine is where a body draws the question id.
func QuestionLine(id string) string { return "[](question:" + id + ")" }

// WithQuestion is body with the line of the question id at its end.
func WithQuestion(body, id string) string {
	if body = strings.TrimRight(body, "\n"); body == "" {
		return QuestionLine(id) + "\n"
	}
	return body + "\n\n" + QuestionLine(id) + "\n"
}

// TaskOf is what the page's values say of it as a task. One given to
// someone before garam kept who asked for it was asked for by whoever
// made the page.
func TaskOf(n Node) cowork.Task {
	t := valuesOf(n)
	if t.Is() && t.RequestedBy == "" {
		t.RequestedBy = n.Author
	}
	return t
}

func valuesOf(n Node) cowork.Task {
	v := n.Built()
	return cowork.Task{
		Status: cowork.Status(v[cowork.PropertyStatus].String()), Assignee: v[cowork.PropertyAssignee].String(),
		Accountable: v[cowork.PropertyAccountable].String(), Next: v[cowork.PropertyNext].String(),
		RequestedBy: v[cowork.PropertyRequestedBy].String(),
	}
}

// StatusOf is the task's status, planned where the page has none.
func StatusOf(t cowork.Task) cowork.Status { return cmp.Or(t.Status, cowork.StatusPlanned) }

// People are whom the task names, each once.
func People(t cowork.Task) []string {
	out := []string{}
	if !t.Is() {
		return out
	}
	for _, who := range []string{t.Assignee, t.Next, t.RequestedBy, t.Accountable} {
		if who != "" && !slices.Contains(out, who) {
			out = append(out, who)
		}
	}
	slices.Sort(out)
	return out
}

// InboxesOf are whose Inbox the task is in: whoever it names, but for a
// bot that only answers for it, which has nothing to do on it.
func InboxesOf(t cowork.Task) []string {
	return slices.DeleteFunc(People(t), func(who string) bool {
		g, err := grn.Parse(who)
		return err == nil && g.ServiceType == "bot" && who != t.Assignee && who != t.Next && who != t.RequestedBy
	})
}

// with is n with the values of the task t.
func (n Node) with(t cowork.Task) (Node, error) {
	was := valuesOf(n)
	props := Properties{}
	for id, raw := range n.Properties {
		props[id] = raw
	}
	set := func(id cowork.PropertyID, from, to string, v cowork.Value) error {
		if from == to {
			return nil
		}
		if to == "" {
			delete(props, string(id))
			return nil
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return errorx.Wrap(err, "a task's value", errorx.KindInternal)
		}
		props[string(id)] = raw
		return nil
	}
	if t.Status != "" {
		if err := set(cowork.PropertyStatus, string(was.Status), string(t.Status), cowork.StatusValue(t.Status)); err != nil {
			return Node{}, err
		}
	}
	for _, v := range []struct {
		id       cowork.PropertyID
		from, to string
	}{
		{cowork.PropertyAssignee, was.Assignee, t.Assignee},
		{cowork.PropertyNext, was.Next, t.Next},
		{cowork.PropertyRequestedBy, was.RequestedBy, t.RequestedBy},
	} {
		if err := set(v.id, v.from, v.to, cowork.Person(v.to)); err != nil {
			return Node{}, err
		}
	}
	n.Properties = props
	return n, nil
}

// TaskWrite is what a write of a page does to its task: from Was to
// Now, by Move, whose kind is empty where only whom the task names
// changed. Ask is the question the move sends. Given is the move before
// it, where one write gave the task to someone else and then set its
// status.
type TaskWrite struct {
	Was, Now cowork.Task
	Given    *Moved
	Move     Moved
	Ask      *Asked
}

// Written is what a write of the page's values that is no move does to
// its task, nil where that is nothing, and the page as the rule leaves
// it: a status or an assignee set so is recorded as a move, one given
// to someone else follows the rule an assign does, a review waits on
// whoever asked for the task, and the values a move alone writes stay
// as before has them. A status next has of its own, one that is not
// before's or, with status set, that one too, stands after the assign.
// before is nil for a new page.
func Written(before *Node, next Node, status bool) (Node, *TaskWrite, error) {
	var was cowork.Task
	var held Properties
	if before != nil {
		was, held = TaskOf(*before), before.Properties
	}
	next.Properties = KeepServer(held, next.Properties)
	now := valuesOf(next)
	if was.Is() {
		now.RequestedBy = was.RequestedBy
	}
	if !was.Is() && !now.Is() {
		return next, nil, nil
	}
	w := &TaskWrite{Was: was, Now: now}
	if was.Assignee == now.Assignee && StatusOf(was) == StatusOf(now) {
		if slices.Equal(People(was), People(now)) {
			return next, nil, nil
		}
		return next, w, nil
	}
	w.Move = Moved{Kind: MovedChange, By: next.Editor}
	switch {
	case !now.Is():
		w.Move.Kind, now.RequestedBy, now.Next = MovedUnassign, "", ""
	case was.Assignee != now.Assignee:
		w.Move.To = now.Assignee
		if was.Is() {
			said := StatusOf(now)
			from := now
			from.Status, from.Assignee = was.Status, was.Assignee
			var err error
			if now, err = from.Apply(cowork.MoveAssign, next.Editor, now.Assignee); err != nil {
				return Node{}, nil, err
			}
			if (status || said != StatusOf(was)) && said != StatusOf(now) {
				given := w.Move
				given.Status = StatusOf(now)
				w.Given, w.Move = &given, Moved{Kind: MovedChange, By: next.Editor}
				now.Status = said
			}
		} else {
			now.RequestedBy = next.Editor
		}
	}
	switch {
	case !now.Is() || StatusOf(now) != cowork.StatusReview:
		now.Next = ""
	case StatusOf(was) != cowork.StatusReview || was.Assignee != now.Assignee:
		now.Next = now.RequestedBy
	}
	w.Now = now
	next, err := next.with(now)
	return next, w, err
}

// Given is whom a page is shared with, by itself, for the task on it.
// Reach is that of the page, or of the one a new page goes under, when
// who may open it was asked.
type Given struct {
	Shares []ShareDraft
	Reach  string
	// Seat is the address of the seat that was named, "" where none was,
	// and Bot the bot in it when that was asked, "" where it was empty.
	Seat, Bot string
}

// Named is whom the task goes to where to was named: the bot in the seat
// it is the address of, and to itself for every other.
func (g Given) Named(to string) string {
	if g.Bot != "" && to == g.Seat {
		return g.Bot
	}
	return to
}

// Values is values with the assignee in them as Named has it.
func (g Given) Values(values map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	var who string
	raw, ok := values[string(cowork.PropertyAssignee)]
	if g.Bot == "" || !ok || json.Unmarshal(raw, &who) != nil || who != g.Seat {
		return values, nil
	}
	raw, err := json.Marshal(cowork.Person(g.Bot))
	if err != nil {
		return nil, errorx.Wrap(err, "a task's value", errorx.KindInternal)
	}
	out := maps.Clone(values)
	out[string(cowork.PropertyAssignee)] = raw
	return out, nil
}

// TaskDraft is a task to be made.
type TaskDraft struct {
	Page NodeDraft
	// Assignee is whom it is given to, and RequestedBy who asks for it:
	// its maker, or the owner a bot makes it for.
	Assignee, RequestedBy string
	Origin                string
	Ask                   *cowork.Question
	// Listed is who the page is shared with where it stands at the top,
	// reached by them alone.
	Listed []ShareDraft
	// Asker is the person Listed gives the page to manage for having
	// asked in the chat (ADR-0434), empty where its maker or the maker's
	// owner manages it. The write holds them to being active still.
	Asker string
}

// Start is the new page n as the task d says, given by its maker.
func (n Node) Start(d TaskDraft) (Node, *TaskWrite, error) {
	if err := cowork.MoveAssign.CheckSaid("", d.Ask); err != nil {
		return Node{}, nil, err
	}
	if d.Ask != nil && d.Assignee == n.Author {
		return Node{}, nil, cowork.ErrTaskTo
	}
	now, err := cowork.Task{Status: cowork.StatusPlanned, RequestedBy: d.RequestedBy}.Apply(cowork.MoveAssign, n.Author, d.Assignee)
	if err != nil {
		return Node{}, nil, err
	}
	now.Accountable, now.RequestedBy = valuesOf(n).Accountable, d.RequestedBy
	next, err := n.with(now)
	if err != nil {
		return Node{}, nil, err
	}
	if d.Origin != "" {
		if next.Properties[string(cowork.PropertyOrigin)], err = json.Marshal(cowork.Text(d.Origin)); err != nil {
			return Node{}, nil, errorx.Wrap(err, "a task's value", errorx.KindInternal)
		}
	}
	return next, &TaskWrite{Now: now, Move: Moved{Kind: MovedAssign, By: n.Author, To: d.Assignee}}, nil
}

// Asking is n with the line of the question asked with w at the end of
// its body, and w with the question.
func (n Node) Asking(w *TaskWrite, id string, q cowork.Question) (Node, error) {
	w.Ask, w.Move.Question = &Asked{ID: id, Question: q, By: w.Move.By}, id
	if n.Kind != NodePage {
		return n, nil
	}
	n.Body = WithQuestion(n.Body, id)
	return n, BodyOf(n.Kind, n.Body)
}

// TaskStep is one move on a task.
type TaskStep struct {
	Move cowork.Move
	// Over is the ID of the last move its maker saw, "" on a page that
	// is no task.
	Over string
	// From holds whom the open task must still be given to, nil for
	// anybody.
	From []string
	To   string
	Note string
	Ask  *cowork.Question
	// Question is the ID to give the question Ask asks, drawn by the
	// store where it is empty.
	Question string
	Given    Given
}

// Step answers what who makes of the page's task by s, and the page
// after it. last is the ID of the task's last move.
func (n Node) Step(who, last string, s TaskStep) (Node, *TaskWrite, error) {
	if err := s.Move.CheckSaid(s.Note, s.Ask); err != nil {
		return Node{}, nil, err
	}
	if s.Over != last {
		return Node{}, nil, ErrTaskMoved
	}
	was := TaskOf(n)
	if s.From != nil && (was.Status == cowork.StatusDone || !slices.Contains(s.From, was.Assignee)) {
		return Node{}, nil, ErrTaskMoved
	}
	now, err := was.Apply(s.Move, who, s.To)
	if err != nil {
		return Node{}, nil, err
	}
	if s.Ask != nil && s.Move == cowork.MoveAssign && s.To == who {
		return Node{}, nil, cowork.ErrTaskTo
	}
	w := &TaskWrite{Was: was, Now: now, Move: Moved{Kind: MoveKind(s.Move), By: who, Note: s.Note}}
	switch s.Move {
	case cowork.MoveAssign:
		w.Move.To = s.To
	case cowork.MoveAsk, cowork.MoveReturn:
		w.Move.To = now.Next
	}
	n.Editor = who
	next, err := n.with(now)
	return next, w, err
}

// Answer answers what who's answer to q does to the page's task. asked
// are all of its questions.
func (n Node) Answer(who string, q Asked, asked []Asked, button *int, words string) (Node, *TaskWrite, error) {
	was := TaskOf(n)
	switch {
	case q.Answer != nil:
		return Node{}, nil, ErrAnswered
	case q.WithdrawnAt != nil:
		return Node{}, nil, ErrQuestionWithdrawn
	case !was.Answers(who, q.By):
		return Node{}, nil, cowork.ErrTaskParty
	}
	if err := q.Question.CheckAnswer(button, words); err != nil {
		return Node{}, nil, err
	}
	now := was
	if !slices.ContainsFunc(asked, func(o Asked) bool { return o.ID != q.ID && o.Open() && was.Answers(who, o.By) }) {
		var err error
		if now, err = was.Answered(who, q.By); err != nil {
			return Node{}, nil, err
		}
	}
	n.Editor = who
	next, err := n.with(now)
	return next, &TaskWrite{Was: was, Now: now, Move: Moved{Kind: MovedAnswer, By: who, Question: q.ID}}, err
}

// Withdraw answers what who's taking q back does to the page's task,
// nil where it was taken back already.
func (n Node) Withdraw(who string, q Asked) (Node, *TaskWrite, error) {
	switch {
	case q.By != who:
		return Node{}, nil, cowork.ErrTaskParty
	case q.Answer != nil:
		return Node{}, nil, ErrAnswered
	case q.WithdrawnAt != nil:
		return n, nil, nil
	}
	was := TaskOf(n)
	now := was.Withdrawn(who)
	n.Editor = who
	next, err := n.with(now)
	return next, &TaskWrite{Was: was, Now: now, Move: Moved{Kind: MovedWithdraw, By: who, Question: q.ID}}, err
}

// TaskPage is a page with what is kept beside it of its task, as one
// reader has it.
type TaskPage struct {
	Org  grn.GRN
	Node Node
	Task cowork.Task
	// Last is the latest move.
	Last      Moved
	Questions []Asked
	// Later is until when the reader put it off.
	Later  *time.Time
	DoneAt *time.Time
	// Errand is its live errand, nil where it has none.
	Errand *Errand
}

func (p TaskPage) errandState() cowork.ErrandState {
	if p.Errand == nil {
		return ""
	}
	return p.Errand.State
}

// Stage is where the task stands for who, its errand counted in.
func (p TaskPage) Stage(who string) cowork.Stage { return p.Task.ErrandStage(p.errandState(), who) }

// Calls says whether the task calls who, its errand counted in.
func (p TaskPage) Calls(who string) bool {
	return p.Task.ErrandCalls(p.errandState(), who, p.Asks(who))
}

// Asks says whether who has an open question of the task to answer.
func (p TaskPage) Asks(who string) bool {
	return slices.ContainsFunc(p.Questions, func(q Asked) bool { return q.Open() && p.Task.Answers(who, q.By) })
}

// LastAnswered is the question answered last, nil where none was.
func (p TaskPage) LastAnswered() *Asked {
	var out *Asked
	for i, q := range p.Questions {
		if q.Answer != nil && (out == nil || q.Answer.At.After(out.Answer.At)) {
			out = &p.Questions[i]
		}
	}
	return out
}

// TaskPlace is where an open task stands in the order an Inbox lists
// them: by stage, and within one the latest move first.
type TaskPlace struct {
	Stage int
	At    time.Time
	Page  string
}

// Place is where the task stands in who's Inbox.
func (p TaskPage) Place(who string) TaskPlace {
	return TaskPlace{Stage: slices.Index(cowork.Stages, p.Stage(who)), At: p.Last.At, Page: p.Node.ID}
}

// Compare is negative where a is listed before b.
func (a TaskPlace) Compare(b TaskPlace) int {
	return cmp.Or(cmp.Compare(a.Stage, b.Stage), b.At.Compare(a.At), cmp.Compare(a.Page, b.Page))
}

// OrderTasks puts open tasks in the order who's Inbox lists them.
func OrderTasks(tasks []TaskPage, who string) {
	slices.SortFunc(tasks, func(a, b TaskPage) int { return a.Place(who).Compare(b.Place(who)) })
}

// TaskQuery is which tasks that name Who are asked for: the open ones,
// or with Done the done ones, the latest done first, of the time from
// From to To where those are given. Org keeps to one organization.
type TaskQuery struct {
	Who      grn.GRN
	Org      grn.GRN
	Done     bool
	From, To time.Time
	// After is the last of the page before, by when it was done, and Max
	// how many are answered. Both are for the done ones.
	After Cursor
	Max   int
}

// NamedTask is a task by its page alone, nothing of it opened.
type NamedTask struct {
	Org  grn.GRN
	Page string
	// DoneAt is when it was done, zero for an open one.
	DoneAt time.Time
	// MovedAt is when it last moved, for one that Naming answers.
	MovedAt time.Time
}

// Party is someone a page of an organization may name: a member, or a
// bot with its owner, which is zero for one the organization runs
// itself. A seat is named by its address: it answers the bot in it, and
// nobody, a zero ID, while it is empty.
type Party struct {
	ID    grn.GRN
	Owner grn.GRN
	Bot   bool
	Seat  grn.GRN
}

// GivenTask is an open task and whom it is given to.
type GivenTask struct {
	Page, Assignee string
	// Sealed says that whom it is given to does not open, only that it
	// names one of those asked for.
	Sealed bool
}

// TaskStore keeps the tasks: the moves, the questions and the index of
// whom each names. Whether a caller may read or write a page, and who
// has to be given it, the caller asks first.
type TaskStore interface {
	// AssignPage is SetProperties for values that give the page's task to
	// someone, with whom it is shared for that.
	AssignPage(ctx context.Context, org grn.GRN, editor, id string, version int, patch map[string]json.RawMessage, given Given) (Node, error)
	// HoldsOrigin says whether what origin names is there for who to
	// read, a page's permission aside: a message of a chat of theirs or a
	// mail they were sent, or a message or a comment on the page named.
	HoldsOrigin(ctx context.Context, org grn.GRN, who string, origin cowork.Origin) (bool, error)
	// MakeTask makes a page that is a task and gives it to someone.
	MakeTask(ctx context.Context, org grn.GRN, author string, d TaskDraft) (Node, error)
	// MoveTask makes one move.
	MoveTask(ctx context.Context, org grn.GRN, who, id string, s TaskStep) error
	// AnswerQuestion keeps who's answer to a question, once. Where it is
	// not kept for the question's own state, the question is answered as
	// it stands beside the refusal.
	AnswerQuestion(ctx context.Context, org grn.GRN, who, id, question string, button *int, words string) (*Asked, error)
	// WithdrawQuestion takes back a question who asked and nobody
	// answered, and answers as AnswerQuestion does.
	WithdrawQuestion(ctx context.Context, org grn.GRN, who, id, question string) (*Asked, error)
	// DeferTask puts the task off for who, a person, until a time, or
	// where that is zero takes that back.
	DeferTask(ctx context.Context, org grn.GRN, who, id string, until time.Time) error
	// Tasks answers those of the pages ids that are tasks, outside the
	// trash and the bots' memory, in the order of ids, as who has them.
	Tasks(ctx context.Context, org grn.GRN, who string, ids []string) ([]TaskPage, error)
	// Named answers the tasks a query is for in every organization Who
	// is active in, or in one.
	Named(ctx context.Context, q TaskQuery) ([]NamedTask, error)
	// Naming answers the open tasks of org that name one of who, whether
	// given to them or not, the latest move first. It opens no page.
	Naming(ctx context.Context, org grn.GRN, who []string) ([]NamedTask, error)
	// GivenTo answers the open tasks given to one of who, by page after
	// the page named, "" for the first, up to max, 0 for all. One in the
	// trash is not among them, and one that does not open is logged and
	// answered as Sealed.
	GivenTo(ctx context.Context, org grn.GRN, who []string, after string, max int) ([]GivenTask, error)
	// Authors answers who made each of pages, by page.
	Authors(ctx context.Context, org grn.GRN, pages []string) (map[string]string, error)
	// Moves answers up to max of what happened to the task of a page,
	// the latest first, after the move named, "" for the first.
	Moves(ctx context.Context, org grn.GRN, id, after string, max int) ([]Moved, error)
	// Questions answers every question asked on a page, the first first.
	Questions(ctx context.Context, org grn.GRN, id string) ([]Asked, error)
	// Names answers the nickname or the name of each of ids, "" where
	// none is kept.
	Names(ctx context.Context, ids []string) (map[string]string, error)
	// Party answers who id is in the organization, false where a page of
	// it may not name them.
	Party(ctx context.Context, org grn.GRN, id string) (Party, bool, error)
	// Reach answers what decides who reaches the page id, which changes
	// where that does.
	Reach(ctx context.Context, org grn.GRN, id string) (string, error)
	// Reaches is Reach of each of the pages ids.
	Reaches(ctx context.Context, org grn.GRN, ids []string) (map[string]string, error)
}
