package postgres

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// StartMove records that the tasks of org are being moved here. From
// then on [Store.Open] answers [task.ErrMoving].
func (s *Store) StartMove(ctx context.Context, t pgx.Tx, org grn.GRN) error {
	return pgxerr.Classify(db.New(t).StartTasksMove(ctx, org.String()), "start moving tasks", nil, nil)
}

// EndMove opens the tasks of org.
func (s *Store) EndMove(ctx context.Context, t pgx.Tx, org grn.GRN) error {
	return pgxerr.Classify(db.New(t).EndTasksMove(ctx, org.String()), "end moving tasks", nil, nil)
}

// Unopened records a page of org that did not open, which gives no task.
func (s *Store) Unopened(ctx context.Context, t pgx.Tx, org grn.GRN, page string) error {
	id, err := uuid.Parse(page)
	if err != nil {
		return errorx.Wrap(err, "stored page", errorx.KindInternal)
	}
	return pgxerr.Classify(db.New(t).NoteUnopened(ctx, db.NoteUnopenedParams{OrgGrn: org.String(), PageID: uid(id)}),
		"note a page that does not open", nil, nil)
}

// Import keeps a task of org as it was kept before, in the transaction t
// whose keys seal it. A task that is already here is left as it is, so
// a move that stopped is taken up again.
func (s *Store) Import(ctx context.Context, t pgx.Tx, keys seal.PageKeys, org grn.GRN, in task.Incoming) error {
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return errorx.Wrap(err, "stored task", errorx.KindInternal)
	}
	on := onTask{q: db.New(t), key: taskKey{keys: keys, owner: seal.Owner{GRN: org.String()}, org: org, task: id}}
	if err := on.q.KeepMarks(ctx); err != nil {
		return pgxerr.Classify(err, "keep the marks of a moved task", nil, nil)
	}
	version, head, text, err := on.sealTask(ctx, in.Head, in.Text, nil)
	if err != nil {
		return err
	}
	made, err := on.q.TakeInTask(ctx, db.TakeInTaskParams{
		OrgGrn: on.org(), ID: on.id(), MadeAt: at(in.MadeAt), MovedAt: at(in.MovedAt), DoneAt: atOr(in.DoneAt),
		Head: head, Text: text, KeyVersion: version, Outside: mark(in.Outside),
	})
	if err != nil {
		return pgxerr.Classify(err, "move a task", nil, nil)
	}
	if made == 0 {
		return nil
	}
	if err := on.q.TakeInMade(ctx, db.TakeInMadeParams{OrgGrn: on.org(), TaskID: on.id(), At: at(in.MadeAt)}); err != nil {
		return pgxerr.Classify(err, "move a task", nil, nil)
	}
	for _, l := range in.Links {
		if err := on.q.InsertLink(ctx, db.InsertLinkParams{
			OrgGrn: on.org(), TaskID: on.id(), Service: l.Service, Target: l.Target, Locator: l.Locator,
		}); err != nil {
			return pgxerr.Classify(err, "move a task's link", nil, nil)
		}
	}
	if err := on.takeInSaid(ctx, in); err != nil {
		return err
	}
	if in.Held {
		return pgxerr.Classify(on.q.HoldTask(ctx, db.HoldTaskParams{OrgGrn: on.org(), TaskID: on.id()}),
			"hold a moved task", nil, nil)
	}
	return on.takeInPeople(ctx, in)
}

// takeInSaid keeps what was said of a moved task: its questions, then its
// moves, which name them.
func (t onTask) takeInSaid(ctx context.Context, in task.Incoming) error {
	for _, q := range in.Questions {
		id, err := uuid.Parse(q.ID)
		if err != nil {
			return errorx.Wrap(err, "stored question", errorx.KindInternal)
		}
		said := questionSaid{Text: q.Question.Text}
		for _, b := range q.Question.Buttons {
			said.Buttons = append(said.Buttons, buttonSaid(b))
		}
		version, held, err := t.key.seal(ctx, task.ColumnQuestion, id, said)
		if err != nil {
			return err
		}
		if err := t.q.TakeInQuestion(ctx, db.TakeInQuestionParams{
			OrgGrn: t.org(), TaskID: t.id(), ID: uid(id), ByGrn: q.By, At: at(q.At), WithdrawnAt: atOr(q.WithdrawnAt),
			Said: held, KeyVersion: version, Outside: ownWords(q.By),
		}); err != nil {
			return pgxerr.Classify(err, "move a question", nil, nil)
		}
		if q.Answer == nil {
			continue
		}
		version, held, err = t.key.seal(ctx, task.ColumnAnswer, id, answerSaid{Button: q.Answer.Button, Words: q.Answer.Words})
		if err != nil {
			return err
		}
		if err := t.q.TakeInAnswer(ctx, db.TakeInAnswerParams{
			OrgGrn: t.org(), TaskID: t.id(), QuestionID: uid(id), ByGrn: q.Answer.By, At: at(q.Answer.At),
			Said: held, KeyVersion: version, Outside: ownWords(q.Answer.By),
		}); err != nil {
			return pgxerr.Classify(err, "move an answer", nil, nil)
		}
	}
	for _, m := range in.Moves {
		id, err := uuid.Parse(m.ID)
		if err != nil {
			return errorx.Wrap(err, "stored move", errorx.KindInternal)
		}
		version, held, err := t.key.seal(ctx, task.ColumnMove, id, moveSaid{
			Move: string(m.Kind), Status: m.Status, To: m.To, Note: m.Note, Question: m.Question, For: m.For,
		})
		if err != nil {
			return err
		}
		errand, err := uuid.Parse(m.Errand)
		if err := t.q.TakeInMove(ctx, db.TakeInMoveParams{
			OrgGrn: t.org(), TaskID: t.id(), ID: uid(id), ByGrn: pgtype.Text{String: m.By, Valid: m.By != ""},
			ErrandID: pgtype.UUID{Bytes: errand, Valid: err == nil}, At: at(m.At), Said: held, KeyVersion: version,
		}); err != nil {
			return pgxerr.Classify(err, "move a task's move", nil, nil)
		}
	}
	return nil
}

// takeInPeople writes who is in a moved task and what of it came to them.
func (t onTask) takeInPeople(ctx context.Context, in task.Incoming) error {
	left := func(who string) bool { return slices.Contains(in.Left, who) }
	if err := t.keepParties(ctx, slices.DeleteFunc(in.Head.Parties(), left)); err != nil {
		return err
	}
	for _, who := range slices.DeleteFunc(in.Asked(), left) {
		if err := t.q.AddAsked(ctx, db.AddAskedParams{OrgGrn: t.org(), TaskID: t.id(), WhoGrn: who}); err != nil {
			return pgxerr.Classify(err, "keep who is asked", nil, nil)
		}
	}
	link := grn.New(t.key.org.Identifier, "task", t.key.task.String())
	for _, r := range in.Rows {
		of, err := uuid.Parse(r.Move)
		if err != nil {
			return errorx.Wrap(err, "stored move", errorx.KindInternal)
		}
		if err := t.q.TakeInInboxRow(ctx, db.TakeInInboxRowParams{
			OwnerGrn: r.Owner, OrgGrn: t.org(), Link: link.String(), TaskID: t.id(), OfID: uid(of), At: at(r.At),
			ReadAt: atOr(r.ReadAt), Later: atOr(r.Later),
		}); err != nil {
			return pgxerr.Classify(err, "move a row of the Inbox", nil, nil)
		}
	}
	return nil
}

func at(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func atOr(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return at(*t)
}

func mark(outside *bool) pgtype.Bool {
	if outside == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *outside, Valid: true}
}

// ownWords is the mark of words whose mark was not kept: a person's are
// theirs, and any other writer's is not known (ADR-0481).
func ownWords(by string) pgtype.Bool {
	g, err := grn.Parse(by)
	return pgtype.Bool{Valid: err == nil && g.Type == "user"}
}
