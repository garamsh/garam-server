package postgres

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// waitingPage is how many waiting rows one look reads.
const waitingPage = 50

// weighed is what the waiting rows of one task come to: the work that
// may start, the rows that start nothing any more, and those that wait.
type weighed struct {
	work          []botrun.Candidate
	closed, waits []pgtype.UUID
	// why is what each row that waits waits for.
	why map[pgtype.UUID]error
}

// WithHolds answers the store with the switches it reads.
func (s *Store) WithHolds(h botrunpg.Holds) *Store {
	out := *s
	out.holds = h
	return &out
}

// Held reports whether a switch holds what starts by itself for bot.
func (s *Store) Held(ctx context.Context, org, bot grn.GRN) (bool, error) {
	if s.holds == nil {
		return false, nil
	}
	var held bool
	err := s.keys.WithAllKeys(ctx, "read the switches of a bot", func(tx pgx.Tx, _ seal.PageKeys, keys seal.Keys) error {
		var err error
		held, err = s.holds(ctx, tx, keys, org, bot)
		return err
	})
	return held, err
}

// Active reports whether everybody of who is active in org.
func (s *Store) Active(ctx context.Context, org grn.GRN, who []string) (bool, error) {
	var n int64
	err := s.keys.WithPages(ctx, "read who is active", func(tx pgx.Tx, _ seal.PageKeys) error {
		var err error
		n, err = db.New(tx).CountActiveAmong(ctx, db.CountActiveAmongParams{OrgGrn: org.String(), Who: who})
		return pgxerr.Classify(err, "read who is active", nil, nil)
	})
	return n == int64(len(who)), err
}

// Stands reports whether the task id is one that bot, at it since, goes
// on with: it is open, and was given to nobody else meanwhile.
func (s *Store) Stands(ctx context.Context, org, bot grn.GRN, id string, since time.Time) (bool, error) {
	of, err := uuid.Parse(id)
	if err != nil {
		return false, nil
	}
	stands := false
	err = s.within(ctx, org, of, "read the task of a wait", func(t onTask) error {
		stands = false
		cur, err := t.load(ctx, false, "")
		if err != nil {
			return err
		}
		if cur.Unreadable || cur.DoneAt != nil {
			return nil
		}
		if stands = cur.Head.Assignee == bot.String() || cur.Head.Helps(bot.String()); stands {
			return nil
		}
		// Somebody else's all along is one it was called to by a comment.
		rows, err := t.q.MovesSince(ctx, db.MovesSinceParams{
			OrgGrn: t.org(), TaskID: t.id(), Since: pgtype.Timestamptz{Time: since, Valid: true},
		})
		if err != nil {
			return pgxerr.Classify(err, "read a task's moves", nil, nil)
		}
		for _, r := range rows {
			move, err := t.moved(ctx, db.ListMovesRow(r))
			if err != nil {
				return err
			}
			// One taken off the helpers goes on with nothing either.
			if move.Kind == task.MovedAssign ||
				move.Kind == task.MoveKind(rules.MoveLeave) && move.To == bot.String() {
				return nil
			}
		}
		stands = true
		return nil
	})
	if errors.Is(err, task.ErrNotFound) {
		return false, nil
	}
	return stands, err
}

// Waiting answers the work that waits for bot on the tasks of org, the
// oldest first (garam ADR-0481 decisions 2, 6, 8 and 9). It closes the
// rows that start nothing any more, and puts off those that cannot
// start as things stand.
func (s *Store) Waiting(ctx context.Context, org, bot grn.GRN) ([]botrun.Candidate, error) {
	var rows []db.WaitingRowsRow
	err := s.keys.WithPages(ctx, "read what waits for a bot", func(tx pgx.Tx, _ seal.PageKeys) error {
		var err error
		rows, err = db.New(tx).WaitingRows(ctx, db.WaitingRowsParams{Who: bot.String(), OrgGrn: org.String(), Most: waitingPage})
		return pgxerr.Classify(err, "read what waits for a bot", nil, nil)
	})
	if err != nil {
		return nil, err
	}
	var tasks []uuid.UUID
	of := map[uuid.UUID][]db.WaitingRowsRow{}
	for _, r := range rows {
		id := uuid.UUID(r.TaskID.Bytes)
		if _, ok := of[id]; !ok {
			tasks = append(tasks, id)
		}
		of[id] = append(of[id], r)
	}
	var out []botrun.Candidate
	for _, id := range tasks {
		err := s.within(ctx, org, id, "weigh what waits for a bot", func(t onTask) error {
			w, err := t.weigh(ctx, bot, of[id])
			if err != nil {
				return err
			}
			if err := t.q.CloseRows(ctx, w.closed); err != nil {
				return pgxerr.Classify(err, "close rows of the Inbox", nil, nil)
			}
			if err := t.q.DeferRows(ctx, w.waits); err != nil {
				return pgxerr.Classify(err, "put off rows of the Inbox", nil, nil)
			}
			out = append(out, w.work...)
			return nil
		})
		// A task that went since its rows were read took them with it.
		if err == nil || errors.Is(err, task.ErrNotFound) {
			continue
		}
		if ctx.Err() != nil {
			return nil, err
		}
		// One task that does not read keeps no other from starting.
		slog.WarnContext(ctx, "weigh what waits for a bot", "bot", bot.String(), "task", id.String(), "error", err)
		rowsOf := make([]pgtype.UUID, len(of[id]))
		for i, r := range of[id] {
			rowsOf[i] = r.ID
		}
		if err := s.putOff(ctx, rowsOf); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Start begins the run of c for bot. The task is held for update from
// before who asked is read until the run is committed, so that nobody
// writes to it in between. It is botrun.ErrState where c no longer
// stands as it was read or held answers true, and botrun.ErrTooMany past
// a limit of l.
func (s *Store) Start(ctx context.Context, org, bot grn.GRN, c botrun.Candidate, l botrun.Limits) error {
	return s.start(ctx, org, bot, c, nil, func(tx pgx.Tx, g botrunpg.Given) error {
		return botrunpg.BeginGiven(ctx, tx, g, l)
	})
}

// start weighs the rows of c again under the task's lock and hands what
// they still come to to begin. first, where set, is done before that lock
// is taken.
func (s *Store) start(
	ctx context.Context, org, bot grn.GRN, c botrun.Candidate, first func(pgx.Tx) error,
	begin func(pgx.Tx, botrunpg.Given) error,
) error {
	id, err := uuid.Parse(c.Task)
	if err != nil {
		return botrun.ErrNotFound
	}
	ids := make([]pgtype.UUID, 0, len(c.Rows))
	for _, row := range c.Rows {
		parsed, err := uuid.Parse(row)
		if err != nil {
			return botrun.ErrNotFound
		}
		ids = append(ids, uid(parsed))
	}
	return s.keys.WithAllKeys(ctx, "start a bot on a task", func(tx pgx.Tx, pages seal.PageKeys, keys seal.Keys) error {
		t := onTask{tx: tx, q: db.New(tx), key: taskKey{keys: pages, owner: seal.Owner{GRN: org.String()}, org: org, task: id}}
		// The switches are asked first: a deletion of the organization
		// takes it before its tasks.
		if s.holds != nil {
			if held, err := s.holds(ctx, tx, keys, org, bot); err != nil {
				return err
			} else if held {
				return botrun.ErrState
			}
		}
		if first != nil {
			if err := first(tx); err != nil {
				return err
			}
		}
		if _, err := t.q.LockTask(ctx, db.LockTaskParams{OrgGrn: t.org(), ID: t.id()}); err != nil {
			return pgxerr.Classify(err, "read a task", botrun.ErrState, nil)
		}
		rows, err := t.q.LockWaitingRows(ctx, db.LockWaitingRowsParams{Who: bot.String(), OrgGrn: t.org(), Ids: ids})
		if err != nil {
			return pgxerr.Classify(err, "read what waits for a bot", nil, nil)
		}
		if len(rows) != len(ids) {
			return botrun.ErrState
		}
		read := make([]db.WaitingRowsRow, len(rows))
		for i, r := range rows {
			read[i] = db.WaitingRowsRow(r)
		}
		w, err := t.weigh(ctx, bot, read)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(w.work, func(now botrun.Candidate) bool {
			return len(now.Rows) == len(c.Rows) && slices.Equal(now.Askers, c.Askers) && slices.Equal(now.Also, c.Also)
		})
		if i < 0 {
			return botrun.ErrState
		}
		g := botrunpg.Given{Kind: botrun.KindGiven, Org: t.org(), Bot: bot, Task: id, Askers: w.work[i].Askers, Depth: w.work[i].Depth}
		for _, row := range ids {
			g.Rows = append(g.Rows, row.Bytes)
		}
		return begin(t.tx, g)
	})
}

// PutOff keeps rows from being weighed again for a while.
func (s *Store) PutOff(ctx context.Context, rows []string) error {
	ids := make([]pgtype.UUID, 0, len(rows))
	for _, row := range rows {
		parsed, err := uuid.Parse(row)
		if err != nil {
			return botrun.ErrNotFound
		}
		ids = append(ids, uid(parsed))
	}
	return s.putOff(ctx, ids)
}

// NoteLimit keeps that the limits on starts hold rows for after.
func (s *Store) NoteLimit(ctx context.Context, rows []string, after time.Duration) error {
	ids := make([]pgtype.UUID, 0, len(rows))
	for _, row := range rows {
		parsed, err := uuid.Parse(row)
		if err != nil {
			return botrun.ErrNotFound
		}
		ids = append(ids, uid(parsed))
	}
	return s.keys.WithPages(ctx, "keep that a limit holds rows", func(tx pgx.Tx, _ seal.PageKeys) error {
		err := db.New(tx).NoteRowsLimit(ctx, db.NoteRowsLimitParams{
			After: pgtype.Interval{Microseconds: after.Microseconds(), Valid: true}, Ids: ids,
		})
		return pgxerr.Classify(err, "keep that a limit holds rows", nil, nil)
	})
}

func (s *Store) putOff(ctx context.Context, ids []pgtype.UUID) error {
	return s.keys.WithPages(ctx, "put off rows of the Inbox", func(tx pgx.Tx, _ seal.PageKeys) error {
		return pgxerr.Classify(db.New(tx).DeferRows(ctx, ids), "put off rows of the Inbox", nil, nil)
	})
}

// weigh says what the waiting rows of the task come to for bot.
func (t onTask) weigh(ctx context.Context, bot grn.GRN, rows []db.WaitingRowsRow) (weighed, error) {
	var out weighed
	cur, err := t.load(ctx, false, "")
	if err != nil {
		return out, err
	}
	confirmed, err := t.q.TaskConfirmation(ctx, db.TaskConfirmationParams{OrgGrn: t.org(), ID: t.id()})
	if err != nil {
		return out, pgxerr.Classify(err, "read who confirmed a task", task.ErrNotFound, nil)
	}
	writers, err := t.q.TaskWriters(ctx, db.TaskWritersParams{OrgGrn: t.org(), TaskID: t.id()})
	if err != nil {
		return out, pgxerr.Classify(err, "read who wrote a task", nil, nil)
	}
	for _, r := range rows {
		said, err := t.called(ctx, bot.String(), cur, r)
		if err != nil {
			return out, err
		}
		if said.closed {
			out.closed = append(out.closed, r.ID)
			continue
		}
		var who gathered
		var also []string
		depth := said.depth
		if said.move != nil {
			back := said.move.Kind == task.MoveKind(rules.MoveReturn) || said.move.Kind == task.MoveKind(rules.MoveFinish)
			if confirmed.ConfirmedBy != "" {
				who.add(confirmed.ConfirmedBy)
			}
			for _, w := range writers {
				mine := w.At.Time.Equal(said.move.At)
				if mine {
					depth = int(w.Depth)
				}
				if w.Version <= confirmed.ConfirmedVersion {
					continue
				}
				if mine && back {
					also = append(also, said.move.By)
					continue
				}
				who.write(w.ByGrn, w.AskedFor)
			}
		} else {
			who.write(said.by, said.askedFor)
		}
		askers, err := t.askers(ctx, bot.String(), who)
		if err != nil {
			return out, err
		}
		var why error
		switch {
		case said.marked:
			why = botrun.ErrOutsideWords
		case askers == nil:
			why = botrun.ErrNoAsker
		case depth > botrun.MaxDepth:
			why = botrun.ErrTooDeep
		}
		if why != nil {
			out.waits = append(out.waits, r.ID)
			if out.why == nil {
				out.why = map[pgtype.UUID]error{}
			}
			out.why[r.ID] = why
			continue
		}
		row := uuid.UUID(r.ID.Bytes).String()
		i := slices.IndexFunc(out.work, func(c botrun.Candidate) bool { return slices.Equal(c.Askers, askers) })
		if i < 0 {
			out.work = append(out.work, botrun.Candidate{Task: t.key.task.String(), Askers: askers})
			i = len(out.work) - 1
		}
		c := &out.work[i]
		c.Rows, c.Depth = append(c.Rows, row), max(c.Depth, depth)
		for _, a := range also {
			if !slices.Contains(c.Also, a) {
				c.Also = append(c.Also, a)
			}
		}
		slices.Sort(c.Also)
	}
	return out, nil
}

// called is what a row calls its bot for.
type called struct {
	// closed is a row that starts nothing any more.
	closed, marked bool
	// move is set for a row of a move, and by and askedFor for one of a
	// comment.
	move     *task.Moved
	by       string
	askedFor []string
	depth    int
}

// called reads the row: a row of a task that ended or went to somebody
// else starts nothing, and no more does an update or a question.
func (t onTask) called(ctx context.Context, bot string, cur task.State, r db.WaitingRowsRow) (called, error) {
	out := called{marked: cur.Outside}
	open, mine, helps := cur.DoneAt == nil, cur.Head.Assignee == bot, cur.Head.Helps(bot)
	of := []pgtype.UUID{r.OfID}
	if r.PutAway {
		out.closed = true
		return out, nil
	}
	if r.OfType == task.OfMove {
		moves, err := t.q.GetMoves(ctx, db.GetMovesParams{OrgGrn: t.org(), Tasks: []pgtype.UUID{t.id()}, Ids: of})
		if err != nil {
			return out, pgxerr.Classify(err, "read a task's moves", nil, nil)
		}
		if len(moves) == 0 {
			out.closed = true
			return out, nil
		}
		m := moves[0]
		move, err := t.moved(ctx, db.ListMovesRow{ID: m.ID, ByGrn: m.ByGrn, At: m.At, Said: m.Said, KeyVersion: m.KeyVersion})
		if err != nil {
			return out, err
		}
		out.move = &move
		switch move.Kind {
		case task.MovedAssign, task.MoveKind(rules.MoveReopen):
			out.closed = !open || !mine
		case task.MovedAnswer:
			out.closed = !open
		case task.MoveKind(rules.MoveJoin):
			out.closed = !open || !helps
		case task.MoveKind(rules.MoveAsk):
			// A helper's question of the assignee, and the assignee's of a
			// helper.
			out.closed = !open || move.To != bot || !mine && !helps
		case task.MoveKind(rules.MoveReturn), task.MoveKind(rules.MoveFinish):
		default:
			out.closed = true
		}
		return out, nil
	}
	comments, err := t.q.GetComments(ctx, db.GetCommentsParams{OrgGrn: t.org(), Tasks: []pgtype.UUID{t.id()}, Ids: of})
	if err != nil {
		return out, pgxerr.Classify(err, "read a task's comments", nil, nil)
	}
	if len(comments) == 0 {
		out.closed = true
		return out, nil
	}
	m := comments[0]
	c, err := t.comment(ctx, db.GetCommentRow{
		ID: m.ID, ByGrn: m.ByGrn, At: m.At, EditedAt: m.EditedAt, Said: m.Said, KeyVersion: m.KeyVersion,
		Seq: m.Seq, Outside: m.Outside,
	})
	if err != nil {
		return out, err
	}
	work, err := t.q.CommentWork(ctx, db.CommentWorkParams{OrgGrn: t.org(), TaskID: t.id(), ID: r.OfID})
	if err != nil {
		return out, pgxerr.Classify(err, "read what a comment was written in", task.ErrNotFound, nil)
	}
	out.closed = !open || !mine && !helps && !slices.Contains(rules.Mentions(c.Body), bot)
	out.marked = out.marked || comments[0].Outside
	out.by, out.askedFor, out.depth = c.By, work.AskedFor, int(work.Depth)
	return out, nil
}

// gathered is who wrote the words a run would start on.
type gathered struct {
	who []string
	// unknown is a bot's write that does not say for whom it was.
	unknown bool
}

func (g *gathered) add(who ...string) {
	for _, w := range who {
		if w != "" && !slices.Contains(g.who, w) {
			g.who = append(g.who, w)
		}
	}
}

// write counts one write: its writer, and for a bot's everybody it was
// made for. What garam wrote counts for nobody.
func (g *gathered) write(by string, askedFor []string) {
	g.add(by)
	if one, err := grn.Parse(by); err == nil && one.ServiceType == "bot" {
		g.unknown = g.unknown || len(askedFor) == 0
		g.add(askedFor...)
	}
}

// askers is who asked, in order: those gathered without the bot itself,
// each bot's owner among them. It is nil, and the work waits, where one
// is not known, left or was suspended, where there are more than
// botrun.MaxAskers, and where no person is among them.
func (t onTask) askers(ctx context.Context, bot string, g gathered) ([]string, error) {
	if g.unknown {
		return nil, nil
	}
	var out gathered
	person := false
	for i := 0; i < len(g.who); i++ {
		who := g.who[i]
		if who == bot {
			continue
		}
		p, err := t.q.AskerParty(ctx, db.AskerPartyParams{OrgGrn: t.org(), Who: who})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, pgxerr.Classify(err, "read who asked", nil, nil)
		}
		person = person || !p.Bot
		out.add(who)
		g.add(p.OwnerGrn)
	}
	if !person || len(out.who) > botrun.MaxAskers {
		return nil, nil
	}
	slices.Sort(out.who)
	return out.who, nil
}
