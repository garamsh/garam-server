// Package postgres keeps tasks in the base's tables.
package postgres

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// Keys runs a transaction with the keys tasks are sealed under.
type Keys interface {
	WithPages(ctx context.Context, what string, fn func(t pgx.Tx, keys seal.PageKeys) error) error
}

// Store implements task.Repository.
type Store struct{ keys Keys }

var _ task.Repository = (*Store)(nil)

// New constructs the store. keys derive as [seal.Tasks] does.
func New(keys Keys) *Store { return &Store{keys: keys} }

// The unique constraints a task's ID can meet: a task that has it, and
// one that had it.
const (
	takenByTask = "tasks_pkey"
	takenByGone = "task_gone_pkey"
)

func uid(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }

// onTask is one transaction on one task.
type onTask struct {
	q   *db.Queries
	key taskKey
}

func (t onTask) org() string     { return t.key.org.String() }
func (t onTask) id() pgtype.UUID { return uid(t.key.task) }

func (s *Store) within(ctx context.Context, org grn.GRN, id uuid.UUID, what string, fn func(onTask) error) error {
	return s.keys.WithPages(ctx, what, func(tx pgx.Tx, keys seal.PageKeys) error {
		return fn(onTask{q: db.New(tx), key: taskKey{keys: keys, owner: seal.Owner{GRN: org.String()}, org: org, task: id}})
	})
}

// load reads the task under a lock: the writer's where write is set, and
// otherwise one that holds it as it is.
func (t onTask) load(ctx context.Context, write bool) (task.State, error) {
	var row db.LockTaskRow
	var err error
	if write {
		row, err = t.q.LockTask(ctx, db.LockTaskParams{OrgGrn: t.org(), ID: t.id()})
	} else {
		var shared db.ShareTaskRow
		shared, err = t.q.ShareTask(ctx, db.ShareTaskParams{OrgGrn: t.org(), ID: t.id()})
		row = db.LockTaskRow(shared)
	}
	if err != nil {
		return task.State{}, pgxerr.Classify(err, "read a task", task.ErrNotFound, nil)
	}
	out := task.State{Record: task.Record{
		Org: t.key.org, ID: t.key.task.String(), Version: row.Version, MadeAt: row.MadeAt.Time, MovedAt: row.MovedAt.Time,
	}}
	if row.DoneAt.Valid {
		out.DoneAt = &row.DoneAt.Time
	}
	if err := t.words(ctx, &out, row); err != nil {
		return task.State{}, err
	}
	if err := t.people(ctx, &out); err != nil {
		return task.State{}, err
	}
	last, err := t.moves(ctx, pgtype.UUID{}, 1)
	if err != nil {
		return task.State{}, err
	}
	if len(last) > 0 {
		out.Last = last[0]
	}
	out.Questions, err = t.questions(ctx)
	return out, err
}

// words opens the head and the text into s.
func (t onTask) words(ctx context.Context, s *task.State, row db.LockTaskRow) error {
	var head headSaid
	raw, err := t.key.openRaw(ctx, task.ColumnText, t.key.task, row.KeyVersion, row.Text)
	if err == nil {
		s.Text = string(raw)
		err = t.key.open(ctx, task.ColumnHead, t.key.task, row.KeyVersion, row.Head, &head)
	}
	switch {
	case errors.Is(err, seal.ErrSealed):
		s.Unreadable = true
	case err != nil:
		return err
	}
	// A head that did not open left nothing.
	if head.Title == "" {
		s.Unreadable, s.Text = true, ""
		return nil
	}
	s.Head = task.Head{Title: head.Title, Due: head.Due, Origin: head.Origin, Task: rules.Task{
		Status: head.Status, Assignee: head.Assignee, Accountable: head.Accountable,
		Next: head.Next, RequestedBy: head.RequestedBy,
	}}
	return nil
}

// people reads who is in the task into s.
func (t onTask) people(ctx context.Context, s *task.State) error {
	rows, err := t.q.TaskPeople(ctx, db.TaskPeopleParams{OrgGrn: t.org(), TaskID: t.id()})
	if err != nil {
		return pgxerr.Classify(err, "read who is in a task", nil, nil)
	}
	add := func(list []string, who string) []string {
		if slices.Contains(list, who) {
			return list
		}
		return append(list, who)
	}
	for _, r := range rows {
		s.People = add(s.People, r.WhoGrn)
		if r.OwnerGrn != "" {
			s.People = add(s.People, r.OwnerGrn)
			s.Persons = add(add(s.Persons, r.OwnerGrn), r.WhoGrn)
			continue
		}
		who, err := grn.Parse(r.WhoGrn)
		if err != nil {
			return errorx.Wrap(err, "stored task person", errorx.KindInternal)
		}
		if who.ServiceType != "bot" && !contact.IsSeat(who) {
			s.Persons = add(s.Persons, r.WhoGrn)
		}
	}
	return nil
}

// moves answers at most most moves, the latest first, from before the
// move after where it names one.
func (t onTask) moves(ctx context.Context, after pgtype.UUID, most int32) ([]task.Moved, error) {
	rows, err := t.q.ListMoves(ctx, db.ListMovesParams{OrgGrn: t.org(), TaskID: t.id(), After: after, Most: most})
	if err != nil {
		return nil, pgxerr.Classify(err, "read a task's moves", nil, nil)
	}
	out := make([]task.Moved, 0, len(rows))
	for _, r := range rows {
		var said moveSaid
		if err := t.key.open(ctx, task.ColumnMove, r.ID.Bytes, r.KeyVersion, r.Said, &said); err != nil {
			return nil, err
		}
		out = append(out, task.Moved{
			ID: uuid.UUID(r.ID.Bytes).String(), Kind: task.MoveKind(said.Move), By: r.ByGrn.String, At: r.At.Time,
			Status: said.Status, To: said.To, Note: said.Note, Question: said.Question,
		})
	}
	return out, nil
}

// questions answers every question of the task, the first first.
func (t onTask) questions(ctx context.Context) ([]task.Asked, error) {
	rows, err := t.q.ListQuestions(ctx, db.ListQuestionsParams{OrgGrn: t.org(), TaskID: t.id()})
	if err != nil {
		return nil, pgxerr.Classify(err, "read a task's questions", nil, nil)
	}
	out := make([]task.Asked, 0, len(rows))
	for _, r := range rows {
		var said questionSaid
		if err := t.key.open(ctx, task.ColumnQuestion, r.ID.Bytes, r.KeyVersion, r.Said, &said); err != nil {
			return nil, err
		}
		a := task.Asked{ID: uuid.UUID(r.ID.Bytes).String(), By: r.ByGrn, At: r.At.Time, Question: rules.Question{Text: said.Text}}
		for _, b := range said.Buttons {
			a.Question.Buttons = append(a.Question.Buttons, rules.Button(b))
		}
		if r.WithdrawnAt.Valid {
			a.WithdrawnAt = &r.WithdrawnAt.Time
		}
		if r.AnswerBy.Valid {
			var answer answerSaid
			if err := t.key.open(ctx, task.ColumnAnswer, r.ID.Bytes, r.AnswerKeyVersion.Int32, r.AnswerSaid, &answer); err != nil {
				return nil, err
			}
			a.Answer = &task.Answered{Button: answer.Button, Words: answer.Words, By: r.AnswerBy.String, At: r.AnswerAt.Time}
		}
		out = append(out, a)
	}
	return out, nil
}

// sealTask seals the head and the text, both under one key version.
func (t onTask) sealTask(ctx context.Context, head task.Head, text string) (int32, []byte, []byte, error) {
	version, sealedHead, err := t.key.seal(ctx, task.ColumnHead, t.key.task, headSaid{
		Title: head.Title, Due: head.Due, Origin: head.Origin, Status: head.Status, Assignee: head.Assignee,
		Accountable: head.Accountable, Next: head.Next, RequestedBy: head.RequestedBy,
	})
	if err != nil {
		return 0, nil, nil, err
	}
	page, err := t.key.writing(ctx)
	if err != nil {
		return 0, nil, nil, err
	}
	sealedText, err := page.Seal(t.key.place(task.ColumnText, t.key.task), []byte(text))
	if err != nil {
		return 0, nil, nil, err
	}
	return version, sealedHead, sealedText, nil
}

// keep writes what c does beside the task's own row, which the caller
// wrote.
func (t onTask) keep(ctx context.Context, by task.Actor, c task.Change) error {
	move := *c.Move
	if c.Ask != nil {
		id := uuid.New()
		move.Question = id.String()
		said := questionSaid{Text: c.Ask.Text}
		for _, b := range c.Ask.Buttons {
			said.Buttons = append(said.Buttons, buttonSaid(b))
		}
		version, held, err := t.key.seal(ctx, task.ColumnQuestion, id, said)
		if err != nil {
			return err
		}
		if err := t.q.InsertQuestion(ctx, db.InsertQuestionParams{
			OrgGrn: t.org(), TaskID: t.id(), ID: uid(id), ByGrn: by.ID, Said: held, KeyVersion: version,
		}); err != nil {
			return pgxerr.Classify(err, "keep a question", nil, nil)
		}
		if err := t.q.AddAsked(ctx, db.AddAskedParams{OrgGrn: t.org(), TaskID: t.id(), WhoGrn: c.Addressee}); err != nil {
			return pgxerr.Classify(err, "keep who is asked", nil, nil)
		}
	}
	if c.Answer != nil {
		question, err := uuid.Parse(move.Question)
		if err != nil {
			return task.ErrUnknownQuestion
		}
		version, held, err := t.key.seal(ctx, task.ColumnAnswer, question, answerSaid{Button: c.Answer.Button, Words: c.Answer.Words})
		if err != nil {
			return err
		}
		if err := t.q.InsertAnswer(ctx, db.InsertAnswerParams{
			OrgGrn: t.org(), TaskID: t.id(), QuestionID: uid(question), ByGrn: by.ID, Said: held, KeyVersion: version,
		}); err != nil {
			return pgxerr.Classify(err, "keep an answer", nil, task.ErrAnswered)
		}
	}
	if len(c.Withdrawn) > 0 {
		ids := make([]pgtype.UUID, len(c.Withdrawn))
		for i, id := range c.Withdrawn {
			parsed, err := uuid.Parse(id)
			if err != nil {
				return errorx.Wrap(err, "stored question", errorx.KindInternal)
			}
			ids[i] = uid(parsed)
		}
		if err := t.q.WithdrawQuestions(ctx, db.WithdrawQuestionsParams{OrgGrn: t.org(), TaskID: t.id(), Ids: ids}); err != nil {
			return pgxerr.Classify(err, "take back questions", nil, nil)
		}
	}
	if err := t.keepParties(ctx, c.Head.Parties()); err != nil {
		return err
	}
	id := uuid.New()
	version, held, err := t.key.seal(ctx, task.ColumnMove, id, moveSaid{
		Move: string(move.Kind), Status: move.Status, To: move.To, Note: move.Note, Question: move.Question,
	})
	if err != nil {
		return err
	}
	if err := t.q.InsertMove(ctx, db.InsertMoveParams{
		OrgGrn: t.org(), TaskID: t.id(), ID: uid(id), ByGrn: pgtype.Text{String: by.ID, Valid: true},
		Said: held, KeyVersion: version,
	}); err != nil {
		return pgxerr.Classify(err, "keep a move", nil, nil)
	}
	via := "person"
	if by.Bot {
		via = "bot"
	}
	return pgxerr.Classify(t.q.InsertChange(ctx, db.InsertChangeParams{
		OrgGrn: t.org(), ID: t.id(), ByGrn: pgtype.Text{String: by.ID, Valid: true}, Via: via, Parts: c.Parts,
	}), "keep who changed a task", nil, nil)
}

// keepParties writes who the task names now. Those asked and the readers
// stay.
func (t onTask) keepParties(ctx context.Context, parties []string) error {
	if err := t.q.DropFormerParties(ctx, db.DropFormerPartiesParams{OrgGrn: t.org(), TaskID: t.id(), Parties: parties}); err != nil {
		return pgxerr.Classify(err, "keep who is in a task", nil, nil)
	}
	if err := t.q.MarkParties(ctx, db.MarkPartiesParams{OrgGrn: t.org(), TaskID: t.id(), Parties: parties}); err != nil {
		return pgxerr.Classify(err, "keep who is in a task", nil, nil)
	}
	return pgxerr.Classify(t.q.AddParties(ctx, db.AddPartiesParams{OrgGrn: t.org(), TaskID: t.id(), Parties: parties}),
		"keep who is in a task", nil, nil)
}

// party answers whom who names in the organization: a member or an
// active bot, or the bot in the seat who is the address of. An empty
// seat is named by its address.
func (t onTask) party(ctx context.Context, who string) (task.Party, error) {
	g, err := grn.Parse(who)
	if err != nil {
		return task.Party{}, task.ErrOrg
	}
	if contact.IsSeat(g) {
		row, err := t.q.SeatParty(ctx, db.SeatPartyParams{OrgGrn: t.org(), Who: who})
		if err != nil {
			return task.Party{}, pgxerr.Classify(err, "read a seat a task may name", task.ErrOrg, nil)
		}
		if row.BotGrn == "" {
			return task.Party{ID: who, Bot: true}, nil
		}
		return task.Party{ID: row.BotGrn, Bot: true, Owner: row.OwnerGrn}, nil
	}
	row, err := t.q.Party(ctx, db.PartyParams{OrgGrn: t.org(), Who: who})
	if err != nil {
		return task.Party{}, pgxerr.Classify(err, "read whom a task may name", task.ErrOrg, nil)
	}
	return task.Party{ID: row.Grn, Bot: row.Bot, Owner: row.OwnerGrn}, nil
}

// Make implements task.Repository.
func (s *Store) Make(ctx context.Context, org grn.GRN, by task.Actor, d task.Draft) (task.State, error) {
	id, err := uuid.Parse(d.ID)
	if err != nil {
		return task.State{}, task.ErrID
	}
	out, err := s.make(ctx, org, id, by, d)
	// The same draft sent twice at once: the second finds the first's.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == takenByTask {
		out, err = s.make(ctx, org, id, by, d)
	}
	if errors.As(err, &pgErr) && (pgErr.ConstraintName == takenByTask || pgErr.ConstraintName == takenByGone) {
		return task.State{}, task.ErrID
	}
	return out, err
}

func (s *Store) make(ctx context.Context, org grn.GRN, id uuid.UUID, by task.Actor, d task.Draft) (task.State, error) {
	var out task.State
	err := s.within(ctx, org, id, "make a task", func(t onTask) error {
		there, err := t.load(ctx, true)
		if err == nil {
			out = there
			return t.again(ctx, there, by, d)
		}
		if !errors.Is(err, task.ErrNotFound) {
			return err
		}
		d := d
		if d.Assignee == "" {
			d.Assignee = by.ID
		}
		assignee, err := t.party(ctx, d.Assignee)
		if err != nil {
			return err
		}
		var accountable *task.Party
		if d.Accountable != "" {
			p, err := t.party(ctx, d.Accountable)
			if err != nil {
				return err
			}
			accountable = &p
		}
		c, err := task.Make(d, by, assignee, accountable)
		if err != nil {
			return err
		}
		version, head, text, err := t.sealTask(ctx, c.Head, d.Text)
		if err != nil {
			return err
		}
		if err := t.q.InsertTask(ctx, db.InsertTaskParams{
			OrgGrn: t.org(), ID: t.id(), Head: head, Text: text, KeyVersion: version,
		}); err != nil {
			return errorx.Wrap(err, "make a task")
		}
		if err := t.keep(ctx, by, c); err != nil {
			return err
		}
		out, err = t.load(ctx, true)
		return err
	})
	return out, err
}

// again refuses d where the task there is was not made of it by by. A
// task written since no longer says what was sent, so its maker alone
// tells.
func (t onTask) again(ctx context.Context, there task.State, by task.Actor, d task.Draft) error {
	maker, err := t.q.TaskMadeBy(ctx, db.TaskMadeByParams{OrgGrn: t.org(), TaskID: t.id()})
	if err != nil {
		return pgxerr.Classify(err, "read who made a task", task.ErrID, nil)
	}
	if maker != by.ID {
		return task.ErrID
	}
	if there.Version == 1 && (there.Head.Title != d.Title || there.Text != d.Text || there.Head.Due != d.Due) {
		return task.ErrID
	}
	return nil
}

// Read implements task.Repository.
func (s *Store) Read(ctx context.Context, org grn.GRN, viewer, id string) (task.State, error) {
	var out task.State
	err := s.on(ctx, org, id, "read a task", func(t onTask) error {
		var err error
		out, err = t.in(ctx, viewer, false)
		return err
	})
	return out, err
}

// on is within for a task a caller names.
func (s *Store) on(ctx context.Context, org grn.GRN, id, what string, fn func(onTask) error) error {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return task.ErrNotFound
	}
	return s.within(ctx, org, parsed, what, fn)
}

// in loads the task for somebody who is in it, and nobody else.
func (t onTask) in(ctx context.Context, who string, write bool) (task.State, error) {
	out, err := t.load(ctx, write)
	if err != nil {
		return task.State{}, err
	}
	if !slices.Contains(out.People, who) {
		return task.State{}, task.ErrNotFound
	}
	return out, nil
}

// write makes the change fn works out of the task by is in, and answers
// the task after it.
func (s *Store) write(ctx context.Context, org grn.GRN, by task.Actor, id, what string,
	fn func(onTask, task.State) (task.Change, error),
) (task.State, error) {
	var out task.State
	err := s.on(ctx, org, id, what, func(t onTask) error {
		cur, err := t.in(ctx, by.ID, true)
		if err != nil {
			return err
		}
		c, err := fn(t, cur)
		if err != nil {
			return err
		}
		if c.Move == nil {
			out = cur
			return nil
		}
		version, head, text, err := t.sealTask(ctx, c.Head, cur.Text)
		if err != nil {
			return err
		}
		if err := t.q.UpdateTask(ctx, db.UpdateTaskParams{
			OrgGrn: t.org(), ID: t.id(), Head: head, Text: text, KeyVersion: version,
			Done: c.Head.Status == rules.StatusDone,
		}); err != nil {
			return pgxerr.Classify(err, what, nil, nil)
		}
		if err := t.keep(ctx, by, c); err != nil {
			return err
		}
		out, err = t.load(ctx, true)
		return err
	})
	return out, err
}

// Move implements task.Repository.
func (s *Store) Move(ctx context.Context, org grn.GRN, by task.Actor, id string, step task.Step) (task.State, error) {
	return s.write(ctx, org, by, id, "move a task", func(t onTask, cur task.State) (task.Change, error) {
		step := step
		var to *task.Party
		if step.To != "" {
			p, err := t.party(ctx, step.To)
			if err != nil {
				return task.Change{}, err
			}
			to, step.To = &p, p.ID
		}
		return cur.Move(by, step, to)
	})
}

// Answer implements task.Repository.
func (s *Store) Answer(ctx context.Context, org grn.GRN, by task.Actor, id, question string, button *int, words string) (task.State, error) {
	return s.write(ctx, org, by, id, "answer a question", func(_ onTask, cur task.State) (task.Change, error) {
		return cur.Answer(by, question, button, words)
	})
}

// Withdraw implements task.Repository.
func (s *Store) Withdraw(ctx context.Context, org grn.GRN, by task.Actor, id, question string) (task.State, error) {
	return s.write(ctx, org, by, id, "take back a question", func(_ onTask, cur task.State) (task.Change, error) {
		return cur.Withdraw(by, question)
	})
}

// Moves implements task.Repository.
func (s *Store) Moves(ctx context.Context, org grn.GRN, viewer, id, after string, max int) ([]task.Moved, error) {
	var from pgtype.UUID
	if after != "" {
		parsed, err := uuid.Parse(after)
		if err != nil {
			return nil, errorx.New(errorx.KindInvalidArgument, "that is no page of a task's moves")
		}
		from = uid(parsed)
	}
	var out []task.Moved
	err := s.on(ctx, org, id, "read a task's moves", func(t onTask) error {
		if _, err := t.in(ctx, viewer, false); err != nil {
			return err
		}
		var err error
		out, err = t.moves(ctx, from, int32(max))
		return err
	})
	return out, err
}
