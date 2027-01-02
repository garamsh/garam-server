package postgres

import (
	"cmp"
	"context"
	"errors"
	"slices"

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

// Named weighs the rows a computer names for bot as [Store.Waiting] does
// those it finds, and answers the work of the first: those of its task
// with the askers of the first. It says why the first starts nothing, and
// puts no row off.
func (s *Store) Named(ctx context.Context, org, bot grn.GRN, rows []string) (botrun.Candidate, error) {
	ids := make([]pgtype.UUID, len(rows))
	for i, row := range rows {
		parsed, err := uuid.Parse(row)
		if err != nil {
			return botrun.Candidate{}, botrun.ErrNoRow
		}
		ids[i] = uid(parsed)
	}
	found, err := s.inbox(ctx, org, bot, ids)
	if err != nil {
		return botrun.Candidate{}, err
	}
	i := slices.IndexFunc(found, func(r db.InboxRowsByIDRow) bool { return r.ID == ids[0] })
	switch {
	case i < 0 || found[i].Gone:
		return botrun.Candidate{}, botrun.ErrNoRow
	case found[i].Started:
		return botrun.Candidate{}, botrun.ErrStarted
	}
	of := found[i].TaskID
	var waiting []db.WaitingRowsRow
	for _, r := range found {
		if r.TaskID == of && !r.Started && !r.Gone {
			waiting = append(waiting, waitingRow(r))
		}
	}
	var out botrun.Candidate
	var refused error
	err = s.within(ctx, org, uuid.UUID(of.Bytes), "weigh what a computer asks for", func(t onTask) error {
		w, err := t.weigh(ctx, bot, waiting)
		if err != nil {
			return err
		}
		if err := t.q.CloseRows(ctx, w.closed); err != nil {
			return pgxerr.Classify(err, "close rows of the Inbox", nil, nil)
		}
		first := uuid.UUID(ids[0].Bytes).String()
		at := slices.IndexFunc(w.work, func(c botrun.Candidate) bool { return slices.Contains(c.Rows, first) })
		switch {
		case at >= 0:
			out = w.work[at]
		case w.why[ids[0]] != nil:
			refused = w.why[ids[0]]
		default:
			refused = botrun.ErrStarted
		}
		return nil
	})
	if errors.Is(err, task.ErrNotFound) {
		return out, botrun.ErrNoRow
	}
	return out, cmp.Or(err, refused)
}

// StartAt begins the run of c at the session of b, as [Store.Start] does
// for a cluster's bot, and answers its ID.
func (s *Store) StartAt(ctx context.Context, b botrun.Beginning, c botrun.Candidate, l botrun.Limits) (string, error) {
	var run string
	err := s.start(ctx, b.Org, b.Bot, c,
		func(tx pgx.Tx) error { return botrunpg.LockDesk(ctx, tx, b) },
		func(tx pgx.Tx, g botrunpg.Given) error {
			var err error
			run, err = botrunpg.BeginAtDesk(ctx, tx, b, g, l)
			return err
		})
	return run, err
}

// GoOnAt begins the run that goes on in place of b.After, which is given
// work on before's rows. Everything of the rows that let them start is
// asked again but whether they did.
func (s *Store) GoOnAt(ctx context.Context, b botrun.Beginning, before botrun.Before, l botrun.Limits) (string, error) {
	id, err := uuid.Parse(before.Task)
	if err != nil || len(before.Rows) == 0 {
		return "", botrun.ErrState
	}
	ids := make([]pgtype.UUID, len(before.Rows))
	for i, row := range before.Rows {
		parsed, err := uuid.Parse(row)
		if err != nil {
			return "", botrun.ErrState
		}
		ids[i] = uid(parsed)
	}
	var run string
	err = s.keys.WithAllKeys(ctx, "go on with given work", func(tx pgx.Tx, pages seal.PageKeys, _ seal.Keys) error {
		t := onTask{tx: tx, q: db.New(tx), key: taskKey{keys: pages, owner: seal.Owner{GRN: b.Org.String()}, org: b.Org, task: id}}
		if err := botrunpg.LockDesk(ctx, tx, b); err != nil {
			return err
		}
		if _, err := t.q.LockTask(ctx, db.LockTaskParams{OrgGrn: t.org(), ID: t.id()}); err != nil {
			return pgxerr.Classify(err, "read a task", botrun.ErrState, nil)
		}
		rows, err := t.q.InboxRowsByID(ctx, db.InboxRowsByIDParams{Who: b.Bot.String(), OrgGrn: t.org(), Ids: ids})
		if err != nil {
			return pgxerr.Classify(err, "read what a run was started for", nil, nil)
		}
		cur, err := t.load(ctx, false, "")
		if err != nil {
			return err
		}
		for _, r := range rows {
			said, err := t.called(ctx, b.Bot.String(), cur, waitingRow(r))
			if err != nil {
				return err
			}
			if said.marked {
				return botrun.ErrOutsideWords
			}
		}
		run, err = botrunpg.GoOnAtDesk(ctx, tx, b, botrunpg.Given{Org: t.org(), Bot: b.Bot, Task: id, Askers: before.Askers}, l)
		return err
	})
	return run, err
}

// FollowAt begins the run that follows the asks of a run on a task, where
// the task is still the bot's work. Where it is not, the rows named are
// closed and it is botrun.ErrStarted.
func (s *Store) FollowAt(ctx context.Context, b botrun.Beginning, asked botrun.Answered) error {
	closed := false
	err := s.onDesk(ctx, b, asked.Task, asked.Run, func(tx pgx.Tx, stands bool) error {
		if !stands {
			closed = true
			return botrunpg.CloseCallRows(ctx, tx, b.Rows)
		}
		return botrunpg.FollowAtDesk(ctx, tx, b, asked)
	})
	if err == nil && closed {
		return botrun.ErrStarted
	}
	return err
}

// GoOnFollowingAt begins the run that goes on in place of b.After, which
// was begun for rows of calls, where its task is still the bot's work.
func (s *Store) GoOnFollowingAt(ctx context.Context, b botrun.Beginning, before botrun.Before) error {
	return s.onDesk(ctx, b, before.Task, b.After, func(tx pgx.Tx, stands bool) error {
		if !stands {
			return botrun.ErrState
		}
		return botrunpg.GoOnFollowingAtDesk(ctx, tx, b, before)
	})
}

// onDesk calls then with the session's lock and the task's row held, and
// whether the task is still the work of the bot's run.
func (s *Store) onDesk(
	ctx context.Context, b botrun.Beginning, on, run string, then func(tx pgx.Tx, stands bool) error,
) error {
	id, err := uuid.Parse(on)
	from, fromErr := uuid.Parse(run)
	if err != nil || fromErr != nil {
		return botrun.ErrState
	}
	return s.keys.WithAllKeys(ctx, "follow an ask on a task", func(tx pgx.Tx, pages seal.PageKeys, _ seal.Keys) error {
		t := onTask{tx: tx, q: db.New(tx), key: taskKey{keys: pages, owner: seal.Owner{GRN: b.Org.String()}, org: b.Org, task: id}}
		if err := botrunpg.LockDesk(ctx, tx, b); err != nil {
			return err
		}
		_, err := t.q.LockTask(ctx, db.LockTaskParams{OrgGrn: t.org(), ID: t.id()})
		if errors.Is(err, pgx.ErrNoRows) {
			return then(tx, false)
		}
		if err != nil {
			return pgxerr.Classify(err, "read a task", nil, nil)
		}
		stands, err := t.holds(ctx, b.Bot.String(), from)
		if err != nil {
			return err
		}
		return then(tx, stands)
	})
}

// holds says whether the task is still the work of bot's run: it is open
// and the bot's, or what the run, or one it follows, was started on would
// start the bot on it still, though it is another's: a comment that
// mentions it, or the task returned or finished.
func (t onTask) holds(ctx context.Context, bot string, run uuid.UUID) (bool, error) {
	cur, err := t.load(ctx, false, "")
	if err != nil {
		return false, err
	}
	if cur.DoneAt == nil && cur.Head.Assignee == bot {
		return true, nil
	}
	rows, err := t.q.RunAskedRows(ctx, db.RunAskedRowsParams{RunID: uid(run), TaskID: t.id()})
	if err != nil {
		return false, pgxerr.Classify(err, "read what a run was started for", nil, nil)
	}
	for _, r := range rows {
		said, err := t.called(ctx, bot, cur, db.WaitingRowsRow{ID: r.ID, TaskID: r.TaskID, OfType: r.OfType, OfID: r.OfID})
		if err != nil {
			return false, err
		}
		told := said.move == nil || said.move.Kind == task.MoveKind(rules.MoveReturn) ||
			said.move.Kind == task.MoveKind(rules.MoveFinish)
		if !said.closed && told {
			return true, nil
		}
	}
	return false, nil
}

func (s *Store) inbox(ctx context.Context, org, bot grn.GRN, ids []pgtype.UUID) ([]db.InboxRowsByIDRow, error) {
	var out []db.InboxRowsByIDRow
	err := s.keys.WithPages(ctx, "read what a computer asks for", func(tx pgx.Tx, _ seal.PageKeys) error {
		var err error
		out, err = db.New(tx).InboxRowsByID(ctx, db.InboxRowsByIDParams{Who: bot.String(), OrgGrn: org.String(), Ids: ids})
		return pgxerr.Classify(err, "read what waits for a bot", nil, nil)
	})
	return out, err
}

func waitingRow(r db.InboxRowsByIDRow) db.WaitingRowsRow {
	return db.WaitingRowsRow{ID: r.ID, TaskID: r.TaskID, OfType: r.OfType, OfID: r.OfID, PutAway: r.PutAway}
}
