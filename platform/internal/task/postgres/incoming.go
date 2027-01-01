package postgres

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/orgservice"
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
	q := db.New(t)
	if err := q.ShutTaskWrites(ctx, org.String()); err != nil {
		return pgxerr.Classify(err, "start moving tasks", nil, nil)
	}
	return pgxerr.Classify(q.StartTasksMove(ctx, org.String()), "start moving tasks", nil, nil)
}

// TasksMoving reports whether the tasks of org are being moved, and
// whether they have been, and holds the start of a move off until the
// transaction t ends.
func (s *Store) TasksMoving(ctx context.Context, t pgx.Tx, org grn.GRN) (moving, moved bool, err error) {
	q := db.New(t)
	if err := q.HoldTaskWrites(ctx, org.String()); err != nil {
		return false, false, pgxerr.Classify(err, "read whether tasks are moved", nil, nil)
	}
	at, err := q.TasksMoved(ctx, org.String())
	if errors.Is(err, pgx.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, pgxerr.Classify(err, "read whether tasks are moved", nil, nil)
	}
	return at != true, at == true, nil
}

// ShutNotices holds off the notices of org until the transaction t ends.
func (s *Store) ShutNotices(ctx context.Context, t pgx.Tx, org grn.GRN) error {
	return pgxerr.Classify(db.New(t).ShutOrgNotices(ctx, org.String()), "move notices", nil, nil)
}

// ShutOwnNotices holds off the notices of no organization until the
// transaction t ends, and reports whether they have moved.
func (s *Store) ShutOwnNotices(ctx context.Context, t pgx.Tx) (bool, error) {
	moved, err := db.New(t).ShutNoticeMove(ctx)
	return moved == true, pgxerr.Classify(err, "move notices", nil, nil)
}

// EndOwnNotices marks the notices of no organization moved.
func (s *Store) EndOwnNotices(ctx context.Context, t pgx.Tx) error {
	return pgxerr.Classify(db.New(t).EndNoticeMove(ctx), "move notices", nil, nil)
}

// ImportNotices keeps the notices of org, zero for none, as rows of the
// Inbox. One who is no longer there is given none.
func (s *Store) ImportNotices(ctx context.Context, t pgx.Tx, org grn.GRN, in []task.IncomingNotice) error {
	of := ""
	if !org.IsZero() {
		of = org.String()
	}
	q := db.New(t)
	for _, n := range in {
		if err := q.TakeInEventRow(ctx, db.TakeInEventRowParams{
			Who: n.Reader, OrgGrn: of, Link: n.Link, Service: orgservice.Cowork, Event: n.Number,
			EventKind: n.Kind, Locator: n.Locator, At: tsOf(n.At), ReadAt: tsOr(n.ReadAt),
		}); err != nil {
			return pgxerr.Classify(err, "move a notice", nil, nil)
		}
	}
	return nil
}

// Moved reports whether the tasks of org are here and open.
func (s *Store) Moved(ctx context.Context, t pgx.Tx, org grn.GRN) (bool, error) {
	moved, err := db.New(t).TasksMoved(ctx, org.String())
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return moved == true, pgxerr.Classify(err, "read whether tasks are moved", nil, nil)
}

// Unmoved answers the organizations whose tasks have not moved.
func (s *Store) Unmoved(ctx context.Context) ([]grn.GRN, error) {
	var out []grn.GRN
	err := s.keys.WithPages(ctx, "read the organizations to move", func(t pgx.Tx, _ seal.PageKeys) error {
		rows, err := db.New(t).UnmovedOrgs(ctx)
		if err != nil {
			return pgxerr.Classify(err, "read the organizations to move", nil, nil)
		}
		out = make([]grn.GRN, len(rows))
		for i, r := range rows {
			if out[i], err = grn.Parse(r); err != nil {
				return errorx.Wrap(err, "stored organization", errorx.KindInternal)
			}
		}
		return nil
	})
	return out, err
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
		OrgGrn: on.org(), ID: on.id(), MadeAt: tsOf(in.MadeAt), MovedAt: tsOf(in.MovedAt), DoneAt: tsOr(in.DoneAt),
		Head: head, Text: text, KeyVersion: version, Outside: mark(in.Outside),
	})
	if err != nil {
		return pgxerr.Classify(err, "move a task", nil, nil)
	}
	if made == 0 {
		return nil
	}
	if err := on.q.TakeInMade(ctx, db.TakeInMadeParams{OrgGrn: on.org(), TaskID: on.id(), At: tsOf(in.MadeAt)}); err != nil {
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
	if err := on.takeInErrands(ctx, in); err != nil {
		return err
	}
	if err := on.takeInAsked(ctx, in); err != nil {
		return err
	}
	if in.Held {
		return pgxerr.Classify(on.q.HoldTask(ctx, db.HoldTaskParams{OrgGrn: on.org(), TaskID: on.id()}),
			"hold a moved task", nil, nil)
	}
	return on.takeInPeople(ctx, in)
}

// takeInAsked keeps what the owners of a moved task's errands were
// asked, each question under the ID it had, which the pages they let
// are held by.
func (t onTask) takeInAsked(ctx context.Context, in task.Incoming) error {
	for _, q := range in.ErrandQuestions {
		id, err := uuid.Parse(q.ID)
		if err != nil {
			return errorx.Wrap(err, "stored question", errorx.KindInternal)
		}
		errand, err := uuid.Parse(q.Errand)
		if err != nil {
			return errorx.Wrap(err, "stored errand", errorx.KindInternal)
		}
		said := errandQuestionSaid{
			Kind: q.Kind, Text: q.Asks.Text, HandedBack: (*handedBackSaid)(q.HandedBack), Many: q.Many,
			Skill: q.Skill, Length: q.Length,
		}
		for _, p := range q.Pages {
			said.Pages = append(said.Pages, pageSaid(p))
		}
		for _, b := range q.Asks.Buttons {
			said.Buttons = append(said.Buttons, buttonSaid(b))
		}
		version, held, err := t.key.seal(ctx, task.ColumnErrandQuestion, id, said)
		if err != nil {
			return err
		}
		// A question is the bot's words, whose mark was not kept.
		if err := t.q.TakeInErrandQuestion(ctx, db.TakeInErrandQuestionParams{
			ID: uid(id), OrgGrn: t.org(), TaskID: t.id(), OwnerGrn: q.Owner, ErrandID: uid(errand),
			Conversation: int32(q.Conversation), At: tsOf(q.At), Said: held, KeyVersion: version,
		}); err != nil {
			return pgxerr.Classify(err, "move what an errand asked", nil, nil)
		}
		if q.Answer == nil {
			continue
		}
		version, held, err = t.key.seal(ctx, task.ColumnErrandAnswer, id,
			errandAnswerSaid{Press: q.Answer.Press, Button: q.Answer.Button, Words: q.Answer.Words})
		if err != nil {
			return err
		}
		// An errand's question is answered by its owner.
		if err := t.q.TakeInErrandAnswer(ctx, db.TakeInErrandAnswerParams{
			QuestionID: uid(id), OrgGrn: t.org(), TaskID: t.id(), At: tsOf(q.Answer.At), Said: held,
			KeyVersion: version, Outside: ownWords(q.Owner),
		}); err != nil {
			return pgxerr.Classify(err, "move an errand's answer", nil, nil)
		}
	}
	return nil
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
			OrgGrn: t.org(), TaskID: t.id(), ID: uid(id), ByGrn: q.By, At: tsOf(q.At), WithdrawnAt: tsOr(q.WithdrawnAt),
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
			OrgGrn: t.org(), TaskID: t.id(), QuestionID: uid(id), ByGrn: q.Answer.By, At: tsOf(q.Answer.At),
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
			ErrandID: pgtype.UUID{Bytes: errand, Valid: err == nil}, At: tsOf(m.At), Said: held, KeyVersion: version,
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
			OwnerGrn: r.Owner, OrgGrn: t.org(), Link: link.String(), TaskID: t.id(), OfID: uid(of), At: tsOf(r.At),
			ReadAt: tsOr(r.ReadAt), Later: tsOr(r.Later),
		}); err != nil {
			return pgxerr.Classify(err, "move a row of the Inbox", nil, nil)
		}
	}
	return nil
}

func tsOf(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func tsOr(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return tsOf(*t)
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
	return pgtype.Bool{Valid: err == nil && g.ServiceType == "user"}
}

// takeInErrands keeps the errands of a moved task and what happened to
// them, in the order it did.
func (t onTask) takeInErrands(ctx context.Context, in task.Incoming) error {
	if len(in.Errands) == 0 && len(in.Events) == 0 {
		return nil
	}
	for _, e := range in.Errands {
		id, err := uuid.Parse(e.ID)
		if err != nil {
			return errorx.Wrap(err, "stored errand", errorx.KindInternal)
		}
		if err := t.q.TakeInErrand(ctx, db.TakeInErrandParams{
			OwnerGrn: e.Owner, ID: uid(id), OrgGrn: t.org(), TaskID: t.id(), BotGrn: e.Bot, BotName: e.BotName,
			BotLook: e.BotLook, State: e.State, Since: tsOf(e.Since), Runs: int32(e.Runs), MadeAt: tsOf(e.MadeAt),
			OverWhy: words(e.OverWhy), SessionID: optionalID(e.Session), RunKey: words(e.RunKey), HeardAt: since(e.Heard),
			Conversation: pgtype.Int4{Int32: int32(e.Conversation), Valid: e.Conversation > 0}, Fresh: e.Fresh,
			StoppedWhy: words(e.StoppedWhy), StartOver: e.StartOver, GoneAt: since(e.GoneAt), LeftAt: since(e.LeftAt),
		}); err != nil {
			return pgxerr.Classify(err, "move an errand", nil, nil)
		}
	}
	if err := t.q.DropErrandEvents(ctx, db.DropErrandEventsParams{OrgGrn: t.org(), TaskID: t.id()}); err != nil {
		return pgxerr.Classify(err, "move what happened to an errand", nil, nil)
	}
	for _, e := range in.Events {
		errand, err := uuid.Parse(e.Errand)
		if err != nil {
			return errorx.Wrap(err, "stored errand", errorx.KindInternal)
		}
		row := db.TakeInErrandEventParams{
			OrgGrn: t.org(), OwnerGrn: e.Owner, ErrandID: uid(errand), TaskID: t.id(), BotGrn: e.Bot, State: e.State,
			Why: words(e.Why), At: tsOf(e.At), SessionID: optionalID(e.Session), LetPage: optionalID(e.LetPage),
			LetReaders: e.LetReaders,
		}
		if e.Run != nil {
			row.Run = pgtype.Int4{Int32: *e.Run, Valid: true}
		}
		if e.LetOpens != nil {
			row.LetOpens = pgtype.Bool{Bool: *e.LetOpens, Valid: true}
		}
		if err := t.q.TakeInErrandEvent(ctx, row); err != nil {
			return pgxerr.Classify(err, "move what happened to an errand", nil, nil)
		}
	}
	return nil
}

func words(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func since(t time.Time) pgtype.Timestamptz {
	if t.IsZero() {
		return pgtype.Timestamptz{}
	}
	return tsOf(t)
}

// optionalID is the ID s, no ID where s is none.
func optionalID(s string) pgtype.UUID {
	id, err := uuid.Parse(s)
	return pgtype.UUID{Bytes: id, Valid: err == nil}
}
