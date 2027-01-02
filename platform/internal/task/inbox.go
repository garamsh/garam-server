package task

import (
	"crypto/md5"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/directmessage"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// Told are who has a row of their Inbox for the move c makes by by: who
// is given the task, joins it as a helper or is asked of it, whose question is answered, whose
// task is reopened, and on a
// return or a finish whom it goes back to. Every other move makes no
// row, and nobody has one for what they did (ADR-0467 decision 12).
func (s State) Told(by Actor, c Change) []string {
	if c.Move == nil {
		return nil
	}
	now := c.Head
	switch c.Move.Kind {
	case MoveKind(rules.MoveAssign), MoveKind(rules.MoveJoin):
		return others(by, c.Move.To)
	case MoveKind(rules.MoveReopen):
		return others(by, now.Assignee)
	case MoveKind(rules.MoveAsk):
		return others(by, c.Addressee)
	case MovedAnswer:
		q, err := s.question(c.Move.Question)
		if err != nil {
			return nil
		}
		return others(by, q.By)
	case MoveKind(rules.MoveReturn):
		return others(by, now.Next, now.Accountable)
	case MoveKind(rules.MoveFinish):
		return others(by, now.RequestedBy, now.Accountable)
	default:
		return nil
	}
}

// ToldOfComment are who has a row for a comment by writes: every party
// of the task and whoever it mentions.
func (s State) ToldOfComment(by Actor, body string) []string {
	return others(by, append(s.Head.Parties(), rules.Mentions(body)...)...)
}

// ToldOfChange are who may gain a row as by changes a comment to body:
// whoever it mentions now.
func ToldOfChange(by Actor, body string) []string {
	return others(by, rules.Mentions(body)...)
}

// others are whom, each once, without the writer and the empty names.
func others(by Actor, whom ...string) []string {
	var out []string
	for _, who := range whom {
		if who != "" && who != by.ID && !slices.Contains(out, who) {
			out = append(out, who)
		}
	}
	return out
}

// ErrYourTurn refuses to put away a row whose question is still open for
// its reader.
var ErrYourTurn = errorx.NewWithCode(errorx.KindFailedPrecondition, "inbox.your_turn",
	"a row with a question still open for you is not put away", nil)

// Sent is the question the move m sent to somebody, nil where it sent
// none: a move that answers or takes back names one too and sends it to
// nobody.
func (s State) Sent(m Moved) *Asked {
	if m.Question == "" || m.Kind != MoveKind(rules.MoveAsk) && m.Kind != MovedAssign {
		return nil
	}
	for i, q := range s.Questions {
		if q.ID == m.Question {
			return &s.Questions[i]
		}
	}
	return nil
}

// Asks reports whether a question who is to answer is open.
func (s State) Asks(who string) bool {
	return slices.ContainsFunc(s.Questions, func(q Asked) bool { return q.Open() && s.Head.Answers(who, q.By) })
}

// Waits reports whether the row of the move m waits for who: a question
// while it is open for them, and a task given, returned or answered
// while the task is their turn (garam ADR-0475 decision 10). It is read
// from the task as it stands.
func (s State) Waits(who string, m Moved) bool {
	if s.Unreadable {
		return false
	}
	if q := s.Sent(m); q != nil && q.Open() && s.Head.Answers(who, q.By) {
		return true
	}
	switch m.Kind {
	case MovedAssign, MovedAnswer, MoveKind(rules.MoveReturn):
		return s.Head.ErrandCalls(s.ErrandState(), who, s.Asks(who))
	default:
		return false
	}
}

// What a row of the Inbox is of.
const (
	OfMove    = "move"
	OfComment = "comment"
	OfEvent   = "event"
	OfCompany = "company"
	// OfDirect is a message one of the organization sent the reader,
	// which is of no task.
	OfDirect = "direct"
)

// InboxRow is one thing that came to one reader, with what it is of as
// that stands now.
type InboxRow struct {
	ID     string
	At     time.Time
	OfType string
	OfID   string
	Read   bool
	Done   bool
	// Unstarted is a task's row that started no run and still may.
	Unstarted bool
	// Later is until when its reader put it off.
	Later *time.Time
	// Move and Comment are nil where the reader may not read the task,
	// and Comment where it was deleted.
	Move    *Moved
	Comment *Comment
	// Event is set on a row of what a service told, and Company on one of
	// what was done with the organization's data, which are of no task.
	Event   *InboxEvent
	Company *InboxCompany
}

// InboxEvent is what a row of a service's event names: what it says is
// read from the link, by the reader's right.
type InboxEvent struct {
	Number int64
	Kind   string
	// Locator is the place on the link, empty where it has none.
	Locator string
}

// InboxCompany is what was done with an organization's data. By is who
// did it, empty where garam did.
type InboxCompany struct{ What, By string }

// InboxGroup is rows of one link, the newest first: of one task, of
// what a service told, or of what was done with one file of an
// organization's data.
type InboxGroup struct {
	// TaskID is set for a task's rows alone, and Link for every other.
	TaskID string
	Link   string
	// At is when the newest of them came.
	At   time.Time
	Rows []InboxRow
	// Task is nil where the reader is not in it.
	Task *State
}

// InboxListing is which rows of an organization are asked for.
type InboxListing struct {
	Who string
	// Done asks for the rows put away in place of the others, and Unread
	// for those not read alone.
	Done, Unread bool
	// Started keeps to the rows of tasks that started a run or never
	// will, or to those that started none and still may. Nil is both.
	Started *bool
	// Task keeps to the rows of one, which are then paged by row.
	Task string
	// Link keeps to the rows of no task of one, paged by row. It is set
	// beside Task.
	Link string
	// After is the last of the page before, nil at the start: a task, or
	// with Task a row. Max is how many of them are answered.
	After *Place
	Max   int
	// PerTask is the most rows of one task a list of tasks answers.
	PerTask int
}

// InboxPage is what was read of one organization's Inbox.
type InboxPage struct {
	// Groups are by the newest row first. With Task there is at most one.
	Groups []InboxGroup
	// Waiting is how many lines of tasks wait in the reader's turn (garam
	// ADR-0499), and Unread how many rows neither put away nor put off
	// are not read.
	Waiting int
	Unread  int
	// Members are those the rows name as having done something who are
	// members or active bots of the organization.
	Members []string
}

// InboxMarks are the marks to set, those left nil staying as they are.
type InboxMarks struct {
	Read, Done *bool
	// PutOff sets Later, nil taking it back.
	PutOff bool
	Later  *time.Time
	// Unread are the organizations whose tasks the reader may not read,
	// whose rows say nothing of a question, this refusal included.
	Unread []grn.GRN
}

// Key is what the groups of one instant are ordered by, and always a
// UUID: the ID of the thing they are of. A conversation's link ends in a
// person's identifier, so its key is the MD5 of the link instead, which
// ListInboxLinks computes alike.
func (g InboxGroup) Key() string {
	if g.TaskID != "" {
		return g.TaskID
	}
	if directmessage.IsLink(g.Link) {
		return uuid.UUID(md5.Sum([]byte(g.Link))).String()
	}
	return g.Link[strings.LastIndexByte(g.Link, '/')+1:]
}
