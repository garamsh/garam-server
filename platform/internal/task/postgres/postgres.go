// Package postgres keeps tasks in the base's tables.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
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
	// SnapshotPages is WithPages in a transaction that only reads, all
	// of it at one instant.
	SnapshotPages(ctx context.Context, what string, fn func(t pgx.Tx, keys seal.PageKeys) error) error
	// WithAllKeys is WithPages with the space keys beside the pages'.
	WithAllKeys(ctx context.Context, what string, fn func(t pgx.Tx, pages seal.PageKeys, keys seal.Keys) error) error
}

// Store implements task.Repository.
type Store struct {
	keys Keys
	// holds are the switches that stop what starts by itself.
	holds botrunpg.Holds
}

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
	tx  pgx.Tx
	q   *db.Queries
	key taskKey
}

func (t onTask) org() string     { return t.key.org.String() }
func (t onTask) id() pgtype.UUID { return uid(t.key.task) }

func (s *Store) within(ctx context.Context, org grn.GRN, id uuid.UUID, what string, fn func(onTask) error) error {
	return s.keys.WithPages(ctx, what, func(tx pgx.Tx, keys seal.PageKeys) error {
		return fn(on(tx, keys, org, id))
	})
}

func on(tx pgx.Tx, keys seal.PageKeys, org grn.GRN, id uuid.UUID) onTask {
	return onTask{tx: tx, q: db.New(tx), key: taskKey{keys: keys, owner: seal.Owner{GRN: org.String()}, org: org, task: id}}
}

// load reads the task under a lock: the writer's where write is set, and
// otherwise one that holds it as it is. Where who is named, who is not in
// the task is refused before any word of it is opened.
func (t onTask) load(ctx context.Context, write bool, who string) (task.State, error) {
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
	return t.read(ctx, row, who)
}

// read answers the task whose row is given, as load does.
func (t onTask) read(ctx context.Context, row db.LockTaskRow, who string) (task.State, error) {
	parts, err := t.of().parts(ctx, []uuid.UUID{t.key.task})
	if err != nil {
		return task.State{}, err
	}
	return t.assemble(ctx, row, parts[t.key.task], who)
}

// taskParts is what is kept of one task beside its row.
type taskParts struct {
	people    []db.TaskPeopleRow
	last      *db.ListMovesRow
	questions []db.ListQuestionsRow
	links     []task.Link
	comments  int
	errand    *task.Errand
	asked     *db.GetTaskErrandQuestionRow
}

// parts reads what is beside the rows of the tasks of ids, one query for
// each kind however many tasks there are.
func (o ofOrg) parts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*taskParts, error) {
	org, of := o.org.String(), make([]pgtype.UUID, len(ids))
	out := make(map[uuid.UUID]*taskParts, len(ids))
	for i, id := range ids {
		of[i], out[id] = uid(id), &taskParts{}
	}
	people, err := o.q.TasksPeople(ctx, db.TasksPeopleParams{OrgGrn: org, Ids: of})
	if err != nil {
		return nil, pgxerr.Classify(err, "read who is in a task", nil, nil)
	}
	for _, r := range people {
		p := out[r.TaskID.Bytes]
		p.people = append(p.people, db.TaskPeopleRow{WhoGrn: r.WhoGrn, Reader: r.Reader, OwnerGrn: r.OwnerGrn})
	}
	moves, err := o.q.LastMoves(ctx, db.LastMovesParams{OrgGrn: org, Ids: of})
	if err != nil {
		return nil, pgxerr.Classify(err, "read a task's moves", nil, nil)
	}
	for _, r := range moves {
		out[r.TaskID.Bytes].last = &db.ListMovesRow{ID: r.ID, ByGrn: r.ByGrn, At: r.At, Said: r.Said, KeyVersion: r.KeyVersion}
	}
	questions, err := o.q.ListQuestions(ctx, db.ListQuestionsParams{OrgGrn: org, Ids: of})
	if err != nil {
		return nil, pgxerr.Classify(err, "read a task's questions", nil, nil)
	}
	for _, r := range questions {
		p := out[r.TaskID.Bytes]
		p.questions = append(p.questions, r)
	}
	links, err := o.q.ListLinks(ctx, db.ListLinksParams{OrgGrn: org, Ids: of})
	if err != nil {
		return nil, pgxerr.Classify(err, "read a task's links", nil, nil)
	}
	for _, l := range links {
		p := out[l.TaskID.Bytes]
		p.links = append(p.links, task.Link{Service: l.Service, Target: l.Target, Locator: l.Locator})
	}
	comments, err := o.q.CountComments(ctx, db.CountCommentsParams{OrgGrn: org, Ids: of})
	if err != nil {
		return nil, pgxerr.Classify(err, "count a task's comments", nil, nil)
	}
	for _, c := range comments {
		out[c.TaskID.Bytes].comments = int(c.Comments)
	}
	errands, err := o.errands(ctx, of)
	if err != nil {
		return nil, err
	}
	for id, e := range errands {
		out[id].errand = e
	}
	asked, err := o.q.LastTaskErrandQuestions(ctx, db.LastTaskErrandQuestionsParams{OrgGrn: org, Ids: of})
	if err != nil {
		return nil, pgxerr.Classify(err, "read what the errands' owners are asked", nil, nil)
	}
	for _, r := range asked {
		row := db.GetTaskErrandQuestionRow(r)
		out[r.TaskID.Bytes].asked = &row
	}
	return out, nil
}

// assemble opens the task of row and parts. Where who is named, who is
// not in the task is refused before any word of it is opened.
func (t onTask) assemble(ctx context.Context, row db.LockTaskRow, parts *taskParts, who string) (task.State, error) {
	out := task.State{Record: task.Record{
		Org: t.key.org, ID: t.key.task.String(), Version: row.Version, MadeAt: row.MadeAt.Time, MovedAt: row.MovedAt.Time, Outside: row.Outside,
	}}
	if row.DoneAt.Valid {
		out.DoneAt = &row.DoneAt.Time
	}
	if row.MadeIn.Valid {
		out.MadeIn = uuid.UUID(row.MadeIn.Bytes).String()
	}
	if err := addPeople(&out, parts.people); err != nil {
		return task.State{}, err
	}
	if who != "" && !slices.Contains(out.People, who) {
		return task.State{}, task.ErrNotFound
	}
	if err := t.words(ctx, &out, row); err != nil {
		return task.State{}, err
	}
	if parts.last != nil {
		last, err := t.moved(ctx, *parts.last)
		if err != nil {
			return task.State{}, err
		}
		out.Last = last
	}
	var err error
	if out.Questions, err = t.questions(ctx, parts.questions); err != nil {
		return task.State{}, err
	}
	out.Links, out.Comments, out.Errand = parts.links, parts.comments, parts.errand
	if out.Errand != nil && parts.asked != nil {
		asked, err := t.errandQuestion(ctx, *parts.asked)
		if err != nil {
			return task.State{}, err
		}
		// One whose words do not open is not said to be asked.
		if asked.Kind != "" {
			out.Errand.Question = &asked
		}
	}
	return out, nil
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
	s.Head = head.head()
	return nil
}

// head is what a sealed head says of a task.
func (h headSaid) head() task.Head {
	return task.Head{Title: h.Title, Due: h.Due, Origin: h.Origin, Task: rules.Task{
		Status: h.Status, Assignee: h.Assignee, Accountable: h.Accountable,
		Next: h.Next, RequestedBy: h.RequestedBy, Helpers: h.Helpers,
	}}
}

// people reads who is in the task into s.
func (t onTask) people(ctx context.Context, s *task.State) error {
	rows, err := t.q.TaskPeople(ctx, db.TaskPeopleParams{OrgGrn: t.org(), TaskID: t.id()})
	if err != nil {
		return pgxerr.Classify(err, "read who is in a task", nil, nil)
	}
	return addPeople(s, rows)
}

// addPeople puts who rows name into s.
func addPeople(s *task.State, rows []db.TaskPeopleRow) error {
	add := func(list []string, who string) []string {
		if slices.Contains(list, who) {
			return list
		}
		return append(list, who)
	}
	for _, r := range rows {
		s.People = add(s.People, r.WhoGrn)
		if r.Reader {
			s.Readers = append(s.Readers, r.WhoGrn)
		}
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
		m, err := t.moved(ctx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// moved opens what one move says.
func (t onTask) moved(ctx context.Context, r db.ListMovesRow) (task.Moved, error) {
	var said moveSaid
	if err := t.key.open(ctx, task.ColumnMove, r.ID.Bytes, r.KeyVersion, r.Said, &said); err != nil {
		return task.Moved{}, err
	}
	return task.Moved{
		ID: uuid.UUID(r.ID.Bytes).String(), Kind: task.MoveKind(said.Move), By: r.ByGrn.String, For: said.For, At: r.At.Time,
		Status: said.Status, To: said.To, Note: said.Note, Question: said.Question,
	}, nil
}

// questions opens the questions of rows.
func (t onTask) questions(ctx context.Context, rows []db.ListQuestionsRow) ([]task.Asked, error) {
	out := make([]task.Asked, 0, len(rows))
	for _, r := range rows {
		var said questionSaid
		if err := t.key.open(ctx, task.ColumnQuestion, r.ID.Bytes, r.KeyVersion, r.Said, &said); err != nil {
			return nil, err
		}
		a := task.Asked{ID: uuid.UUID(r.ID.Bytes).String(), By: r.ByGrn, At: r.At.Time, Question: rules.Question{Text: said.Text}, Outside: r.Outside}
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
			a.Answer = &task.Answered{Button: answer.Button, Words: answer.Words, By: r.AnswerBy.String, At: r.AnswerAt.Time, Outside: r.AnswerOutside}
		}
		out = append(out, a)
	}
	return out, nil
}

// headKept is the head the task is kept with, field by field.
func (t onTask) headKept(ctx context.Context) (map[string]json.RawMessage, error) {
	row, err := t.q.ShareTask(ctx, db.ShareTaskParams{OrgGrn: t.org(), ID: t.id()})
	if err != nil {
		return nil, pgxerr.Classify(err, "read a task", task.ErrNotFound, nil)
	}
	var kept map[string]json.RawMessage
	return kept, t.key.open(ctx, task.ColumnHead, t.key.task, row.KeyVersion, row.Head, &kept)
}

// sealTask seals the head and the text, both under one key version. kept
// is the head there was, nil for a new task.
func (t onTask) sealTask(ctx context.Context, head task.Head, text string, kept map[string]json.RawMessage) (int32, []byte, []byte, error) {
	said, err := keeping(headSaid{
		Title: head.Title, Due: head.Due, Origin: head.Origin, Status: head.Status, Assignee: head.Assignee,
		Accountable: head.Accountable, Next: head.Next, RequestedBy: head.RequestedBy,
		Helpers: head.Helpers,
	}, kept)
	if err != nil {
		return 0, nil, nil, err
	}
	version, sealedHead, err := t.key.seal(ctx, task.ColumnHead, t.key.task, said)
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
func (t onTask) keep(ctx context.Context, by task.Actor, c task.Change, told []string) error {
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
	parts, err := t.keepPeople(ctx, c)
	if err != nil {
		return err
	}
	id := uuid.New()
	version, held, err := t.key.seal(ctx, task.ColumnMove, id, moveSaid{
		Move: string(move.Kind), Status: move.Status, To: move.To, Note: move.Note, Question: move.Question, Draft: c.Draft,
		For: by.For(),
	})
	if err != nil {
		return err
	}
	if err := t.q.InsertMove(ctx, db.InsertMoveParams{
		OrgGrn: t.org(), TaskID: t.id(), ID: uid(id), ByGrn: writerOf(by),
		ErrandID: errandID(by), Said: held, KeyVersion: version,
	}); err != nil {
		return pgxerr.Classify(err, "keep a move", nil, nil)
	}
	if err := t.tell(ctx, "move", id, told); err != nil {
		return err
	}
	// Who reopens it or asks in it writes to it too (garam ADR-0481
	// decision 8).
	asking := move.Kind == task.MovedAssign || move.Kind == task.MoveKind(rules.MoveReopen) || move.Question != ""
	return t.changed(ctx, by, parts, asking)
}

// writerOf is who a write of by's is kept as made by, none for garam.
func writerOf(by task.Actor) pgtype.Text {
	return pgtype.Text{String: by.Writer(), Valid: by.Writer() != ""}
}

// errandID is the errand a write is made in, none for any other.
func errandID(by task.Actor) pgtype.UUID {
	if by.Under == nil {
		return pgtype.UUID{}
	}
	id, err := uuid.Parse(by.Under.ID)
	return pgtype.UUID{Bytes: id, Valid: err == nil}
}

// changed keeps who wrote which parts to make the task's version, and
// for whom, and has the runs on the task take in those whose words or
// giving it is. asking is that the write gives the task to somebody,
// reopens it or asks in it.
func (t onTask) changed(ctx context.Context, by task.Actor, parts []string, asking bool) error {
	via := "person"
	if by.Bot {
		via = "bot"
	}
	if by.Under != nil {
		via = "errand"
	}
	writer := writerOf(by)
	var askers, askedFor []string
	// A row of garam's names nobody, so whoever confirmed the change of
	// hands is not read as who gave the task.
	if by.Passing {
		via, writer = "garam", pgtype.Text{}
	} else {
		var err error
		if askers, askedFor, err = t.askedFor(ctx, by); err != nil {
			return err
		}
	}
	asks := []string{task.PartTitle, task.PartText, task.PartDue, task.PartLinks, task.PartAnswer}
	if !by.Passing && (asking || slices.ContainsFunc(parts, func(p string) bool { return slices.Contains(asks, p) })) {
		if err := botrunpg.AskOnTask(ctx, t.tx, botrunpg.Writing{
			Org: t.org(), Task: t.key.task, Askers: askers, Starts: by.Starts,
		}); err != nil {
			return err
		}
	}
	words := []string{task.PartTitle, task.PartText, task.PartDue, task.PartLinks}
	if !slices.ContainsFunc(parts, func(p string) bool { return !slices.Contains(words, p) }) {
		merged, err := t.q.MergeChange(ctx, db.MergeChangeParams{
			OrgGrn: t.org(), ID: t.id(), ByGrn: writer, Via: via, Parts: parts, AskedFor: askedFor,
		})
		if err != nil || merged > 0 {
			return pgxerr.Classify(err, "keep who changed a task", nil, nil)
		}
	}
	return pgxerr.Classify(t.q.InsertChange(ctx, db.InsertChangeParams{
		OrgGrn: t.org(), ID: t.id(), ByGrn: writer, Via: via, ErrandID: errandID(by), Parts: parts, AskedFor: askedFor,
	}), "keep who changed a task", nil, nil)
}

// askedFor is everybody a write of by is made for (garam ADR-0481
// decision 8), and what its change row keeps of them: a person's own
// write is for them, which the row's writer says, and a bot's is for
// itself, its owner and who asked in its run. Both are nil where that is
// not known: a bot that names no run, or one nobody is known to have
// asked in.
func (t onTask) askedFor(ctx context.Context, by task.Actor) (askers, kept []string, err error) {
	// A run of an errand is its owner's asking, and its bot writes.
	if by.Under != nil {
		askers = []string{by.ID, by.Under.Bot}
		slices.Sort(askers)
		return askers, askers, nil
	}
	if !by.Bot {
		return []string{by.ID}, nil, nil
	}
	asked, err := botrunpg.AskedIn(ctx, t.tx, by.Run, by.ID)
	if err != nil || len(asked) == 0 {
		return nil, nil, err
	}
	askers = append(asked, by.ID)
	if by.Owner != "" {
		askers = append(askers, by.Owner)
	}
	slices.Sort(askers)
	askers = slices.Compact(askers)
	return askers, askers, nil
}

// tell writes a row of the Inbox of each of whom for the move or the
// comment of, in the transaction that keeps it.
func (t onTask) tell(ctx context.Context, ofType string, of uuid.UUID, whom []string) error {
	if len(whom) == 0 {
		return nil
	}
	// The one link all rows of a task are of; an organization's ID is
	// the organization segment of what is beneath it.
	link := grn.New(t.key.org.Identifier, "task", t.key.task.String())
	return pgxerr.Classify(t.q.AddInboxRows(ctx, db.AddInboxRowsParams{
		OrgGrn: t.org(), Link: link.String(), TaskID: t.id(), OfType: ofType, OfID: uid(of), Whom: whom,
	}), "tell of a task", nil, nil)
}

// keepPeople writes who is in the task once c is made, takes back the
// open questions of those it leaves out, and answers the parts c changes
// with that. Who is out of the task is told nothing of it, and an answer
// to their question would give it back to them.
func (t onTask) keepPeople(ctx context.Context, c task.Change) ([]string, error) {
	if err := t.keepParties(ctx, c.Head.Parties()); err != nil {
		return nil, err
	}
	gone, err := t.q.WithdrawQuestionsOfGone(ctx, db.WithdrawQuestionsOfGoneParams{OrgGrn: t.org(), TaskID: t.id()})
	if err != nil {
		return nil, pgxerr.Classify(err, "take back questions", nil, nil)
	}
	if gone == 0 || slices.Contains(c.Parts, task.PartQuestion) {
		return c.Parts, nil
	}
	return append(slices.Clone(c.Parts), task.PartQuestion), nil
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

// brought is party for whom a bot may be bringing into a task that
// holds people: one without the right to is refused alike whether who
// names anybody, so that the refusal does not tell who is in the
// organization.
func (t onTask) brought(ctx context.Context, by task.Actor, who string, people []string) (task.Party, error) {
	p, err := t.party(ctx, who)
	if err == nil {
		who = p.ID
	}
	if err == nil || errors.Is(err, task.ErrOrg) {
		if refused := by.MayBring(who, people); refused != nil {
			return task.Party{}, refused
		}
	}
	return p, err
}

// active refuses who is no longer a member or an active bot of the
// organization, whatever a task's people say (ADR-0467 decision 8). It
// is read in the transaction that reads or writes the task.
func (t onTask) active(ctx context.Context, who string) error {
	_, err := t.q.Party(ctx, db.PartyParams{OrgGrn: t.org(), Who: who})
	return pgxerr.Classify(err, "read who reaches a task", task.ErrNotFound, nil)
}

// hold takes what a write takes before its task: the names' lock where it
// names somebody, and then the organization.
func (t onTask) hold(ctx context.Context, names bool) error {
	if names {
		if err := t.q.LockTaskNames(ctx, t.org()); err != nil {
			return pgxerr.Classify(err, "lock who a task names", nil, nil)
		}
	}
	return pgxerr.Classify(t.q.HoldTaskOrg(ctx, t.org()), "hold a task's organization", nil, nil)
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
		if err := t.hold(ctx, true); err != nil {
			return err
		}
		if err := t.active(ctx, by.ID); err != nil {
			return err
		}
		// Another's task is refused before it is locked or opened.
		maker, err := t.q.TaskMadeBy(ctx, db.TaskMadeByParams{OrgGrn: t.org(), TaskID: t.id()})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return pgxerr.Classify(err, "read who made a task", nil, nil)
		case maker != by.ID:
			return task.ErrID
		}
		there, err := t.load(ctx, true, "")
		if err == nil {
			if maker != by.ID {
				return task.ErrID
			}
			out, err = t.again(ctx, there, by, d)
			return err
		}
		if !errors.Is(err, task.ErrNotFound) {
			return err
		}
		d := d
		if d.Assignee == "" {
			d.Assignee = by.ID
		}
		assignee, err := t.brought(ctx, by, d.Assignee, nil)
		if err != nil {
			return err
		}
		var accountable *task.Party
		if d.Accountable != "" {
			p, err := t.brought(ctx, by, d.Accountable, nil)
			if err != nil {
				return err
			}
			accountable = &p
		}
		var helpers []task.Party
		// What is named is not yet whom it names, so a list too long is
		// refused before anybody in it is looked up.
		if len(d.Helpers) > rules.MaxHelpers {
			return rules.ErrHelpers
		}
		for _, who := range d.Helpers {
			p, err := t.helper(ctx, by, who, nil)
			if err != nil {
				return err
			}
			helpers = append(helpers, p)
		}
		if d.RequestedBy != "" {
			p, err := t.party(ctx, d.RequestedBy)
			if err != nil {
				return err
			}
			if p.Bot {
				return task.ErrOrg
			}
		}
		if d.Asker != "" {
			// One who left or was suspended since they asked asks for
			// nothing: the bot is itself.
			p, err := t.party(ctx, d.Asker)
			switch {
			case errors.Is(err, task.ErrOrg) || err == nil && p.Bot:
				d.Asker = ""
			case err != nil:
				return err
			}
		}
		c, err := task.Make(d, by, assignee, accountable, helpers)
		if err != nil {
			return err
		}
		version, head, text, err := t.sealTask(ctx, c.Head, d.Text, nil)
		if err != nil {
			return err
		}
		if err := t.q.InsertTask(ctx, db.InsertTaskParams{
			OrgGrn: t.org(), ID: t.id(), Head: head, Text: text, KeyVersion: version, MadeIn: pageID(d.MadeIn),
		}); err != nil {
			return errorx.Wrap(err, "make a task")
		}
		if err := t.keep(ctx, by, c, (task.State{}).Told(by, c)); err != nil {
			return err
		}
		if err := t.helping(ctx, by, c.Head.Status, c.Head.Helpers, nil); err != nil {
			return err
		}
		for _, l := range d.Links {
			if err := t.addLink(ctx, l); err != nil {
				return err
			}
		}
		out, err = t.load(ctx, true, "")
		return err
	})
	if err != nil {
		return task.State{}, err
	}
	return out, nil
}

// again answers the maker who sends d once more, refusing any other
// draft. One no longer in the task is answered what they sent alone.
func (t onTask) again(ctx context.Context, there task.State, by task.Actor, d task.Draft) (task.State, error) {
	first, err := t.q.FirstMove(ctx, db.FirstMoveParams{OrgGrn: t.org(), TaskID: t.id()})
	if err != nil {
		return task.State{}, pgxerr.Classify(err, "read how a task was made", task.ErrID, nil)
	}
	var said moveSaid
	if err := t.key.open(ctx, task.ColumnMove, first.ID.Bytes, first.KeyVersion, first.Said, &said); err != nil {
		return task.State{}, err
	}
	if said.Draft != d.Digest() {
		return task.State{}, task.ErrID
	}
	if slices.Contains(there.People, by.ID) && !bars(ctx, t.key.task, there.People) {
		return there, nil
	}
	return task.AsMade(there.Record, task.Moved{ID: uuid.UUID(first.ID.Bytes).String(), At: first.At.Time}, by, d)
}

// Read implements task.Repository.
func (s *Store) Read(ctx context.Context, org grn.GRN, viewer, id string) (task.State, error) {
	var out task.State
	err := s.on(ctx, org, id, "read a task", func(t onTask) error {
		var err error
		out, err = t.in(ctx, viewer, false)
		return err
	})
	if err != nil {
		return task.State{}, err
	}
	return out, nil
}

// on is within for a task a caller names.
func (s *Store) on(ctx context.Context, org grn.GRN, id, what string, fn func(onTask) error) error {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return task.ErrNotFound
	}
	return s.within(ctx, org, parsed, what, fn)
}

// in loads the task for somebody who is in it, and nobody else. They are
// asked for before the task is locked, so that one outside it neither
// waits for it nor holds it up, and again under the lock.
func (t onTask) in(ctx context.Context, who string, write bool) (task.State, error) {
	if err := t.active(ctx, who); err != nil {
		return task.State{}, err
	}
	var before task.State
	if err := t.people(ctx, &before); err != nil {
		return task.State{}, err
	}
	if !slices.Contains(before.People, who) || bars(ctx, t.key.task, before.People) {
		return task.State{}, task.ErrNotFound
	}
	return t.load(ctx, write, who)
}

// write makes the change fn works out of the task by is in, and answers
// the task after it.
func (s *Store) write(ctx context.Context, org grn.GRN, by task.Actor, id, what string, names bool,
	fn func(onTask, task.State) (task.Change, error),
) (task.State, error) {
	var out task.State
	err := s.on(ctx, org, id, what, func(t onTask) error {
		if err := t.hold(ctx, names); err != nil {
			return err
		}
		cur, err := t.in(ctx, by.ID, true)
		if err != nil {
			return err
		}
		if err := t.underRun(ctx, by, cur.People); err != nil {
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
		if err := t.apply(ctx, by, cur, c, what); err != nil {
			return err
		}
		out, err = t.load(ctx, true, "")
		return err
	})
	if err != nil {
		return task.State{}, s.askedReaders(ctx, org, by, id, err)
	}
	return out, nil
}

// apply keeps the move c makes of cur's task, and ends the errand the
// move leaves nothing to do.
func (t onTask) apply(ctx context.Context, by task.Actor, cur task.State, c task.Change, what string) error {
	kept, err := t.headKept(ctx)
	if err != nil {
		return err
	}
	version, head, text, err := t.sealTask(ctx, c.Head, cur.Text, kept)
	if err != nil {
		return err
	}
	if err := t.q.UpdateTask(ctx, db.UpdateTaskParams{
		OrgGrn: t.org(), ID: t.id(), Head: head, Text: text, KeyVersion: version,
		Done: c.Head.Status == rules.StatusDone, Moved: true,
	}); err != nil {
		return pgxerr.Classify(err, what, nil, nil)
	}
	// A confirmation is of the task as the bot it was then given to has it.
	if c.Head.Assignee != cur.Head.Assignee {
		if err := t.q.Unconfirm(ctx, db.UnconfirmParams{OrgGrn: t.org(), ID: t.id()}); err != nil {
			return pgxerr.Classify(err, what, nil, nil)
		}
	}
	if why := errandEnd(cur, c); why != "" {
		if err := t.endErrand(ctx, why); err != nil {
			return err
		}
	}
	if err := t.stopEnded(ctx, by, cur.Head.Task, c.Head.Task); err != nil {
		return err
	}
	// Giving a task on starts no helper by itself (garam ADR-0521).
	if c.Head.Assignee != cur.Head.Assignee && len(c.Head.Helpers) > 0 {
		if err := t.q.CloseTaskRows(ctx, db.CloseTaskRowsParams{OrgGrn: t.org(), TaskID: t.id(), Whom: c.Head.Helpers}); err != nil {
			return pgxerr.Classify(err, what, nil, nil)
		}
	}
	if err := t.keep(ctx, by, c, cur.Told(by, c)); err != nil {
		return err
	}
	// Whoever the move took off the helpers, as giving it to one does, is
	// in its record.
	return t.helping(ctx, by, c.Head.Status, nil, task.Left(cur.Head.Task, c.Head.Task))
}

// Move implements task.Repository.
func (s *Store) Move(ctx context.Context, org grn.GRN, by task.Actor, id string, step task.Step) (task.State, error) {
	return s.write(ctx, org, by, id, "move a task", step.To != "", func(t onTask, cur task.State) (task.Change, error) {
		step := step
		if by.Under != nil && (!task.ErrandMoves(step.Move) || step.To != "" || step.Ask != nil) {
			return task.Change{}, task.ErrRunStep
		}
		// Who may not move it so is refused before anybody is looked up.
		if err := cur.CheckMove(by, step); err != nil {
			return task.Change{}, err
		}
		var to *task.Party
		if step.To != "" {
			p, err := t.brought(ctx, by, step.To, cur.People)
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
	return s.write(ctx, org, by, id, "answer a question", false, func(_ onTask, cur task.State) (task.Change, error) {
		return cur.Answer(by, question, button, words)
	})
}

// Withdraw implements task.Repository.
func (s *Store) Withdraw(ctx context.Context, org grn.GRN, by task.Actor, id, question string) (task.State, error) {
	return s.write(ctx, org, by, id, "take back a question", false, func(_ onTask, cur task.State) (task.Change, error) {
		return cur.Withdraw(by, question)
	})
}

// Moves implements task.Repository.
func (s *Store) Moves(ctx context.Context, org grn.GRN, viewer, id, after string, max int) ([]task.Moved, error) {
	var from pgtype.UUID
	if after != "" {
		parsed, err := uuid.Parse(after)
		if err != nil {
			return nil, listfilter.ErrToken
		}
		from = uid(parsed)
	}
	var out []task.Moved
	err := s.on(ctx, org, id, "read a task's moves", func(t onTask) error {
		cur, err := t.in(ctx, viewer, false)
		if err != nil {
			return err
		}
		if from.Valid {
			there, err := t.q.HasMove(ctx, db.HasMoveParams{OrgGrn: t.org(), TaskID: t.id(), ID: from})
			if err != nil {
				return pgxerr.Classify(err, "read a task's moves", nil, nil)
			}
			if !there {
				return listfilter.ErrToken
			}
		}
		out, err = t.moves(ctx, from, int32(max))
		for i := range out {
			out[i].Outside = cur.Outside
		}
		return err
	})
	return out, err
}

func (t onTask) addLink(ctx context.Context, l task.Link) error {
	return pgxerr.Classify(t.q.InsertLink(ctx, db.InsertLinkParams{
		OrgGrn: t.org(), TaskID: t.id(), Service: l.Service, Target: l.Target, Locator: l.Locator,
	}), "link to a task", nil, nil)
}

// since answers the parts written after version, which the task has
// reached: a later one would pass every conflict.
func (t onTask) since(ctx context.Context, cur task.State, version int64) ([]string, error) {
	if version > cur.Version {
		return nil, rules.ErrChanged
	}
	parts, err := t.q.PartsSince(ctx, db.PartsSinceParams{OrgGrn: t.org(), TaskID: t.id(), Version: version})
	return parts, pgxerr.Classify(err, "read what changed of a task", nil, nil)
}

// edit makes the edit fn works out of the task by is in, with what write
// keeps beside the task's row, and answers the task after it.
func (s *Store) edit(ctx context.Context, org grn.GRN, by task.Actor, id, what string, names bool,
	fn func(onTask, task.State) (task.Change, error), write func(onTask) error,
) (task.State, error) {
	var out task.State
	err := s.on(ctx, org, id, what, func(t onTask) error {
		if err := t.hold(ctx, names); err != nil {
			return err
		}
		cur, err := t.in(ctx, by.ID, true)
		if err != nil {
			return err
		}
		c, err := fn(t, cur)
		if err != nil {
			return err
		}
		if len(c.Parts) == 0 {
			out = cur
			return nil
		}
		words := cur.Text
		if c.Text != nil {
			words = *c.Text
		}
		kept, err := t.headKept(ctx)
		if err != nil {
			return err
		}
		version, head, text, err := t.sealTask(ctx, c.Head, words, kept)
		if err != nil {
			return err
		}
		if err := t.q.UpdateTask(ctx, db.UpdateTaskParams{
			OrgGrn: t.org(), ID: t.id(), Head: head, Text: text, KeyVersion: version,
			Done: c.Head.Status == rules.StatusDone,
		}); err != nil {
			return pgxerr.Classify(err, what, nil, nil)
		}
		if write != nil {
			if err := write(t); err != nil {
				return err
			}
		}
		parts, err := t.keepPeople(ctx, c)
		if err != nil {
			return err
		}
		if err := t.changed(ctx, by, parts, false); err != nil {
			return err
		}
		out, err = t.load(ctx, true, "")
		return err
	})
	if err != nil {
		return task.State{}, err
	}
	return out, nil
}

// Edit implements task.Repository.
func (s *Store) Edit(ctx context.Context, org grn.GRN, by task.Actor, id string, e task.Edit) (task.State, error) {
	return s.edit(ctx, org, by, id, "change a task", e.Accountable != nil && *e.Accountable != "", func(t onTask, cur task.State) (task.Change, error) {
		// Who may not make the edit is refused before anybody is looked up.
		if err := cur.CheckEdit(by, e); err != nil {
			return task.Change{}, err
		}
		var accountable *task.Party
		if e.Accountable != nil && *e.Accountable != "" && *e.Accountable != cur.Head.Accountable {
			p, err := t.brought(ctx, by, *e.Accountable, cur.People)
			if err != nil {
				return task.Change{}, err
			}
			accountable = &p
		} else if e.Accountable != nil && *e.Accountable != "" {
			accountable = &task.Party{ID: cur.Head.Accountable}
		}
		since, err := t.since(ctx, cur, e.Version)
		if err != nil {
			return task.Change{}, err
		}
		return cur.Edit(by, e, accountable, since)
	}, nil)
}

// Link implements task.Repository.
func (s *Store) Link(ctx context.Context, org grn.GRN, by task.Actor, id string, link task.Link, version int64) (task.State, error) {
	return s.edit(ctx, org, by, id, "link to a task", false, func(t onTask, cur task.State) (task.Change, error) {
		since, err := t.since(ctx, cur, version)
		if err != nil {
			return task.Change{}, err
		}
		return cur.Link(by, link, since)
	}, func(t onTask) error { return t.addLink(ctx, link) })
}

// Unlink implements task.Repository.
func (s *Store) Unlink(ctx context.Context, org grn.GRN, by task.Actor, id string, link task.Link, version int64) (task.State, error) {
	return s.edit(ctx, org, by, id, "take a link off a task", false, func(t onTask, cur task.State) (task.Change, error) {
		since, err := t.since(ctx, cur, version)
		if err != nil {
			return task.Change{}, err
		}
		return cur.Unlink(by, link, since)
	}, func(t onTask) error {
		return pgxerr.Classify(t.q.DeleteLink(ctx, db.DeleteLinkParams{
			OrgGrn: t.org(), TaskID: t.id(), Target: link.Target, Locator: link.Locator,
		}), "take a link off a task", nil, nil)
	})
}

// SetReaders implements task.Repository.
func (s *Store) SetReaders(ctx context.Context, org grn.GRN, by task.Actor, id string, readers []string, version int64) (task.State, error) {
	// named are the readers by the GRN each is kept as.
	var named []string
	return s.edit(ctx, org, by, id, "say who reads a task", true, func(t onTask, cur task.State) (task.Change, error) {
		since, err := t.since(ctx, cur, version)
		if err != nil {
			return task.Change{}, err
		}
		// Who may not write is refused before anybody is looked up. What
		// is named is not yet whom it names, so nothing is counted.
		unbound := by
		unbound.Admit = nil
		if _, err := cur.SetReaders(unbound, readers, since); err != nil {
			return task.Change{}, err
		}
		named = []string{}
		for _, who := range readers {
			// One who is a reader already stays, though they are gone.
			if !slices.Contains(cur.Readers, who) {
				p, err := t.party(ctx, who)
				if err != nil {
					return task.Change{}, err
				}
				who = p.ID
			}
			named = append(named, who)
		}
		return cur.SetReaders(by, named, since)
	}, func(t onTask) error {
		if err := t.q.DropFormerReaders(ctx, db.DropFormerReadersParams{OrgGrn: t.org(), TaskID: t.id(), Readers: named}); err != nil {
			return pgxerr.Classify(err, "say who reads a task", nil, nil)
		}
		if err := t.q.MarkReaders(ctx, db.MarkReadersParams{OrgGrn: t.org(), TaskID: t.id(), Readers: named}); err != nil {
			return pgxerr.Classify(err, "say who reads a task", nil, nil)
		}
		return pgxerr.Classify(t.q.AddReaders(ctx, db.AddReadersParams{OrgGrn: t.org(), TaskID: t.id(), Readers: named}),
			"say who reads a task", nil, nil)
	})
}

// SetHelpers implements task.Repository.
func (s *Store) SetHelpers(ctx context.Context, org grn.GRN, by task.Actor, id string, helpers []string, version int64) (task.State, error) {
	var was, now rules.Task
	return s.edit(ctx, org, by, id, "say who helps with a task", true, func(t onTask, cur task.State) (task.Change, error) {
		since, err := t.since(ctx, cur, version)
		if err != nil {
			return task.Change{}, err
		}
		// Who may not write the list is refused before anybody is looked
		// up: one who helps already stays, though they are gone.
		if err := cur.CheckRehelp(by, helpers, since); err != nil {
			return task.Change{}, err
		}
		named := []string{}
		var added []task.Party
		for _, who := range helpers {
			if cur.Head.Helps(who) {
				named = append(named, who)
				continue
			}
			p, err := t.helper(ctx, by, who, cur.People)
			if err != nil {
				return task.Change{}, err
			}
			named = append(named, p.ID)
			if !cur.Head.Helps(p.ID) {
				added = append(added, p)
			}
		}
		c, err := cur.SetHelpers(by, named, added, since)
		was, now = cur.Head.Task, c.Head.Task
		return c, err
	}, func(t onTask) error {
		if err := t.stopEnded(ctx, by, was, now); err != nil {
			return err
		}
		return t.helping(ctx, by, now.Status, task.Joined(was, now), task.Left(was, now))
	})
}

// helper is whom who names to help: a member, an active bot or the bot
// in a seat. An empty seat helps nobody.
func (t onTask) helper(ctx context.Context, by task.Actor, who string, people []string) (task.Party, error) {
	p, err := t.brought(ctx, by, who, people)
	if err != nil {
		return task.Party{}, err
	}
	if g, err := grn.Parse(p.ID); err != nil || contact.IsSeat(g) {
		return task.Party{}, task.ErrOrg
	}
	return p, nil
}

// helping keeps a move for each helper who joined and left, and tells
// those who joined.
func (t onTask) helping(ctx context.Context, by task.Actor, status rules.Status, joined, left []string) error {
	for _, change := range []struct {
		move rules.Move
		whom []string
	}{{rules.MoveJoin, joined}, {rules.MoveLeave, left}} {
		for _, who := range change.whom {
			id := uuid.New()
			version, held, err := t.key.seal(ctx, task.ColumnMove, id, moveSaid{
				Move: string(change.move), Status: status, To: who, For: by.For(),
			})
			if err != nil {
				return err
			}
			if err := t.q.InsertMove(ctx, db.InsertMoveParams{
				OrgGrn: t.org(), TaskID: t.id(), ID: uid(id), ByGrn: writerOf(by),
				ErrandID: errandID(by), Said: held, KeyVersion: version,
			}); err != nil {
				return pgxerr.Classify(err, "keep a move", nil, nil)
			}
			if change.move == rules.MoveJoin && who != by.ID {
				if err := t.tell(ctx, "move", id, []string{who}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// stopEnded stops the turns on the task that the change from was to now
// leaves nothing to do, but the one that makes it, which ends by itself
// (garam ADR-0521).
func (t onTask) stopEnded(ctx context.Context, by task.Actor, was, now rules.Task) error {
	return botrunpg.StopOnTask(ctx, t.tx, t.org(), t.key.task, by.Run, func(bot string) bool {
		return was.EndsRun(now, bot)
	})
}

// Delete implements task.Repository.
func (s *Store) Delete(ctx context.Context, org grn.GRN, by task.Actor, id string) error {
	return s.on(ctx, org, id, "delete a task", func(t onTask) error {
		if err := t.hold(ctx, false); err != nil {
			return err
		}
		cur, err := t.in(ctx, by.ID, true)
		if err != nil {
			return err
		}
		asker, err := t.q.TaskAskedBy(ctx, db.TaskAskedByParams{OrgGrn: t.org(), TaskID: t.id()})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return pgxerr.Classify(err, "read who asked for a task", nil, nil)
		}
		if err := cur.MayDelete(by, asker); err != nil {
			return err
		}
		if err := botrunpg.StopOnTask(ctx, t.tx, t.org(), t.key.task, by.Run, func(string) bool { return true }); err != nil {
			return err
		}
		return pgxerr.Classify(t.q.DeleteTask(ctx, db.DeleteTaskParams{OrgGrn: t.org(), ID: t.id()}), "delete a task", nil, nil)
	})
}

// Open implements task.Repository.
func (s *Store) Open(ctx context.Context, org grn.GRN) error {
	return s.keys.WithPages(ctx, "read whether tasks are moved", func(tx pgx.Tx, _ seal.PageKeys) error {
		moved, err := db.New(tx).TasksMoved(ctx, org.String())
		switch {
		case errors.Is(err, pgx.ErrNoRows), err == nil && moved != true:
			return task.ErrNotFound
		case err != nil:
			return pgxerr.Classify(err, "read whether tasks are moved", nil, nil)
		}
		return nil
	})
}

// pageID is the page a task is made in as its column holds it, null where
// it was made in none.
func pageID(id string) pgtype.UUID {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return pgtype.UUID{}
	}
	return uid(parsed)
}
