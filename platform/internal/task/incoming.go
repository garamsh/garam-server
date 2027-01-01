package task

import (
	"slices"
	"time"

	"github.com/google/uuid"

	rules "github.com/garamsh/garam/lib/task"
)

// Incoming is a task as it comes from where tasks were kept before
// (ADR-0467 decision 17): all of it, with the IDs, writers and times it
// had.
type Incoming struct {
	ID              string
	MadeAt, MovedAt time.Time
	DoneAt          *time.Time
	Head            Head
	Text            string
	// Outside is nil where it is not known, which reads as marked.
	Outside *bool
	// Held is a task nobody may see yet. It is kept with nobody in it.
	Held bool
	// Left are those the task names who are not in it, as they may not
	// read what it was made from.
	Left  []string
	Links []Link
	// Moves and Questions are the first first.
	Moves     []Moved
	Questions []Asked
	// Rows are the rows of the Inbox of it.
	Rows []IncomingRow
	// Errands are those it had, and Events what happened to them, the
	// first first.
	Errands []IncomingErrand
	Events  []IncomingErrandEvent
	// Asked is what their owners were asked, the first first.
	ErrandQuestions []IncomingErrandQuestion
}

// IncomingErrand is an errand as it was kept. A zero time, an empty
// string and a zero conversation are nothing kept.
type IncomingErrand struct {
	ID, Owner, Bot, BotName, State string
	// BotLook is the bot's look as it is stored, nil where none was.
	BotLook                              []byte
	Since, MadeAt, Heard, GoneAt, LeftAt time.Time
	Runs, Conversation                   int
	OverWhy, StoppedWhy, Session, RunKey string
	Fresh, StartOver                     bool
}

// IncomingErrandQuestion is a question of an errand, with its answer.
type IncomingErrandQuestion struct {
	Owner, Errand string
	ErrandQuestion
}

// IncomingErrandEvent is one change of an errand, or what its owner let
// it have.
type IncomingErrandEvent struct {
	Errand, Owner, Bot, State, Why, Session string
	At                                      time.Time
	Run                                     *int32
	LetPage                                 string
	LetOpens                                *bool
	LetReaders                              []string
}

// IncomingNotice is a notice of a mention or a reply as it was kept,
// which becomes a row of the Inbox of an event.
type IncomingNotice struct {
	// Number is one of the numbers events have.
	Number                      int64
	Reader, Kind, Link, Locator string
	At                          time.Time
	ReadAt                      *time.Time
}

// Settle stops every errand at work: no run goes on over the move, and
// its owner starts it again.
func (in *Incoming) Settle(now time.Time) {
	for i, e := range in.Errands {
		if e.State != string(rules.ErrandWorking) {
			continue
		}
		in.Errands[i].State, in.Errands[i].StoppedWhy, in.Errands[i].Since = string(rules.ErrandStopped), stoppedByMove, now
		in.record(in.Errands[i], stoppedByMove, now)
	}
}

// endErrandsOf ends the errands of those left out of the task.
func (in *Incoming) endErrandsOf(left func(who string) bool, now time.Time) {
	for i, e := range in.Errands {
		if e.State == string(rules.ErrandOver) || !left(e.Owner) {
			continue
		}
		in.Errands[i].State, in.Errands[i].OverWhy, in.Errands[i].Since = string(rules.ErrandOver), overByLeaving, now
		in.Errands[i].StoppedWhy = ""
		in.record(in.Errands[i], overByLeaving, now)
	}
}

func (in *Incoming) record(e IncomingErrand, why string, now time.Time) {
	run := int32(e.Runs)
	in.Events = append(in.Events, IncomingErrandEvent{
		Errand: e.ID, Owner: e.Owner, Bot: e.Bot, State: e.State, Why: why, Session: e.Session, At: now, Run: &run,
	})
}

// Why a move stopped or ended an errand, as its row says it.
const (
	stoppedByMove = "cut_off"
	overByLeaving = "left"
)

// IncomingRow is one row of the Inbox: that the move Move came to Owner.
type IncomingRow struct {
	Owner, Move   string
	At            time.Time
	ReadAt, Later *time.Time
}

// Asked answers who was asked a question of the task, each once.
func (in Incoming) Asked() []string {
	var out []string
	for _, m := range in.Moves {
		if (m.Kind == MoveKind(rules.MoveAsk) || m.Kind == MovedAssign) && m.Question != "" && m.To != "" &&
			!slices.Contains(out, m.To) {
			out = append(out, m.To)
		}
	}
	return out
}

// State answers the task as it stands once it is here.
func (in Incoming) State() State {
	return State{Record: Record{ID: in.ID, Head: in.Head}, Questions: in.Questions}
}

// Names answers everybody the task names or asked, each once.
func (in Incoming) Names() []string {
	out := in.Head.Parties()
	for _, who := range in.Asked() {
		if !slices.Contains(out, who) {
			out = append(out, who)
		}
	}
	return out
}

// leftNote says why a task whose assignee may not read it was returned.
const leftNote = "The assignee may not read what this task was made from."

// Keep leaves out of the task those of [Incoming.Names] that may not
// read, so that nobody reads by the move what they could not read before
// it. standIns take the place of a left out asker, in their order, where
// nobody the task names can. A task nobody may read is held.
func (in *Incoming) Keep(may func(who string) bool, standIns []string, now time.Time) {
	for _, who := range in.Names() {
		if !may(who) {
			in.Left = append(in.Left, who)
		}
	}
	// The first of whom that is not left out and is not but.
	first := func(but string, whom ...string) string {
		for _, who := range whom {
			if who != "" && who != but && may(who) {
				return who
			}
		}
		return ""
	}
	assignee, asked, accountable := in.Head.Assignee, in.Head.RequestedBy, in.Head.Accountable
	if asked != "" && slices.Contains(in.Left, asked) {
		in.Head.RequestedBy = first(asked, append([]string{accountable}, standIns...)...)
	}
	if accountable != "" && slices.Contains(in.Left, accountable) {
		in.Head.Accountable = ""
	}
	if assignee != "" && slices.Contains(in.Left, assignee) && in.Head.Status != rules.StatusDone {
		to := first(assignee, append([]string{asked, accountable}, standIns...)...)
		if to == "" {
			in.Held = true
		} else {
			in.Head.Status, in.Head.Next = rules.StatusReview, to
			in.Moves = append(in.Moves, Moved{
				ID: uuid.NewString(), Kind: MoveKind(rules.MoveReturn), At: now, Status: rules.StatusReview,
				To: to, Note: leftNote,
			})
			in.MovedAt = now
		}
	}
	for i, q := range in.Questions {
		addressee := in.addressee(q.ID)
		if q.Open() && addressee != "" && slices.Contains(in.Left, addressee) {
			in.Questions[i].WithdrawnAt = &now
		}
	}
	in.endErrandsOf(func(who string) bool { return !may(who) }, now)
	if !slices.ContainsFunc(in.Names(), may) && !slices.ContainsFunc(standIns, may) {
		in.Held = true
	}
}

// addressee is who was asked the question id.
func (in Incoming) addressee(id string) string {
	for _, m := range in.Moves {
		if m.Question == id && m.To != "" {
			return m.To
		}
	}
	return ""
}

// Turns makes sure each whose turn the task is has a row of the Inbox of
// the move that made it so, put off until when they put it off. came is
// the rows there were, and one made here was read.
func (in *Incoming) Turns(came []IncomingRow, later map[string]time.Time) {
	in.Rows = came
	if in.Held {
		return
	}
	state := in.State()
	for _, who := range in.Names() {
		if slices.Contains(in.Left, who) {
			continue
		}
		for _, m := range slices.Backward(in.Moves) {
			if !state.Waits(who, m) {
				continue
			}
			i := slices.IndexFunc(in.Rows, func(r IncomingRow) bool { return r.Owner == who && r.Move == m.ID })
			if i < 0 {
				at := m.At
				in.Rows = append(in.Rows, IncomingRow{Owner: who, Move: m.ID, At: m.At, ReadAt: &at})
				i = len(in.Rows) - 1
			}
			if until, ok := later[who]; ok {
				in.Rows[i].Later = &until
			}
			break
		}
	}
}
