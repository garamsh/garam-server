package postgres

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgfence"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ document.TaskStore = (*Store)(nil)
var _ orgfence.Pages = (*Store)(nil)

// What the column said of a move, a question and an answer holds.
type (
	moveSaid struct {
		Move     document.MoveKind `json:"move"`
		Status   cowork.Status     `json:"status,omitempty"`
		To       string            `json:"to,omitempty"`
		Note     string            `json:"note,omitempty"`
		Question string            `json:"question,omitempty"`
	}
	questionSaid struct {
		Text    string       `json:"text"`
		Buttons []buttonSaid `json:"buttons,omitempty"`
	}
	buttonSaid struct {
		Label string            `json:"label"`
		Kind  cowork.ButtonKind `json:"kind"`
		Note  string            `json:"note,omitempty"`
	}
	answerSaid struct {
		Button *int   `json:"button,omitempty"`
		Words  string `json:"words,omitempty"`
	}
)

// sealSaid seals what a row of a page's task says, once the space has
// room for it, and answers the key version it is under.
func (q *queries) sealSaid(ctx context.Context, org grn.GRN, page pgtype.UUID, column string, row pgtype.UUID, said any) (int32, []byte, error) {
	raw, err := encode(said)
	if err != nil {
		return 0, nil, err
	}
	key, err := q.keys.Write(ctx, ofOrg(org))
	if err != nil {
		return 0, nil, err
	}
	held, err := q.sealGiven(ctx, org, page, seal.Place{Column: column, Row: uuidString(row)}, raw)
	if err != nil {
		return 0, nil, err
	}
	return key.Version(), held, fits(ctx, q, org, int64(len(held)))
}

// openSaid reads into said what sealSaid kept.
func (q *queries) openSaid(ctx context.Context, org grn.GRN, page pgtype.UUID, column string, row pgtype.UUID, version int32, held []byte, said any) error {
	raw, err := q.openGiven(ctx, org, uuidString(page), version, seal.Place{Column: column, Row: uuidString(row)}, held)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, said); err != nil {
		return errorx.New(errorx.KindInternal, "read what is kept of a task")
	}
	return nil
}

func (q *queries) openMove(ctx context.Context, org grn.GRN, r db.LastTaskMovesRow) (document.Moved, error) {
	var s moveSaid
	if err := q.openSaid(ctx, org, r.NodeID, colMoveSaid, r.ID, r.KeyVersion, r.Said, &s); err != nil {
		return document.Moved{}, err
	}
	on, err := errandAuthor(r.ByGrn, r.BotName, r.BotLook, r.ForGrn, "")
	if err != nil {
		return document.Moved{}, err
	}
	return document.Moved{
		ID: uuidString(r.ID), Kind: s.Move, By: r.ByGrn, On: on, At: r.At.Time, Status: s.Status, To: s.To, Note: s.Note, Question: s.Question,
	}, nil
}

// questionsOf answers every question of each of the pages ids, the first
// of a page first.
func (q *queries) questionsOf(ctx context.Context, org grn.GRN, ids []pgtype.UUID) (map[string][]document.Asked, error) {
	rows, err := q.ListQuestions(ctx, ids)
	if err != nil {
		return nil, pgxerr.Classify(err, "read a task's questions", nil, nil)
	}
	out := map[string][]document.Asked{}
	for _, r := range rows {
		var s questionSaid
		if err := q.openSaid(ctx, org, r.NodeID, colQuestionSaid, r.ID, r.KeyVersion, r.Said, &s); err != nil {
			return nil, err
		}
		page := uuidString(r.NodeID)
		a := document.Asked{ID: uuidString(r.ID), Page: page, By: r.ByGrn, At: r.At.Time, Question: cowork.Question{Text: s.Text}}
		for _, b := range s.Buttons {
			a.Question.Buttons = append(a.Question.Buttons, cowork.Button(b))
		}
		if r.WithdrawnAt.Valid {
			a.WithdrawnAt = &r.WithdrawnAt.Time
		}
		if r.AnswerBy.Valid {
			var said answerSaid
			if err := q.openSaid(ctx, org, r.NodeID, colAnswerSaid, r.ID, r.AnswerKeyVersion.Int32, r.AnswerSaid, &said); err != nil {
				return nil, err
			}
			a.Answer = &document.Answered{Button: said.Button, Words: said.Words, By: r.AnswerBy.String, At: r.AnswerAt.Time}
		}
		out[page] = append(out[page], a)
	}
	return out, nil
}

// lastMoves answers the latest move of each of nodes that is a task. One
// given to someone before moves were kept was given by whoever made it,
// when they did, under the page's own ID.
func (q *queries) lastMoves(ctx context.Context, org grn.GRN, nodes ...document.Node) (map[string]document.Moved, error) {
	ids := make([]pgtype.UUID, len(nodes))
	for i, n := range nodes {
		ids[i] = mustID(n.ID)
	}
	rows, err := q.LastTaskMoves(ctx, ids)
	if err != nil {
		return nil, pgxerr.Classify(err, "read a task's last move", nil, nil)
	}
	out := map[string]document.Moved{}
	for _, r := range rows {
		if out[uuidString(r.NodeID)], err = q.openMove(ctx, org, r); err != nil {
			return nil, err
		}
	}
	for _, n := range nodes {
		t := document.TaskOf(n)
		if !t.Is() {
			delete(out, n.ID)
		} else if _, ok := out[n.ID]; !ok {
			out[n.ID] = firstMove(n, t)
		}
	}
	return out, nil
}

func firstMove(n document.Node, t cowork.Task) document.Moved {
	return document.Moved{ID: n.ID, Kind: document.MovedAssign, By: n.Author, At: n.CreatedAt, Status: cowork.StatusPlanned, To: t.Assignee}
}

// written answers what a write that is no move does to the page's task,
// and leaves next as the rule does. at is the page, or the one a new
// page goes under, and status says that the write names the status
// itself. The bots' memory keeps no tasks.
func written(ctx context.Context, q *queries, org grn.GRN, at pgtype.UUID, before, next *document.Node, status bool) (*document.TaskWrite, error) {
	// Values on a template make no task of it (garam ADR-0436).
	if next.IsTemplate() {
		return nil, nil
	}
	// Nor do those on any page once tasks are rows of their own. The
	// values the server alone wrote stay as they were, and recordTask
	// notes a page that says something else of a task than it did.
	if q.tasksMoved {
		var was document.Node
		if before != nil {
			was = *before
		}
		next.Properties = document.KeepServer(was.Properties, next.Properties)
		if !changedAsATask(was, *next) {
			return nil, nil
		}
		return &document.TaskWrite{Was: document.TaskOf(was), Now: document.TaskOf(*next)}, nil
	}
	kept, w, err := document.Written(before, *next, status)
	if err != nil {
		return nil, err
	}
	if w == nil {
		// A task sealed before the index was kept is new to it.
		now := document.TaskOf(kept)
		if before == nil || !now.Is() {
			return nil, nil
		}
		indexed, err := q.TaskIndexed(ctx, at)
		if err != nil || indexed {
			return nil, pgxerr.Classify(err, "read the task", nil, nil)
		}
		w = &document.TaskWrite{Was: now, Now: now}
	}
	if at.Valid {
		if memory, err := underMemory(ctx, q, org, at); err != nil || memory {
			return nil, err
		}
	}
	*next = kept
	return w, nil
}

// recordTask keeps beside the page n, as it now stands, what w did to
// its task: the questions it leaves behind are taken back, then its own
// question and its move are kept, and the index follows. It is the
// transaction's that wrote the page.
func recordTask(ctx context.Context, q *queries, org grn.GRN, n document.Node, w *document.TaskWrite) error {
	if w == nil {
		return nil
	}
	if q.tasksMoved {
		return q.noteTaskPageChange(ctx, org, mustID(n.ID))
	}
	if q.tasksMoving && (w.Move.Kind != "" || w.Was != w.Now) {
		return task.ErrMoving
	}
	pid := mustID(n.ID)
	if w.Was.EndsErrand(w.Now) {
		if err := endErrand(ctx, q, pid, document.EndOf(w.Now)); err != nil {
			return err
		}
	} else if w.Move.Kind == document.MoveKind(cowork.MoveReturn) {
		// The task went on to whoever asked for it, so the bot has no
		// more to do and its owner no turn.
		if err := endErrand(ctx, q, pid, document.ErrandReturned); err != nil {
			return err
		}
	}
	moved := w.Move.Kind != ""
	if moved {
		if err := withdrawLeft(ctx, q, org, pid, *w); err != nil {
			return err
		}
		if w.Ask != nil {
			if err := q.insertQuestion(ctx, org, pid, *w.Ask); err != nil {
				return err
			}
		}
		if w.Given != nil {
			if err := q.insertMove(ctx, org, pid, *w.Given, w.Given.Status); err != nil {
				return err
			}
		}
		if err := q.insertMove(ctx, org, pid, w.Move, document.StatusOf(w.Now)); err != nil {
			return err
		}
	}
	if !w.Now.Is() {
		if err := q.DeleteTask(ctx, pid); err != nil {
			return pgxerr.Classify(err, "take the page off the tasks", nil, nil)
		}
		// A page that is no task any more is the meeting it was.
		return planWakes(ctx, q, org, n, false)
	}
	if err := q.DeleteNodeWakes(ctx, pid); err != nil {
		return pgxerr.Classify(err, "forget a meeting's wakes", nil, nil)
	}
	if err := q.PutTask(ctx, db.PutTaskParams{NodeID: pid, Moved: moved, Done: w.Now.Status == cowork.StatusDone}); err != nil {
		return pgxerr.Classify(err, "keep the task", nil, nil)
	}
	who := document.InboxesOf(w.Now)
	if err := q.DropTaskPeople(ctx, db.DropTaskPeopleParams{NodeID: pid, Who: who}); err != nil {
		return pgxerr.Classify(err, "keep whom the task names", nil, nil)
	}
	if err := q.PutTaskPeople(ctx, db.PutTaskPeopleParams{NodeID: pid, Who: who}); err != nil {
		return pgxerr.Classify(err, "keep whom the task names", nil, nil)
	}
	if !moved {
		return nil
	}
	return pgxerr.Classify(q.EndTaskLaters(ctx, db.EndTaskLatersParams{NodeID: pid, ByGrn: w.Move.By}), "bring the task back", nil, nil)
}

// withdrawLeft takes back the open questions the change w leaves behind
// (garam ADR-0380).
func withdrawLeft(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID, w document.TaskWrite) error {
	if !w.Was.Is() || w.Was.Assignee == w.Now.Assignee && w.Was.Status != cowork.StatusReview {
		return nil
	}
	asked, err := q.questionsOf(ctx, org, []pgtype.UUID{pid})
	if err != nil {
		return err
	}
	var left []pgtype.UUID
	for _, a := range asked[uuidString(pid)] {
		if a.Open() && w.Was.Withdraws(w.Now, a.By) {
			left = append(left, mustID(a.ID))
		}
	}
	return withdraw(ctx, q, pid, left)
}

func withdraw(ctx context.Context, q *queries, pid pgtype.UUID, ids []pgtype.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	return pgxerr.Classify(q.WithdrawQuestions(ctx, db.WithdrawQuestionsParams{NodeID: pid, Ids: ids}), "take a question back", nil, nil)
}

func (q *queries) insertQuestion(ctx context.Context, org grn.GRN, pid pgtype.UUID, a document.Asked) error {
	id := mustID(a.ID)
	said := questionSaid{Text: a.Question.Text}
	for _, b := range a.Question.Buttons {
		said.Buttons = append(said.Buttons, buttonSaid(b))
	}
	version, held, err := q.sealSaid(ctx, org, pid, colQuestionSaid, id, said)
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.InsertQuestion(ctx, db.InsertQuestionParams{ID: id, NodeID: pid, ByGrn: a.By, Said: held, KeyVersion: version}),
		"keep the question", nil, nil)
}

// insertMove keeps m, which left the task at status.
func (q *queries) insertMove(ctx context.Context, org grn.GRN, pid pgtype.UUID, m document.Moved, status cowork.Status) error {
	id := newID()
	version, held, err := q.sealSaid(ctx, org, pid, colMoveSaid, id, moveSaid{
		Move: m.Kind, Status: status, To: m.To, Note: m.Note, Question: m.Question,
	})
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.InsertTaskMove(ctx, db.InsertTaskMoveParams{ID: id, NodeID: pid, ByGrn: m.By, Said: held, KeyVersion: version, ErrandID: q.onErrand()}),
		"keep the move", nil, nil)
}

// lockTask locks a page a task's move changes.
func lockTask(ctx context.Context, q *queries, org grn.GRN, id string) (document.Node, error) {
	return lockChangeable(ctx, q, org, id, "")
}

// keepTask keeps next, cur after the move w. A move that changes nothing
// the page itself holds makes no version of it.
func (s *Store) keepTask(ctx context.Context, q *queries, org grn.GRN, cur, next document.Node, w *document.TaskWrite) error {
	same, err := sameContent(cur, next)
	if err != nil {
		return err
	}
	if same {
		if err := recordTask(ctx, q, org, cur, w); err != nil {
			return err
		}
		return announce(ctx, q, liveAnnouncement{Node: cur.ID, Page: cur.ID, Version: cur.Version})
	}
	kind := kindProperties
	if next.Body != cur.Body {
		kind = kindEdit
	}
	next.Version = cur.Version + 1
	return s.keep(ctx, q, org, cur, &next, write{kind: kind, task: w})
}

// here refuses to share a page for a task with anybody who is no longer
// in the organization, or a bot that is not active. The caller holds
// LockMoves, under which whoever leaves loses their shares.
func here(ctx context.Context, q *queries, org grn.GRN, given []document.ShareDraft) error {
	ids := uniq(recipientIDs(given))
	found, err := q.SharePrincipals(ctx, db.SharePrincipalsParams{OrgGrn: org.String(), Ids: ids})
	if err != nil {
		return pgxerr.Classify(err, "read the organization's participants", nil, nil)
	}
	if len(found) != len(ids) {
		return document.ErrTaskOrg
	}
	return nil
}

// giveBack gives cur to to, whom a revert or a take-back puts back as
// its assignee, by the answer grant holds for that. One it does not hold
// is put in unasked.
func giveBack(ctx context.Context, q *queries, org grn.GRN, by string, cur document.Node, to string, grant document.Grant, unasked map[string]string) error {
	back, ok := grant.Tasks[cur.ID]
	if !ok || back.To != to {
		unasked[cur.ID] = to
		return nil
	}
	if err := holdReach(ctx, q, org, cur.ID, back.Given); err != nil {
		return err
	}
	return give(ctx, q, org, by, cur, back.Shares)
}

// allAsked refuses a call that met tasks it was not asked about.
func allAsked(unasked map[string]string) error {
	if len(unasked) == 0 {
		return nil
	}
	return &document.UnaskedError{To: unasked}
}

// give shares the page pid by itself with whom a task on it goes to.
func give(ctx context.Context, q *queries, org grn.GRN, by string, n document.Node, given []document.ShareDraft) error {
	if len(given) == 0 {
		return nil
	}
	if err := document.Shareable(n.Kind, n.TrashedAt != nil, false); err != nil {
		return err
	}
	if err := here(ctx, q, org, given); err != nil {
		return err
	}
	pid := mustID(n.ID)
	if err := withinListedAncestors(ctx, q, org, pid, recipientIDs(given)); err != nil {
		return err
	}
	for _, d := range given {
		if err := q.PutPageOnlyShare(ctx, db.PutPageOnlyShareParams{NodeID: pid, RecipientGrn: d.Recipient, Role: string(d.Role), SharedBy: by}); err != nil {
			return pgxerr.Classify(err, "share the page of a task", nil, nil)
		}
	}
	shares, err := nodeShares(ctx, q, pid)
	if err != nil {
		return err
	}
	if len(shares) > document.MaxShares {
		return document.ErrShares
	}
	return nil
}

// holdReach is what a transaction that shares a page by given does
// first: it holds the organization's lock, which every change of who
// reaches a page takes, and refuses with ErrGrant where who reaches the
// page id is not what it was when that was asked about. One that names a
// seat is refused so where the bot in it changed since.
func holdReach(ctx context.Context, q *queries, org grn.GRN, id string, given document.Given) error {
	if given.Seat != "" {
		if err := holdSeat(ctx, q, org, given); err != nil {
			return err
		}
	}
	if len(given.Shares) == 0 {
		return nil
	}
	if err := q.LockMoves(ctx, org.String()); err != nil {
		return pgxerr.Classify(err, "lock moves", nil, nil)
	}
	now, err := reachOf(ctx, q, org, id)
	if err != nil {
		return err
	}
	if now != given.Reach {
		return document.ErrGrant
	}
	return nil
}

// holdSeat holds who is in the seat given names, which every step on a
// seat holds the same lock to change.
func holdSeat(ctx context.Context, q *queries, org grn.GRN, given document.Given) error {
	if err := q.LockMoves(ctx, org.String()); err != nil {
		return pgxerr.Classify(err, "lock moves", nil, nil)
	}
	now, ok, err := partyOf(ctx, q, org, given.Seat)
	if err != nil {
		return err
	}
	if !ok || now.Seat.IsZero() || nameOf(now.ID) != given.Bot {
		return document.ErrGrant
	}
	return nil
}

// nameOf is g as a page names it, "" for nobody.
func nameOf(g grn.GRN) string {
	if g.IsZero() {
		return ""
	}
	return g.String()
}

func reachOf(ctx context.Context, q *queries, org grn.GRN, id string) (string, error) {
	if id == "" {
		return "", nil
	}
	if _, err := nodeID(id); err != nil {
		return "", err
	}
	now, err := reaches(ctx, q, org, []string{id})
	return now[id], err
}

// HoldsOrigin implements document.TaskStore.
func (s *Store) HoldsOrigin(ctx context.Context, org grn.GRN, who string, o cowork.Origin) (bool, error) {
	ask := db.HoldsOriginParams{Kind: string(o.Kind), OrgGrn: org.String(), Who: who, Named: o.ID}
	if id, err := nodeID(o.ID); err == nil {
		ask.ID = id
	}
	if o.Page != "" {
		page, err := nodeID(o.Page)
		if err != nil {
			return false, nil
		}
		ask.Page = page
	}
	held, err := s.reads().HoldsOrigin(ctx, ask)
	return held, pgxerr.Classify(err, "read what a task is made from", nil, nil)
}

// Reach implements document.TaskStore.
func (s *Store) Reach(ctx context.Context, org grn.GRN, id string) (string, error) {
	return reachOf(ctx, s.reads(), org, id)
}

// MakeTask implements document.TaskStore. The page, its question, its
// first move and who it is shared with are one transaction.
func (s *Store) MakeTask(ctx context.Context, org grn.GRN, author string, d document.TaskDraft) (document.Node, error) {
	var made document.Node
	err := s.tx(ctx, org, "make a task", func(q *queries) error {
		if err := q.oldTaskWrite(ctx); err != nil {
			return err
		}
		if err := q.LockMoves(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "lock moves", nil, nil)
		}
		if err := holdReach(ctx, q, org, d.Page.Parent, d.Page.Given); err != nil {
			return err
		}
		if d.Asker != "" {
			// Read again under the lock a suspension takes.
			p, ok, err := partyOf(ctx, q, org, d.Asker)
			if err != nil {
				return err
			}
			if !ok || p.Bot {
				return document.ErrAsker
			}
		}
		d := d
		d.Assignee = d.Page.Given.Named(d.Assignee)
		var err error
		made, err = s.create(ctx, q, org, author, d.Page, "", func(n document.Node) (document.Node, *document.TaskWrite, error) {
			next, w, err := n.Start(d)
			if err == nil && d.Ask != nil {
				next, err = next.Asking(w, uuidString(newID()), *d.Ask)
				next.Links = document.Links(next.Body)
			}
			return next, w, err
		})
		if err != nil {
			return err
		}
		if len(d.Listed) == 0 {
			return nil
		}
		return list(ctx, q, org, author, made.ID, d.Listed)
	})
	return made, err
}

// list shares a new page at the top with listed and nobody else.
func list(ctx context.Context, q *queries, org grn.GRN, by, id string, listed []document.ShareDraft) error {
	pid := mustID(id)
	if !document.Managed(listed) {
		return document.ErrNoManager
	}
	if err := here(ctx, q, org, listed); err != nil {
		return err
	}
	if err := q.SetNodeListedOnly(ctx, db.SetNodeListedOnlyParams{ID: pid, OrgGrn: org.String(), ListedOnly: true}); err != nil {
		return pgxerr.Classify(err, "share the page of a task", nil, nil)
	}
	for _, d := range listed {
		if err := q.PutNodeShare(ctx, db.PutNodeShareParams{NodeID: pid, RecipientGrn: d.Recipient, Role: string(d.Role), SharedBy: by}); err != nil {
			return pgxerr.Classify(err, "share the page of a task", nil, nil)
		}
	}
	return nil
}

// MoveTask implements document.TaskStore.
func (s *Store) MoveTask(ctx context.Context, org grn.GRN, who, id string, step document.TaskStep) error {
	return s.tx(ctx, org, "move a task", func(q *queries) error {
		if err := q.oldTaskWrite(ctx); err != nil {
			return err
		}
		if s.under != nil {
			if err := onItsTask(ctx, q, s.under.Word, id); err != nil {
				return err
			}
		}
		if err := holdReach(ctx, q, org, id, step.Given); err != nil {
			return err
		}
		cur, err := lockTask(ctx, q, org, id)
		if err != nil {
			return err
		}
		last, err := q.lastMoves(ctx, org, cur)
		if err != nil {
			return err
		}
		step := step
		step.To = step.Given.Named(step.To)
		next, w, err := cur.Step(who, last[cur.ID].ID, step)
		if err != nil {
			return err
		}
		if s.under != nil {
			// The assignee's move is made by their bot, and the version
			// it makes is the bot's too.
			w.Move.By, next.Editor = s.under.Word.Bot, s.under.Word.Bot
		}
		if step.Ask != nil {
			question := cmp.Or(step.Question, uuidString(newID()))
			if next, err = next.Asking(w, question, *step.Ask); err != nil {
				return err
			}
		}
		if err := give(ctx, q, org, who, cur, step.Given.Shares); err != nil {
			return err
		}
		return s.keepTask(ctx, q, org, cur, next, w)
	})
}

// askedOn finds a question among those of a page.
func askedOn(asked []document.Asked, id string) (document.Asked, error) {
	i := slices.IndexFunc(asked, func(a document.Asked) bool { return a.ID == id })
	if i < 0 {
		return document.Asked{}, document.ErrUnknownQuestion
	}
	return asked[i], nil
}

// AnswerQuestion implements document.TaskStore. The page's row is held,
// so of two answers at once the second meets the first.
func (s *Store) AnswerQuestion(ctx context.Context, org grn.GRN, who, id, question string, button *int, words string) (*document.Asked, error) {
	var stands *document.Asked
	err := s.tx(ctx, org, "answer a question", func(q *queries) error {
		if err := q.oldTaskWrite(ctx); err != nil {
			return err
		}
		stands = nil
		cur, err := lockTask(ctx, q, org, id)
		if err != nil {
			return err
		}
		pid := mustID(cur.ID)
		asked, err := q.questionsOf(ctx, org, []pgtype.UUID{pid})
		if err != nil {
			return err
		}
		a, err := askedOn(asked[cur.ID], question)
		if err != nil {
			return err
		}
		next, w, err := cur.Answer(who, a, asked[cur.ID], button, words)
		if err != nil {
			stands = &a
			return err
		}
		version, held, err := q.sealSaid(ctx, org, pid, colAnswerSaid, mustID(a.ID), answerSaid{Button: button, Words: words})
		if err != nil {
			return err
		}
		if err := q.InsertAnswer(ctx, db.InsertAnswerParams{NodeID: pid, QuestionID: mustID(a.ID), ByGrn: who, Said: held, KeyVersion: version}); err != nil {
			return pgxerr.Classify(err, "keep the answer", nil, document.ErrAnswered)
		}
		if s.answered != nil {
			said := words
			if button != nil {
				said = a.Question.Buttons[*button].Label
			}
			if err := s.answered(ctx, q.t, q.keys, org, who, a.ID, said); err != nil {
				return err
			}
		}
		return s.keepTask(ctx, q, org, cur, next, w)
	})
	return stands, err
}

// Answered is what else is done, in the transaction t, where who
// answers the question of a task in words said.
type Answered func(ctx context.Context, t pgx.Tx, keys seal.Keys, org grn.GRN, who, question, said string) error

// OnAnswered is the store that runs fn with every answer it keeps.
func (s *Store) OnAnswered(fn Answered) *Store {
	out := *s
	out.answered = fn
	return &out
}

// WithdrawQuestion implements document.TaskStore.
func (s *Store) WithdrawQuestion(ctx context.Context, org grn.GRN, who, id, question string) (*document.Asked, error) {
	var stands *document.Asked
	err := s.tx(ctx, org, "take a question back", func(q *queries) error {
		if err := q.oldTaskWrite(ctx); err != nil {
			return err
		}
		stands = nil
		cur, err := lockTask(ctx, q, org, id)
		if err != nil {
			return err
		}
		pid := mustID(cur.ID)
		asked, err := q.questionsOf(ctx, org, []pgtype.UUID{pid})
		if err != nil {
			return err
		}
		a, err := askedOn(asked[cur.ID], question)
		if err != nil {
			return err
		}
		next, w, err := cur.Withdraw(who, a)
		if err != nil {
			stands = &a
		}
		if err != nil || w == nil {
			return err
		}
		if err := withdraw(ctx, q, pid, []pgtype.UUID{mustID(a.ID)}); err != nil {
			return err
		}
		return s.keepTask(ctx, q, org, cur, next, w)
	})
	return stands, err
}

// DeferTask implements document.TaskStore.
func (s *Store) DeferTask(ctx context.Context, org grn.GRN, who, id string, until time.Time) error {
	if !until.IsZero() && (!until.After(time.Now()) || time.Until(until) > document.MaxLater) {
		return document.ErrTaskLater
	}
	return s.tx(ctx, org, "put a task off", func(q *queries) error {
		if err := q.oldTaskWrite(ctx); err != nil {
			return err
		}
		cur, err := lockTask(ctx, q, org, id)
		if err != nil {
			return err
		}
		t := document.TaskOf(cur)
		if !t.Is() {
			return cowork.ErrTask
		}
		if q.tasksMoving {
			return task.ErrMoving
		}
		pid := mustID(cur.ID)
		if until.IsZero() {
			return pgxerr.Classify(q.DeleteTaskLater(ctx, db.DeleteTaskLaterParams{NodeID: pid, UserGrn: who}), "take a task up again", nil, nil)
		}
		// A task sealed before the index was kept is new to it.
		if err := recordTask(ctx, q, org, cur, &document.TaskWrite{Was: t, Now: t}); err != nil {
			return err
		}
		return pgxerr.Classify(q.PutTaskLater(ctx, db.PutTaskLaterParams{NodeID: pid, UserGrn: who, Until: moment(until)}), "put a task off", nil, nil)
	})
}

// Tasks implements document.TaskStore.
func (s *Store) Tasks(ctx context.Context, org grn.GRN, who string, ids []string) ([]document.TaskPage, error) {
	uuids := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		if pid, err := nodeID(id); err == nil {
			uuids = append(uuids, pid)
		}
	}
	if len(uuids) == 0 {
		return []document.TaskPage{}, nil
	}
	q := s.reads()
	rows, err := q.TaskPages(ctx, db.TaskPagesParams{OrgGrn: org.String(), Ids: uuids})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the tasks", nil, nil)
	}
	nodes, err := openNodes(ctx, q, org, rows, func(r db.TaskPagesRow) db.GetNodeRow { return db.GetNodeRow(r) })
	if err != nil {
		return nil, err
	}
	index, err := q.TaskIndex(ctx, db.TaskIndexParams{Who: who, Ids: uuids})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the tasks", nil, nil)
	}
	kept := map[string]db.TaskIndexRow{}
	for _, r := range index {
		kept[uuidString(r.NodeID)] = r
	}
	last, err := q.lastMoves(ctx, org, nodes...)
	if err != nil {
		return nil, err
	}
	asked, err := q.questionsOf(ctx, org, uuids)
	if err != nil {
		return nil, err
	}
	errands, err := q.liveErrands(ctx, uuids)
	if err != nil {
		return nil, err
	}
	found := map[string]document.TaskPage{}
	for _, n := range nodes {
		t := document.TaskOf(n)
		if !t.Is() {
			continue
		}
		row, indexed := kept[n.ID]
		if !indexed {
			// Only the bots' memory and a page sealed before the index was
			// kept are not in it.
			err := hidden(ctx, q, org, n, "")
			if errors.Is(err, document.ErrUnknownNode) {
				continue
			}
			if err != nil {
				return nil, err
			}
		}
		p := document.TaskPage{Org: org, Node: n, Task: t, Last: last[n.ID], Questions: asked[n.ID], Errand: errands[n.ID]}
		if row.Until.Valid {
			p.Later = &row.Until.Time
		}
		if row.DoneAt.Valid {
			p.DoneAt = &row.DoneAt.Time
		}
		found[n.ID] = p
	}
	out := make([]document.TaskPage, 0, len(found))
	for _, id := range ids {
		if p, ok := found[id]; ok {
			out = append(out, p)
			delete(found, id)
		}
	}
	return out, nil
}

// Named implements document.TaskStore.
func (s *Store) Named(ctx context.Context, ask document.TaskQuery) ([]document.NamedTask, error) {
	q := s.reads()
	org := ""
	if !ask.Org.IsZero() {
		org = ask.Org.String()
	}
	var out []document.NamedTask
	add := func(id pgtype.UUID, in string, done pgtype.Timestamptz) error {
		of, err := grn.Parse(in)
		if err != nil {
			return errorx.Wrap(err, "stored task", errorx.KindInternal)
		}
		out = append(out, document.NamedTask{Org: of, Page: uuidString(id), DoneAt: done.Time})
		return nil
	}
	if !ask.Done {
		rows, err := q.OpenTasksNaming(ctx, db.OpenTasksNamingParams{Who: ask.Who.String(), OrgGrn: org, Max: document.MaxOpenTasks})
		if err != nil {
			return nil, pgxerr.Classify(err, "list tasks", nil, nil)
		}
		for _, r := range rows {
			if err := add(r.NodeID, r.OrgGrn, pgtype.Timestamptz{}); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	before := zeroID
	if ask.After.ID != "" {
		before = mustID(ask.After.ID)
	}
	rows, err := q.DoneTasksNaming(ctx, db.DoneTasksNamingParams{
		Who: ask.Who.String(), OrgGrn: org, FromAt: moment(ask.From), ToAt: moment(ask.To),
		Before: moment(ask.After.At), BeforeID: before, Max: int32(ask.Max),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list done tasks", nil, nil)
	}
	for _, r := range rows {
		if err := add(r.NodeID, r.OrgGrn, r.DoneAt); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Reaches implements document.TaskStore.
func (s *Store) Reaches(ctx context.Context, org grn.GRN, ids []string) (map[string]string, error) {
	return reaches(ctx, s.reads(), org, ids)
}

// ReachesIn is Reaches in tx, which holds the organization's lock, so
// that none of the pages is shared or moved until it ends
// (orgfence.Pages).
func (s *Store) ReachesIn(ctx context.Context, tx pgx.Tx, org grn.GRN, ids []string) (map[string]string, error) {
	return reaches(ctx, &queries{Queries: db.New(tx)}, org, ids)
}

// Naming implements document.TaskStore.
func (s *Store) Naming(ctx context.Context, org grn.GRN, who []string) ([]document.NamedTask, error) {
	rows, err := s.reads().OpenTasksPlaced(ctx, db.OpenTasksPlacedParams{OrgGrn: org.String(), Who: who})
	if err != nil {
		return nil, pgxerr.Classify(err, "list the tasks that name them", nil, nil)
	}
	out := make([]document.NamedTask, len(rows))
	for i, r := range rows {
		out[i] = document.NamedTask{Org: org, Page: uuidString(r.ID), MovedAt: r.MovedAt.Time}
	}
	return out, nil
}

// Authors implements document.TaskStore.
func (s *Store) Authors(ctx context.Context, org grn.GRN, pages []string) (map[string]string, error) {
	ids := make([]pgtype.UUID, len(pages))
	for i, page := range pages {
		ids[i] = mustID(page)
	}
	rows, err := s.reads().NodeAuthors(ctx, db.NodeAuthorsParams{OrgGrn: org.String(), Ids: ids})
	if err != nil {
		return nil, pgxerr.Classify(err, "read who made pages", nil, nil)
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[uuidString(r.ID)] = r.AuthorGrn
	}
	return out, nil
}

// GivenTo implements document.TaskStore.
func (s *Store) GivenTo(ctx context.Context, org grn.GRN, who []string, after string, max int) ([]document.GivenTask, error) {
	from, out := zeroID, []document.GivenTask{}
	if after != "" {
		from = mustID(after)
	}
	for q := s.reads(); len(who) > 0; {
		rows, err := q.OpenTasksOf(ctx, db.OpenTasksOfParams{OrgGrn: org.String(), Who: who, After: from, Max: unreadTasks})
		if err != nil {
			return nil, pgxerr.Classify(err, "list the tasks given to them", nil, nil)
		}
		for _, r := range rows {
			from = r.ID
			id := uuidString(r.ID)
			held, err := q.childProperties(ctx, org, id, r.KeyVersion, r.Properties, r.PropertiesSealed)
			given := document.GivenTask{Page: id, Assignee: document.Node{Properties: held}.Assignee()}
			switch {
			case errorx.IsKind(err, errorx.KindDataLoss):
				slog.ErrorContext(ctx, "whom the task of a sealed page is given to does not open",
					slog.String("node", id), slog.String("error", err.Error()))
				given = document.GivenTask{Page: id, Sealed: true}
			case err != nil:
				return nil, err
			case !slices.Contains(who, given.Assignee):
				continue
			}
			out = append(out, given)
			if len(out) == max {
				return out, nil
			}
		}
		if len(rows) < unreadTasks {
			break
		}
	}
	return out, nil
}

// Moves implements document.TaskStore.
func (s *Store) Moves(ctx context.Context, org grn.GRN, id, after string, max int) ([]document.Moved, error) {
	n, err := s.node(ctx, org, id, "")
	if err != nil {
		return nil, err
	}
	q := s.reads()
	from := zeroID
	if after != "" {
		if from, err = nodeID(after); err != nil {
			return nil, err
		}
	}
	rows, err := q.ListTaskMoves(ctx, db.ListTaskMovesParams{NodeID: mustID(n.ID), AfterID: from, Max: int32(max)})
	if err != nil {
		return nil, pgxerr.Classify(err, "read what happened to a task", nil, nil)
	}
	out := make([]document.Moved, 0, len(rows))
	for _, r := range rows {
		m, err := q.openMove(ctx, org, db.LastTaskMovesRow(r))
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if t := document.TaskOf(n); t.Is() && len(out) == 0 && after == "" {
		out = append(out, firstMove(n, t))
	}
	return out, nil
}

// Questions implements document.TaskStore.
func (s *Store) Questions(ctx context.Context, org grn.GRN, id string) ([]document.Asked, error) {
	n, err := s.node(ctx, org, id, "")
	if err != nil {
		return nil, err
	}
	asked, err := s.reads().questionsOf(ctx, org, []pgtype.UUID{mustID(n.ID)})
	return asked[n.ID], err
}

// Names implements document.TaskStore.
func (s *Store) Names(ctx context.Context, ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.reads().CoworkNames(ctx, ids)
	if err != nil {
		return nil, pgxerr.Classify(err, "read who is named", nil, nil)
	}
	for _, r := range rows {
		out[r.ID] = r.Name
	}
	return out, nil
}

// Party implements document.TaskStore.
func (s *Store) Party(ctx context.Context, org grn.GRN, id string) (document.Party, bool, error) {
	return partyOf(ctx, s.reads(), org, id)
}

func partyOf(ctx context.Context, q *queries, org grn.GRN, id string) (document.Party, bool, error) {
	if g, err := grn.Parse(id); err == nil && contact.IsSeat(g) {
		return seatParty(ctx, q, org, g)
	}
	row, err := q.CoworkParty(ctx, db.CoworkPartyParams{OrgGrn: org.String(), Who: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return document.Party{}, false, nil
	}
	if err != nil {
		return document.Party{}, false, pgxerr.Classify(err, "read whom a page may name", nil, nil)
	}
	out := document.Party{Bot: row.Bot}
	if out.ID, err = grn.Parse(row.Grn); err != nil {
		return document.Party{}, false, errorx.Wrap(err, "stored party", errorx.KindInternal)
	}
	if row.OwnerGrn != "" {
		if out.Owner, err = grn.Parse(row.OwnerGrn); err != nil {
			return document.Party{}, false, errorx.Wrap(err, "stored party", errorx.KindInternal)
		}
	}
	return out, true, nil
}

func seatParty(ctx context.Context, q *queries, org, address grn.GRN) (document.Party, bool, error) {
	row, err := q.SeatParty(ctx, db.SeatPartyParams{OrgGrn: org.String(), Who: address.String()})
	if errors.Is(err, pgx.ErrNoRows) {
		return document.Party{}, false, nil
	}
	if err != nil {
		return document.Party{}, false, pgxerr.Classify(err, "read a seat a page may name", nil, nil)
	}
	out := document.Party{Seat: address, Bot: true}
	if row.BotGrn == "" {
		return out, true, nil
	}
	if out.ID, err = grn.Parse(row.BotGrn); err != nil {
		return document.Party{}, false, errorx.Wrap(err, "stored party", errorx.KindInternal)
	}
	if out.Owner, err = grn.Parse(row.OwnerGrn); err != nil {
		return document.Party{}, false, errorx.Wrap(err, "stored party", errorx.KindInternal)
	}
	return out, true, nil
}

// keepAssignable answers props, which cur goes back to, without giving
// the page to somebody who is no longer in the organization: whoever has
// it now keeps it. A seat with a bot in it gives it to that bot.
func keepAssignable(ctx context.Context, q *queries, org grn.GRN, cur document.Node, props document.Properties) (document.Properties, error) {
	was := document.Node{Properties: props}.Assignee()
	if was == "" || was == cur.Assignee() {
		return props, nil
	}
	to, ok, err := partyOf(ctx, q, org, was)
	switch {
	case err != nil:
		return props, err
	case ok && (to.Seat.IsZero() || to.ID.IsZero()):
		return props, nil
	case ok:
		return document.Given{Seat: was, Bot: to.ID.String()}.Values(props)
	}
	return withValue(props, string(cowork.PropertyAssignee), cur.Properties), nil
}

// unreadTasks is how many pages takeInTasks reads the names of at once,
// and GivenTo the values of.
const unreadTasks = 100

// takeInTasks takes the tasks among the pages sealed before the index of
// tasks was kept into it, dated by their last change, each in a
// transaction of its own. A page that does not open is logged and stays
// for the next pass.
func (s *Store) takeInTasks(ctx context.Context) error {
	for after := zeroID; ; {
		rows, err := s.reads().UnreadTasks(ctx, db.UnreadTasksParams{AfterID: after, Max: unreadTasks})
		if err != nil {
			return pgxerr.Classify(err, "read the pages not looked at", nil, nil)
		}
		for _, r := range rows {
			after = r.NodeID
			org, err := grn.Parse(r.OrgGrn)
			if err != nil {
				return errorx.Wrap(err, "stored organization", errorx.KindInternal)
			}
			if err := s.takeInTask(ctx, org, r.NodeID); errorx.IsKind(err, errorx.KindDataLoss) {
				slog.ErrorContext(ctx, "a sealed page is not looked at for a task",
					slog.String("node", uuidString(r.NodeID)), slog.String("error", err.Error()))
			} else if err != nil {
				return err
			}
		}
		if len(rows) < unreadTasks {
			return nil
		}
	}
}

func (s *Store) takeInTask(ctx context.Context, org grn.GRN, pid pgtype.UUID) error {
	return s.tx(ctx, org, "take a task in", func(q *queries) error {
		n, err := lock(ctx, q, org, uuidString(pid), "")
		if err != nil && !errors.Is(err, document.ErrUnknownNode) {
			return err
		}
		// The bots' memory keeps no tasks, and is unknown here.
		if t := document.TaskOf(n); err == nil && t.Is() {
			indexed, err := q.TaskIndexed(ctx, pid)
			if err != nil {
				return pgxerr.Classify(err, "read the task", nil, nil)
			}
			if !indexed {
				if err := recordTask(ctx, q, org, n, &document.TaskWrite{Was: t, Now: t}); err != nil {
					return err
				}
				if err := q.DateTask(ctx, pid); err != nil {
					return pgxerr.Classify(err, "date the task", nil, nil)
				}
				if err := q.DateTaskPeople(ctx, pid); err != nil {
					return pgxerr.Classify(err, "date the task", nil, nil)
				}
			}
		}
		return pgxerr.Classify(q.TaskRead(ctx, pid), "take a task in", nil, nil)
	})
}
