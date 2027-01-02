package task

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	rules "github.com/garamsh/garam/lib/task"
)

// Draft is a task to make.
type Draft struct {
	// ID is drawn by the maker.
	ID     string
	Title  string
	Text   string
	Due    string
	Origin string
	// Assignee is a member, a bot or a seat's address.
	Assignee    string
	Accountable string
	// Helpers are members, bots or the addresses of seats a bot is in
	// (garam ADR-0521).
	Helpers []string
	// MadeIn is the ID of the page it is made in, which its maker writes.
	MadeIn string
	// RequestedBy is the one the maker asks for: the owner a personal bot
	// gives it for, or the one person of the turns an organization's bot
	// holds. Empty is the maker.
	RequestedBy string
	// Asker is the one person whose turns an organization's bot holds,
	// who asked for the task where RequestedBy is empty (ADR-0467
	// decision 10). It is read by the server and never sent, so it is no
	// part of the digest.
	Asker string
	Ask   *rules.Question
	// Links are what it links, which the caller has checked that the
	// maker may read.
	Links []Link
}

// draftSaid is a draft as its digest reads it. A field added later is
// left out where it is empty, so that the digest of a draft without it
// stays what it was.
type draftSaid struct {
	Title       string       `json:"title,omitempty"`
	Text        string       `json:"text,omitempty"`
	Due         string       `json:"due,omitempty"`
	Origin      string       `json:"origin,omitempty"`
	Assignee    string       `json:"assignee,omitempty"`
	Accountable string       `json:"accountable,omitempty"`
	RequestedBy string       `json:"requestedBy,omitempty"`
	Ask         *questionAsk `json:"ask,omitempty"`
	Links       []string     `json:"links,omitempty"`
	Helpers     []string     `json:"helpers,omitempty"`
	MadeIn      string       `json:"madeIn,omitempty"`
}

type (
	questionAsk struct {
		Text    string      `json:"text"`
		Buttons []buttonAsk `json:"buttons,omitempty"`
	}
	buttonAsk struct {
		Label string           `json:"label"`
		Kind  rules.ButtonKind `json:"kind"`
		Note  string           `json:"note,omitempty"`
	}
)

// Digest is what d says, as sent and before anybody it names is looked
// up, apart from its ID. The same draft sent again has the same one.
func (d Draft) Digest() string {
	said := draftSaid{
		Title: d.Title, Text: d.Text, Due: d.Due, Origin: d.Origin,
		Assignee: d.Assignee, Accountable: d.Accountable, RequestedBy: d.RequestedBy,
		Helpers: d.Helpers, MadeIn: d.MadeIn,
	}
	if d.Ask != nil {
		ask := questionAsk{Text: d.Ask.Text}
		for _, b := range d.Ask.Buttons {
			ask.Buttons = append(ask.Buttons, buttonAsk(b))
		}
		said.Ask = &ask
	}
	for _, l := range d.Links {
		said.Links = append(said.Links, l.String())
	}
	// Strings, slices and structs of them alone: it does not fail.
	raw, _ := json.Marshal(said)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// AsMade is the first version of the task by made of d, which is what its
// maker is answered once they are no longer in it: what they sent, and
// nothing written since.
func AsMade(made Record, move Moved, by Actor, d Draft) (State, error) {
	assignee := d.Assignee
	if assignee == "" {
		assignee = by.ID
	}
	// Who asked is what was kept where the draft names nobody: the turn
	// it was read from may be over.
	requested := cmp.Or(d.RequestedBy, made.Head.RequestedBy, by.ID)
	t, err := rules.New(requested, assignee)
	if err != nil {
		return State{}, err
	}
	t.Accountable, t.Helpers = d.Accountable, d.Helpers
	return State{
		Record: Record{
			Org: made.Org, ID: made.ID, Version: 1, MadeAt: made.MadeAt, MovedAt: made.MadeAt,
			Head: Head{Title: d.Title, Due: d.Due, Origin: d.Origin, Task: t}, Text: d.Text,
			Links: d.Links, MadeIn: d.MadeIn,
		},
		Last: Moved{ID: move.ID, Kind: MovedAssign, By: by.ID, At: move.At, Status: t.Status, To: assignee},
	}, nil
}

// Make is the task d says, given by who to assignee. accountable is nil
// where d names none, and helpers are who d.Helpers names.
func Make(d Draft, by Actor, assignee Party, accountable *Party, helpers []Party) (Change, error) {
	if err := rules.CheckTitle(d.Title); err != nil {
		return Change{}, err
	}
	if err := rules.CheckText(d.Text); err != nil {
		return Change{}, err
	}
	if err := rules.CheckDue(d.Due); err != nil {
		return Change{}, err
	}
	if d.Origin != "" {
		if _, err := rules.ParseOrigin(d.Origin); err != nil {
			return Change{}, err
		}
	}
	if err := checkLinks(d.Links); err != nil {
		return Change{}, err
	}
	if err := rules.MoveAssign.CheckSaid("", d.Ask); err != nil {
		return Change{}, err
	}
	if d.Ask != nil && assignee.ID == by.ID {
		return Change{}, rules.ErrTo
	}
	// A person asks for their own task. Who made it is kept unsealed, so
	// its asker shows where the task does not open.
	if !by.Bot && d.RequestedBy != "" && d.RequestedBy != by.ID {
		return Change{}, rules.ErrParty
	}
	requested := d.RequestedBy
	if requested == "" && by.orgRun() {
		requested = d.Asker
	}
	if requested == "" {
		requested = by.ID
	}
	if d.Ask != nil && by.Bot && requested != by.ID {
		return Change{}, ErrOwnerQuestion
	}
	t, err := rules.New(requested, assignee.ID)
	if err != nil {
		return Change{}, err
	}
	if accountable != nil {
		t.Accountable = accountable.ID
	}
	for _, h := range helpers {
		t.Helpers = append(t.Helpers, h.ID)
	}
	if err := t.CheckHelpers(t.Helpers); err != nil {
		return Change{}, err
	}
	if by.orgRun() && requested == by.ID && !assignee.person() && (accountable == nil || !accountable.person()) {
		return Change{}, ErrNoPerson
	}
	// Making a task for oneself or one's owner brings nobody in.
	named := append([]string{assignee.ID, t.Accountable}, t.Helpers...)
	for _, who := range named {
		if who == "" {
			continue
		}
		if err := by.MayBring(who, nil); err != nil {
			return Change{}, err
		}
	}
	out := Change{
		Head:  Head{Title: d.Title, Due: d.Due, Origin: d.Origin, Task: t},
		Move:  &Moved{Kind: MovedAssign, By: by.ID, Status: t.Status, To: assignee.ID},
		Parts: []string{PartMade},
		Draft: d.Digest(),
	}
	if d.Ask != nil {
		out.Ask, out.Addressee = d.Ask, assignee.ID
	}
	if err := by.admit(nil, named...); err != nil {
		return Change{}, err
	}
	return out, nil
}

// Step is one move on a task.
type Step struct {
	Move rules.Move
	// Over is the ID of the last move its maker saw.
	Over string
	// To is whom an assign gives it to and an ask asks.
	To   string
	Note string
	Ask  *rules.Question
}

// CheckMove refuses what by may not do by step, before anybody it names
// is looked up, so that a refusal does not tell who is in the
// organization. None of its refusals turns on whom step.To names being
// there.
func (s State) CheckMove(by Actor, step Step) error {
	if s.Unreadable {
		return errUnreadable
	}
	if err := step.Move.CheckSaid(step.Note, step.Ask); err != nil {
		return err
	}
	if step.Over != s.Last.ID {
		return ErrMoved
	}
	_, err := s.Head.Apply(step.Move, by.ID, step.To)
	return err
}

// Move is what who makes of the task by step. to is who step.To names,
// nil where it names nobody.
func (s State) Move(by Actor, step Step, to *Party) (Change, error) {
	if err := s.CheckMove(by, step); err != nil {
		return Change{}, err
	}
	target := ""
	if to != nil {
		target = to.ID
	}
	was := s.Head.Task
	now, err := was.Apply(step.Move, by.ID, target)
	if err != nil {
		return Change{}, err
	}
	if step.Ask != nil && step.Move == rules.MoveAssign && target == by.ID {
		return Change{}, rules.ErrTo
	}
	out := Change{Head: s.Head, Parts: []string{PartMove}}
	out.Head.Task = now
	out.Move = &Moved{Kind: MoveKind(step.Move), By: by.ID, Status: now.Status, Note: step.Note}
	switch step.Move {
	case rules.MoveAssign:
		out.Move.To = target
	case rules.MoveAsk, rules.MoveReturn:
		out.Move.To = now.Next
		// A helper's question leaves the task as it is and is asked of
		// the assignee (garam ADR-0521).
		if was.Helps(by.ID) {
			out.Move.To = now.Assignee
		}
	}
	if out.Move.To != "" {
		if err := by.MayBring(out.Move.To, s.People); err != nil {
			return Change{}, err
		}
		if by.Bot && !s.keepsPerson(now, to) {
			return Change{}, ErrNoPerson
		}
	}
	if step.Ask != nil {
		out.Ask, out.Addressee = step.Ask, now.Assignee
		if step.Move == rules.MoveAsk {
			out.Addressee = out.Move.To
		}
		out.Parts = append(out.Parts, PartQuestion)
	}
	out.withdraw(was, s.Questions)
	if err := by.admit(s.People, out.Move.To); err != nil {
		return Change{}, err
	}
	return out, nil
}

// keepsPerson reports whether a person is in the task once it is now.
// to is who the move names beside those who were in it.
func (s State) keepsPerson(now rules.Task, to *Party) bool {
	if to != nil && to.ID != now.Assignee && to.person() {
		return true
	}
	return slices.ContainsFunc(now.Parties(), func(who string) bool {
		return slices.Contains(s.Persons, who) || to != nil && to.ID == who && to.person()
	})
}

// withdraw takes back the open questions that the change from was to the
// head's task leaves behind.
func (c *Change) withdraw(was rules.Task, questions []Asked) {
	for _, q := range questions {
		if q.Open() && was.Withdraws(c.Head.Task, q.By) {
			c.Withdrawn = append(c.Withdrawn, q.ID)
		}
	}
	if len(c.Withdrawn) > 0 && !slices.Contains(c.Parts, PartQuestion) {
		c.Parts = append(c.Parts, PartQuestion)
	}
}

func (s State) question(id string) (Asked, error) {
	i := slices.IndexFunc(s.Questions, func(q Asked) bool { return q.ID == id })
	if i < 0 {
		return Asked{}, ErrUnknownQuestion
	}
	return s.Questions[i], nil
}

// Answer is what who's answer to the question id does to the task.
func (s State) Answer(by Actor, id string, button *int, words string) (Change, error) {
	if s.Unreadable {
		return Change{}, errUnreadable
	}
	q, err := s.question(id)
	if err != nil {
		return Change{}, err
	}
	was := s.Head.Task
	switch {
	case q.Answer != nil:
		return Change{}, ErrAnswered
	case q.WithdrawnAt != nil:
		return Change{}, ErrQuestionWithdrawn
	case !was.Answers(by.ID, q.By):
		return Change{}, rules.ErrParty
	}
	if err := q.Question.CheckAnswer(button, words); err != nil {
		return Change{}, err
	}
	now := was
	// The task moves once who has nothing else of it to answer.
	more := slices.ContainsFunc(s.Questions, func(o Asked) bool {
		return o.ID != q.ID && o.Open() && was.Answers(by.ID, o.By)
	})
	if !more {
		if now, err = was.Answered(by.ID, q.By); err != nil {
			return Change{}, err
		}
	}
	out := Change{Head: s.Head, Answer: &Answered{Button: button, Words: words, By: by.ID}, Parts: []string{PartAnswer}}
	out.Head.Task = now
	out.Move = &Moved{Kind: MovedAnswer, By: by.ID, Status: now.Status, Question: id}
	return out, nil
}

// Withdraw is what who's taking the question id back does to the task.
// One taken back already does nothing.
func (s State) Withdraw(by Actor, id string) (Change, error) {
	if s.Unreadable {
		return Change{}, errUnreadable
	}
	q, err := s.question(id)
	if err != nil {
		return Change{}, err
	}
	switch {
	case q.By != by.ID:
		return Change{}, rules.ErrParty
	case q.Answer != nil:
		return Change{}, ErrAnswered
	case q.WithdrawnAt != nil:
		return Change{Head: s.Head}, nil
	}
	out := Change{Head: s.Head, Withdrawn: []string{id}, Parts: []string{PartQuestion}}
	out.Head.Task = s.Head.Withdrawn(by.ID)
	out.Move = &Moved{Kind: MovedWithdraw, By: by.ID, Status: out.Head.Status, Question: id}
	return out, nil
}
