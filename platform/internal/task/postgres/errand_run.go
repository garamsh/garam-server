package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// unheard and waited are the clock's limits as the queries take them.
const (
	unheard = int32(task.MaxErrandSilence / time.Second)
	waited  = int32(task.MaxErrandWait / time.Second)
)

func ownErrandFrom(r db.TaskErrand) (task.OwnErrand, error) {
	org, err := grn.Parse(r.OrgGrn)
	if err != nil {
		return task.OwnErrand{}, errorx.Wrap(err, "stored errand", errorx.KindInternal)
	}
	e, err := errandFrom(r)
	if err != nil {
		return task.OwnErrand{}, err
	}
	return task.OwnErrand{
		Errand: *e, Org: org, Task: uuid.UUID(r.TaskID.Bytes).String(),
		Clean:        r.CleanRun.Valid && r.CleanRun.Int32 == r.Runs,
		Conversation: int(r.Conversation.Int32),
	}, nil
}

// plain runs fn in one transaction that opens nothing.
func (s *Store) plain(ctx context.Context, what string, fn func(*db.Queries) error) error {
	return s.keys.WithPages(ctx, what, func(tx pgx.Tx, _ seal.PageKeys) error { return fn(db.New(tx)) })
}

func ownErrand(ctx context.Context, q *db.Queries, owner, id string) (db.TaskErrand, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return db.TaskErrand{}, task.ErrUnknownErrand
	}
	row, err := q.OwnTaskErrand(ctx, db.OwnTaskErrandParams{OwnerGrn: owner, ID: uid(parsed)})
	return row, pgxerr.Classify(err, "read the errand", task.ErrUnknownErrand, nil)
}

// OwnErrand implements task.ErrandRuns.
func (s *Store) OwnErrand(ctx context.Context, owner, id string) (task.OwnErrand, error) {
	var out task.OwnErrand
	err := s.plain(ctx, "read an errand", func(q *db.Queries) error {
		row, err := ownErrand(ctx, q, owner, id)
		if err != nil {
			return err
		}
		out, err = ownErrandFrom(row)
		return err
	})
	return out, err
}

// LiveErrands implements task.ErrandRuns.
func (s *Store) LiveErrands(ctx context.Context, owner string) ([]task.OwnErrand, error) {
	var out []task.OwnErrand
	err := s.plain(ctx, "list the errands", func(q *db.Queries) error {
		rows, err := q.LiveTaskErrandsOfOwner(ctx, owner)
		if err != nil {
			return pgxerr.Classify(err, "list the errands", nil, nil)
		}
		for _, r := range rows {
			e, err := ownErrandFrom(r)
			if err != nil {
				return err
			}
			out = append(out, e)
		}
		return nil
	})
	return out, err
}

// ErrandBots implements task.ErrandRuns.
func (s *Store) ErrandBots(ctx context.Context, org grn.GRN, ids []string) (map[string]task.ErrandBot, error) {
	out := map[string]task.ErrandBot{}
	err := s.plain(ctx, "read the bots of errands", func(q *db.Queries) error {
		rows, err := q.TaskErrandBots(ctx, db.TaskErrandBotsParams{OrgGrn: org.String(), Ids: ids})
		if err != nil {
			return pgxerr.Classify(err, "read the bots of errands", nil, nil)
		}
		for _, r := range rows {
			look, err := botlook.FromColumn(r.BotLook)
			if err != nil {
				return err
			}
			out[r.BotGrn] = task.ErrandBot{Name: r.BotName, Look: look}
		}
		return nil
	})
	return out, err
}

// ErrandsOfPC implements task.ErrandRuns.
func (s *Store) ErrandsOfPC(ctx context.Context, owner, pc, session string) ([]task.OwnErrand, error) {
	held, err := uuid.Parse(session)
	if err != nil {
		return nil, task.ErrErrandSession
	}
	var out []task.OwnErrand
	err = s.plain(ctx, "list the errands", func(q *db.Queries) error {
		rows, err := q.TaskErrandsOfPC(ctx, db.TaskErrandsOfPCParams{OwnerGrn: owner, Pc: pc, SessionID: uid(held)})
		if err != nil {
			return pgxerr.Classify(err, "list the errands", nil, nil)
		}
		for _, r := range rows {
			e, err := ownErrandFrom(r)
			if err != nil {
				return err
			}
			if e.State == rules.ErrandWaiting || e.State == rules.ErrandWorking {
				out = append(out, e)
			}
		}
		return nil
	})
	return out, err
}

// ofErrand runs fn in one transaction on the task of e.
func (s *Store) ofErrand(ctx context.Context, e task.OwnErrand, what string, fn func(onTask) error) error {
	return s.on(ctx, e.Org, e.Task, what, fn)
}

// lockTaskOf holds the task's row against whatever else writes it.
func (t onTask) lockTaskOf(ctx context.Context) error {
	_, err := t.q.LockTask(ctx, db.LockTaskParams{OrgGrn: t.org(), ID: t.id()})
	// A task that was deleted ended its errand, which its row says.
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return pgxerr.Classify(err, "read a task", nil, nil)
}

func (t onTask) heldErrand(ctx context.Context, owner string, id pgtype.UUID) (db.TaskErrand, error) {
	row, err := t.q.HoldTaskErrand(ctx, db.HoldTaskErrandParams{OwnerGrn: owner, ID: id})
	return row, pgxerr.Classify(err, "read the errand", task.ErrUnknownErrand, nil)
}

// mayRunOn is whether the errand's organization and owner still let a
// run of it be: the owner's membership and bot are held. A bot that is
// not there is answered apart, since the errand is over then.
func (t onTask) mayRunOn(ctx context.Context, owner, bot string) (db.HoldErrandBotRow, error, error) {
	held, err := t.errandParty(ctx, owner, bot)
	if errors.Is(err, task.ErrErrandBot) {
		return held, err, nil
	}
	return held, nil, err
}

func (t onTask) markErrand(ctx context.Context, owner string, id pgtype.UUID) error {
	err := t.q.MarkTaskErrand(ctx, db.MarkTaskErrandParams{OwnerGrn: owner, ID: id})
	return pgxerr.Classify(err, "mark the run", nil, nil)
}

// MarkErrand implements task.ErrandRuns.
func (s *Store) MarkErrand(ctx context.Context, owner, id string) error {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return task.ErrUnknownErrand
	}
	return s.plain(ctx, "mark the run", func(q *db.Queries) error {
		err := q.MarkTaskErrand(ctx, db.MarkTaskErrandParams{OwnerGrn: owner, ID: uid(parsed)})
		return pgxerr.Classify(err, "mark the run", nil, nil)
	})
}

// TakeErrand implements task.ErrandRuns. A run goes on in the errand's
// last conversation where by says it may, and otherwise begins one,
// which has read nothing. The session is held before the
// errands, as where it ends, and after the organization's lock, as
// where its person is deleted.
func (s *Store) TakeErrand(ctx context.Context, owner string, e task.OwnErrand, by task.ErrandTaker) (task.ErrandRun, error) {
	var run task.ErrandRun
	session, err := uuid.Parse(by.Session)
	if err != nil {
		return run, task.ErrErrandSession
	}
	id, err := uuid.Parse(e.ID)
	if err != nil {
		return run, task.ErrUnknownErrand
	}
	err = s.ofErrand(ctx, e, "begin a run", func(t onTask) error {
		if err := t.hold(ctx, true); err != nil {
			return err
		}
		if _, err := t.q.HoldErrandSession(ctx, db.HoldErrandSessionParams{ID: uid(session), OwnerGrn: owner}); err != nil {
			return pgxerr.Classify(err, "read the session", task.ErrErrandSession, nil)
		}
		bot, botErr, err := t.mayRunOn(ctx, owner, e.Bot)
		if err != nil {
			return err
		}
		if err := t.lockTaskOf(ctx); err != nil {
			return err
		}
		row, err := t.heldErrand(ctx, owner, uid(id))
		if err != nil {
			return err
		}
		if run, err = runFrom(row); err != nil {
			return err
		}
		switch {
		case run.Errand.State == rules.ErrandWorking && row.SessionID == uid(session) && row.RunKey.String == by.Key:
			if by.Clean {
				return nil
			}
			return t.markErrand(ctx, owner, uid(id))
		case run.Errand.State != rules.ErrandWaiting:
			return task.ErrErrandState
		case botErr != nil:
			return botErr
		case bot.SwitchedOffAt.Valid:
			return task.ErrErrandBotOff
		}
		pc, err := t.q.ErrandBotPC(ctx, db.ErrandBotPCParams{BotGrn: e.Bot, OwnerGrn: owner})
		if err != nil {
			return pgxerr.Classify(err, "read the bot's PC", task.ErrErrandBot, nil)
		}
		if !pc.Valid || pc.String != by.PC {
			return task.ErrErrandPC
		}
		was, err := t.q.LastTaskConversation(ctx, db.LastTaskConversationParams{OrgGrn: t.org(), TaskID: t.id(), BotGrn: e.Bot})
		if err != nil {
			return pgxerr.Classify(err, "read the conversation", nil, nil)
		}
		// The task may have readers who may not read what the last
		// conversation did, or its owner had it start over, and then this
		// run begins another.
		goes, clean := false, by.Clean
		if was > 0 && !row.StartOver && by.Goes != nil {
			var now task.State
			if err := t.people(ctx, &now); err != nil {
				return err
			}
			if goes, err = by.Goes(ctx, t.tx, now.People, int(was)); err != nil {
				return err
			}
		}
		if !goes {
			was++
		} else if clean {
			// What the conversation holds, the run begins with.
			marked, err := t.q.TaskConversationMarked(ctx, db.TaskConversationMarkedParams{OrgGrn: t.org(), TaskID: t.id(), BotGrn: e.Bot, Conversation: was})
			if err != nil {
				return pgxerr.Classify(err, "read the conversation", nil, nil)
			}
			clean = !marked
		}
		if row, err = t.q.TakeTaskErrand(ctx, db.TakeTaskErrandParams{
			OwnerGrn: owner, ID: uid(id), SessionID: uid(session), RunKey: by.Key, Conversation: was, Fresh: !goes, Clean: clean,
		}); err != nil {
			return pgxerr.Classify(err, "begin the run", nil, nil)
		}
		run, err = runFrom(row)
		return err
	})
	if err != nil {
		return task.ErrandRun{}, err
	}
	return run, nil
}

func runFrom(r db.TaskErrand) (task.ErrandRun, error) {
	e, err := ownErrandFrom(r)
	return task.ErrandRun{Errand: e, Conversation: int(r.Conversation.Int32), Fresh: r.Fresh}, err
}

// LastConversation implements task.ErrandRuns.
func (s *Store) LastConversation(ctx context.Context, org grn.GRN, taskID, bot string) (int, error) {
	id, err := uuid.Parse(taskID)
	if err != nil {
		return 0, task.ErrNotFound
	}
	var out int32
	err = s.plain(ctx, "read the conversation", func(q *db.Queries) error {
		out, err = q.LastTaskConversation(ctx, db.LastTaskConversationParams{OrgGrn: org.String(), TaskID: uid(id), BotGrn: bot})
		return pgxerr.Classify(err, "read the conversation", nil, nil)
	})
	return int(out), err
}

// StopErrand implements task.ErrandRuns.
func (s *Store) StopErrand(ctx context.Context, owner, id, session string, run int, why task.ErrandStop) error {
	held, err := uuid.Parse(session)
	if err != nil {
		return task.ErrErrandSession
	}
	return s.plain(ctx, "end a run", func(q *db.Queries) error {
		row, err := ownErrand(ctx, q, owner, id)
		if err != nil {
			return err
		}
		_, err = q.StopTaskErrand(ctx, db.StopTaskErrandParams{
			OwnerGrn: owner, ID: row.ID, Run: int32(run), SessionID: uid(held), Why: string(why), UnheardSeconds: unheard,
		})
		return pgxerr.Classify(err, "end the run", nil, nil)
	})
}

// RestartErrand implements task.ErrandRuns.
func (s *Store) RestartErrand(ctx context.Context, owner string, e task.OwnErrand, run int) error {
	id, err := uuid.Parse(e.ID)
	if err != nil {
		return task.ErrUnknownErrand
	}
	return s.ofErrand(ctx, e, "start a bot again", func(t onTask) error {
		if err := t.hold(ctx, true); err != nil {
			return err
		}
		bot, botErr, err := t.mayRunOn(ctx, owner, e.Bot)
		if err != nil {
			return err
		}
		if err := t.lockTaskOf(ctx); err != nil {
			return err
		}
		row, err := t.heldErrand(ctx, owner, uid(id))
		if err != nil {
			return err
		}
		now, err := ownErrandFrom(row)
		if err != nil || now.State != rules.ErrandStopped || now.Runs != run {
			return err
		}
		if botErr != nil {
			return botErr
		}
		if bot.SwitchedOffAt.Valid {
			return task.ErrErrandBotOff
		}
		if row.State != string(now.State) {
			// The clock stopped it, which is written before it waits
			// again, so that its audit says so.
			if err := t.q.StopWaitingTaskErrand(ctx, db.StopWaitingTaskErrandParams{
				OwnerGrn: owner, ID: uid(id), Since: pgtype.Timestamptz{Time: now.Since, Valid: true},
			}); err != nil {
				return pgxerr.Classify(err, "stop the errand", nil, nil)
			}
		}
		return pgxerr.Classify(t.q.AwaitTaskErrand(ctx, db.AwaitTaskErrandParams{
			OwnerGrn: owner, ID: uid(id), StartOver: row.StartOver,
		}), "start the errand again", nil, nil)
	})
}

// RunOf implements task.ErrandRuns.
func (s *Store) RunOf(ctx context.Context, w task.ErrandWord) (int, error) {
	var run int
	err := s.plain(ctx, "read the errand", func(q *db.Queries) error {
		row, err := ownErrand(ctx, q, w.Owner, w.ID)
		if err != nil {
			return err
		}
		e, err := ownErrandFrom(row)
		if err != nil {
			return err
		}
		if e.State != rules.ErrandWorking || !isRun(row, w) {
			return task.ErrErrandState
		}
		run = e.Runs
		return nil
	})
	return run, err
}

// isRun reports whether w is of the bot, the session and the key of the
// run of row.
func isRun(row db.TaskErrand, w task.ErrandWord) bool {
	session, err := uuid.Parse(w.Session)
	return err == nil && row.SessionID == uid(session) && row.RunKey.String == w.Key && row.BotGrn == w.Bot
}

// HearErrand implements task.ErrandRuns. A run not heard from in time is
// written as stopped, which the transaction keeps though it refuses.
func (s *Store) HearErrand(ctx context.Context, w task.ErrandWord) (task.OwnErrand, error) {
	id, err := uuid.Parse(w.ID)
	if err != nil {
		return task.OwnErrand{}, task.ErrUnknownErrand
	}
	session, err := uuid.Parse(w.Session)
	if err != nil {
		return task.OwnErrand{}, task.ErrErrandState
	}
	var out task.OwnErrand
	var refused error
	err = s.plain(ctx, "hear the run", func(q *db.Queries) error {
		row, err := q.HearTaskErrand(ctx, db.HearTaskErrandParams{
			OwnerGrn: w.Owner, ID: uid(id), BotGrn: w.Bot, Run: int32(w.Run), SessionID: uid(session), RunKey: w.Key,
			UnheardSeconds: unheard,
		})
		if err == nil {
			if out, err = ownErrandFrom(row); err != nil {
				return err
			}
			marked, err := q.MarkErrandOfMarkedTask(ctx, db.MarkErrandOfMarkedTaskParams{OwnerGrn: w.Owner, ID: uid(id)})
			out.Clean = out.Clean && marked == 0
			return pgxerr.Classify(err, "mark the run", nil, nil)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return pgxerr.Classify(err, "hear the run", nil, nil)
		}
		if _, err := q.LapseTaskErrand(ctx, db.LapseTaskErrandParams{
			OwnerGrn: w.Owner, ID: uid(id), UnheardSeconds: unheard,
		}); err != nil {
			return pgxerr.Classify(err, "stop the run", nil, nil)
		}
		if row, err = ownErrand(ctx, q, w.Owner, w.ID); err != nil {
			return err
		}
		refused, err = whyUnheard(ctx, q, row)
		return err
	})
	if err == nil {
		err = refused
	}
	if err != nil {
		return task.OwnErrand{}, err
	}
	return out, nil
}

// whyUnheard is what a word of no run at work is refused as.
func whyUnheard(ctx context.Context, q *db.Queries, row db.TaskErrand) (error, error) {
	e, err := ownErrandFrom(row)
	switch {
	case err != nil:
		return nil, err
	case e.State == rules.ErrandOver:
		return task.ErrErrandOver, nil
	}
	on, err := q.OrgHasErrands(ctx, row.OrgGrn)
	switch {
	case err != nil:
		return nil, pgxerr.Classify(err, "read the organization", nil, nil)
	case !on:
		return task.ErrErrandOff, nil
	}
	return task.ErrErrandState, nil
}

// underRun holds the errand by writes under against whatever ends it,
// after the task's row, and refuses a write where its run is no longer
// the one at work on the task, or where not everybody in the task, who
// are people, may read what it has read. Nobody else's write is asked
// anything.
func (t onTask) underRun(ctx context.Context, by task.Actor, people []string) error {
	w := by.Under
	if w == nil {
		return nil
	}
	id, err := uuid.Parse(w.ID)
	if err != nil {
		return task.ErrUnknownErrand
	}
	row, err := t.heldErrand(ctx, w.Owner, uid(id))
	if err != nil {
		return err
	}
	e, err := ownErrandFrom(row)
	switch {
	case err != nil:
		return err
	case e.State == rules.ErrandOver:
		return task.ErrErrandOver
	case e.State != rules.ErrandWorking || e.Runs != w.Run || !isRun(row, *w) || row.TaskID != t.id():
		return task.ErrErrandState
	}
	if w.May != nil {
		return w.May(ctx, t.tx, people)
	}
	return nil
}

// ErrandClosed implements task.ErrandRuns.
func (s *Store) ErrandClosed(ctx context.Context, e task.OwnErrand) (task.ErrandClosed, error) {
	var out task.ErrandClosed
	err := s.plain(ctx, "read whether an errand's task is over", func(q *db.Queries) error {
		row, err := ownErrand(ctx, q, e.Owner, e.ID)
		if err != nil {
			return err
		}
		in, err := q.TaskErrandOwnerIn(ctx, db.TaskErrandOwnerInParams{OrgGrn: row.OrgGrn, OwnerGrn: row.OwnerGrn})
		switch {
		case err != nil:
			return pgxerr.Classify(err, "read the membership", nil, nil)
		case !in && row.LeftAt.Valid:
			out = task.ErrandClosed{Why: task.ErrandOwnerLeft, At: row.LeftAt.Time}
			return nil
		case row.GoneAt.Valid:
			out = task.ErrandClosed{Why: task.ErrandTaskGone, At: row.GoneAt.Time}
			return nil
		}
		done, err := q.TaskDoneAt(ctx, db.TaskDoneAtParams{OrgGrn: row.OrgGrn, ID: row.TaskID})
		if err != nil {
			return pgxerr.Classify(err, "read the task", task.ErrNotFound, nil)
		}
		if done.Valid {
			out = task.ErrandClosed{Why: task.ErrandTaskDone, At: done.Time}
		}
		return nil
	})
	return out, err
}

// ErrandWaits implements task.ErrandRuns.
func (s *Store) ErrandWaits(ctx context.Context, owner, runner string) (bool, error) {
	var waits bool
	err := s.plain(ctx, "read whether an errand waits", func(q *db.Queries) error {
		var err error
		waits, err = q.TaskErrandWaits(ctx, db.TaskErrandWaitsParams{OwnerGrn: owner, Runner: runner, WaitSeconds: waited})
		return pgxerr.Classify(err, "read whether an errand waits", nil, nil)
	})
	return waits, err
}

// EndErrand implements task.ErrandRuns.
func (s *Store) EndErrand(ctx context.Context, owner, id string, why task.ErrandEnd) error {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return task.ErrUnknownErrand
	}
	return s.plain(ctx, "end an errand", func(q *db.Queries) error {
		return pgxerr.Classify(q.EndOwnTaskErrand(ctx, db.EndOwnTaskErrandParams{
			OwnerGrn: owner, ID: uid(parsed), Why: string(why),
		}), "end the errand", nil, nil)
	})
}

// HoldErrandRun implements task.ErrandRuns.
func (s *Store) HoldErrandRun(ctx context.Context, tx any, org grn.GRN, w task.ErrandWord) (task.ErrandHeld, error) {
	var out task.ErrandHeld
	in, ok := tx.(pgx.Tx)
	if !ok {
		return out, errorx.New(errorx.KindInternal, "no transaction to hold the run in")
	}
	q := db.New(in)
	row, err := ownErrand(ctx, q, w.Owner, w.ID)
	if err != nil {
		return out, err
	}
	if row.OrgGrn != org.String() {
		return out, task.ErrUnknownErrand
	}
	t := onTask{q: q, tx: in, key: taskKey{org: org, task: uuid.UUID(row.TaskID.Bytes)}}
	if err := t.hold(ctx, false); err != nil {
		return out, err
	}
	if err := t.lockTaskOf(ctx); err != nil {
		return out, err
	}
	var now task.State
	if err := t.people(ctx, &now); err != nil {
		return out, err
	}
	if err := t.underRun(ctx, task.Actor{ID: w.Owner, Under: &w}, now.People); err != nil {
		return out, err
	}
	links, err := q.ListLinks(ctx, db.ListLinksParams{OrgGrn: t.org(), Ids: []pgtype.UUID{t.id()}})
	if err != nil {
		return out, pgxerr.Classify(err, "read what a task links", nil, nil)
	}
	for _, l := range links {
		out.Links = append(out.Links, task.Link{Service: l.Service, Target: l.Target, Locator: l.Locator})
	}
	look, err := botlook.FromColumn(row.BotLook)
	if err != nil {
		return out, err
	}
	out.Task, out.People = uuid.UUID(row.TaskID.Bytes).String(), now.People
	out.Conversation, out.Bot = int(row.Conversation.Int32), task.ErrandBot{Name: row.BotName, Look: look}
	return out, nil
}

// SignedErrands implements task.ErrandRuns.
func (s *Store) SignedErrands(ctx context.Context, tx any, org grn.GRN, ids []string) ([]task.ErrandSigned, error) {
	parsed := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		if u, err := uuid.Parse(id); err == nil {
			parsed = append(parsed, uid(u))
		}
	}
	var rows []db.SignedTaskErrandsRow
	read := func(q *db.Queries) (err error) {
		rows, err = q.SignedTaskErrands(ctx, db.SignedTaskErrandsParams{OrgGrn: org.String(), Ids: parsed})
		return pgxerr.Classify(err, "read who wrote on an errand", nil, nil)
	}
	var err error
	if in, ok := tx.(pgx.Tx); ok && in != nil {
		err = read(db.New(in))
	} else {
		err = s.plain(ctx, "read who wrote on an errand", read)
	}
	if err != nil {
		return nil, err
	}
	out := make([]task.ErrandSigned, len(rows))
	for i, r := range rows {
		look, err := botlook.FromColumn(r.BotLook)
		if err != nil {
			return nil, err
		}
		out[i] = task.ErrandSigned{
			ID: uuid.UUID(r.ID.Bytes).String(), Owner: r.OwnerGrn, Bot: r.BotGrn,
			Named: task.ErrandBot{Name: r.BotName, Look: look},
		}
	}
	return out, nil
}
