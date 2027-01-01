package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ document.ErrandStore = (*Store)(nil)

func errandFrom(r db.CoworkErrand) (document.Errand, error) {
	org, err := grn.Parse(r.OrgGrn)
	if err != nil {
		return document.Errand{}, errorx.Wrap(err, "stored errand", errorx.KindInternal)
	}
	look, err := botlook.FromColumn(r.BotLook)
	if err != nil {
		return document.Errand{}, err
	}
	e := document.Errand{
		ID: uuidString(r.ID), Org: org, Page: uuidString(r.NodeID), Owner: r.OwnerGrn, Bot: r.BotGrn, BotName: r.BotName, BotLook: look,
		State: cowork.ErrandState(r.State), Since: r.Since.Time, Runs: int(r.Runs),
		Heard: r.HeardAt.Time,
	}
	return e.At(time.Now()), nil
}

// liveErrands answers the live errand of each of the pages ids.
func (q *queries) liveErrands(ctx context.Context, ids []pgtype.UUID) (map[string]*document.Errand, error) {
	rows, err := q.LiveErrands(ctx, ids)
	if err != nil {
		return nil, pgxerr.Classify(err, "read the tasks' errands", nil, nil)
	}
	out := map[string]*document.Errand{}
	for _, r := range rows {
		e, err := errandFrom(r)
		if err != nil {
			return nil, err
		}
		out[e.Page] = &e
	}
	return out, nil
}

// holdParty holds the owner's membership and their bot, and answers the
// bot: whatever ends one of them comes before the errand or after it,
// and then ends it. The organization's lock comes first, as in every
// change of its members, which take a member before the pages.
func holdParty(ctx context.Context, q *queries, org grn.GRN, owner, bot string) (db.HoldErrandBotRow, error) {
	var none db.HoldErrandBotRow
	if err := q.LockMoves(ctx, org.String()); err != nil {
		return none, pgxerr.Classify(err, "lock moves", nil, nil)
	}
	if _, err := q.HoldErrandMember(ctx, db.HoldErrandMemberParams{OrgGrn: org.String(), OwnerGrn: owner}); err != nil {
		return none, pgxerr.Classify(err, "read the membership", cowork.ErrTaskParty, nil)
	}
	held, err := q.HoldErrandBot(ctx, db.HoldErrandBotParams{BotGrn: bot, OwnerGrn: owner})
	return held, pgxerr.Classify(err, "read the bot", document.ErrErrandBot, nil)
}

func errandsOn(ctx context.Context, q *queries, org grn.GRN) error {
	on, err := q.OrgHasErrands(ctx, org.String())
	if err != nil {
		return pgxerr.Classify(err, "read the organization", nil, nil)
	}
	if !on {
		return document.ErrErrandOff
	}
	return nil
}

// AssignErrand implements document.ErrandStore.
func (s *Store) AssignErrand(ctx context.Context, org grn.GRN, owner, page string, d document.ErrandDraft) error {
	id, err := nodeID(d.ID)
	if err != nil {
		return errorx.New(errorx.KindInvalidArgument, "an errand's ID is a UUID")
	}
	return s.tx(ctx, org, "assign a task to a bot", func(q *queries) error {
		if err := q.oldTaskWrite(ctx); err != nil {
			return err
		}
		// The organization's lock comes before the person's, as where a
		// person is deleted.
		if err := q.LockMoves(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "lock moves", nil, nil)
		}
		if _, err := q.HoldErrandOwner(ctx, owner); err != nil {
			return pgxerr.Classify(err, "read the owner", cowork.ErrTaskParty, nil)
		}
		_, err := q.GetErrand(ctx, db.GetErrandParams{OwnerGrn: owner, ID: id})
		if err == nil {
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return pgxerr.Classify(err, "read the errand", nil, nil)
		}
		if err := errandsOn(ctx, q, org); err != nil {
			return err
		}
		bot, err := holdParty(ctx, q, org, owner, d.Bot)
		if err != nil {
			return err
		}
		cur, err := lockTask(ctx, q, org, page)
		if err != nil {
			return err
		}
		t, pid := document.TaskOf(cur), mustID(cur.ID)
		switch {
		case !t.Is():
			return cowork.ErrTask
		case t.Assignee != owner:
			return cowork.ErrTaskParty
		}
		live, err := q.liveErrands(ctx, []pgtype.UUID{pid})
		if err != nil {
			return err
		}
		has := live[cur.ID]
		switch {
		case has != nil && has.Bot == d.Bot:
			return nil
		case has != nil && has.ID != d.Replaces:
			return document.ErrErrandLive
		case bot.SwitchedOffAt.Valid:
			return document.ErrErrandBotOff
		case t.Status == cowork.StatusDone:
			return cowork.ErrTaskMove
		}
		last, err := q.lastMoves(ctx, org, cur)
		if err != nil {
			return err
		}
		if last[cur.ID].ID != d.Over {
			return document.ErrTaskMoved
		}
		if has != nil {
			if err := endErrand(ctx, q, pid, document.ErrandReplaced); err != nil {
				return err
			}
		}
		held, err := q.CountLiveErrands(ctx, owner)
		if err != nil {
			return pgxerr.Classify(err, "count the errands", nil, nil)
		}
		if held >= document.MaxErrands {
			return document.ErrErrands
		}
		if err := q.InsertErrand(ctx, db.InsertErrandParams{
			OwnerGrn: owner, ID: id, OrgGrn: org.String(), NodeID: pid, BotGrn: d.Bot, BotName: bot.Name, BotLook: bot.Look,
		}); err != nil {
			return pgxerr.Classify(err, "keep the errand", nil, document.ErrErrandLive)
		}
		if document.StatusOf(t) != cowork.StatusPlanned {
			return errandChanged(ctx, q, cur)
		}
		next, w, err := cur.Step(owner, d.Over, document.TaskStep{Move: cowork.MoveTake, Over: d.Over})
		if err != nil {
			return err
		}
		return s.keepTask(ctx, q, org, cur, next, w)
	})
}

// errandChanged tells who has the page open that its errand changed.
func errandChanged(ctx context.Context, q *queries, n document.Node) error {
	return announce(ctx, q, liveAnnouncement{Node: n.ID, Page: n.ID, Version: n.Version})
}

func endErrand(ctx context.Context, q *queries, page pgtype.UUID, why document.ErrandEnd) error {
	_, err := q.EndErrand(ctx, db.EndErrandParams{NodeID: page, Why: string(why)})
	return pgxerr.Classify(err, "end the errand", nil, nil)
}

// ReleaseErrand implements document.ErrandStore.
func (s *Store) ReleaseErrand(ctx context.Context, org grn.GRN, owner, page string) error {
	return s.tx(ctx, org, "take a task back from a bot", func(q *queries) error {
		cur, err := lockTask(ctx, q, org, page)
		if err != nil {
			return err
		}
		if document.TaskOf(cur).Assignee != owner {
			return cowork.ErrTaskParty
		}
		if err := endErrand(ctx, q, mustID(cur.ID), document.ErrandReleased); err != nil {
			return err
		}
		return errandChanged(ctx, q, cur)
	})
}

// Errand implements document.ErrandStore.
func (s *Store) Errand(ctx context.Context, owner, id string) (document.Errand, error) {
	uid, err := nodeID(id)
	if err != nil {
		return document.Errand{}, document.ErrUnknownErrand
	}
	row, err := s.reads().GetErrand(ctx, db.GetErrandParams{OwnerGrn: owner, ID: uid})
	if err != nil {
		return document.Errand{}, pgxerr.Classify(err, "read the errand", document.ErrUnknownErrand, nil)
	}
	return errandFrom(row)
}

// RestartErrand implements document.ErrandStore.
func (s *Store) RestartErrand(ctx context.Context, owner string, e document.Errand, run int) error {
	return s.tx(ctx, e.Org, "start a bot again", func(q *queries) error {
		if err := errandsOn(ctx, q, e.Org); err != nil {
			return err
		}
		bot, botErr := holdParty(ctx, q, e.Org, owner, e.Bot)
		if botErr != nil && !errors.Is(botErr, document.ErrErrandBot) {
			return botErr
		}
		cur, err := lockTask(ctx, q, e.Org, e.Page)
		if err != nil {
			return err
		}
		id := mustID(e.ID)
		row, err := q.HoldErrand(ctx, db.HoldErrandParams{OwnerGrn: owner, ID: id})
		if err != nil {
			return pgxerr.Classify(err, "read the errand", document.ErrUnknownErrand, nil)
		}
		now, err := errandFrom(row)
		if err != nil || now.State != cowork.ErrandStopped || now.Runs != run {
			return err
		}
		if botErr != nil {
			return botErr
		}
		if bot.SwitchedOffAt.Valid {
			return document.ErrErrandBotOff
		}
		if row.State != string(now.State) {
			// The clock stopped it, which is written before it waits
			// again, so that its audit says so.
			if err := q.StopWaitingErrand(ctx, db.StopWaitingErrandParams{
				OwnerGrn: owner, ID: id, Since: pgtype.Timestamptz{Time: now.Since, Valid: true},
			}); err != nil {
				return pgxerr.Classify(err, "stop the errand", nil, nil)
			}
		}
		if err := q.AwaitErrand(ctx, db.AwaitErrandParams{OwnerGrn: owner, ID: id, StartOver: row.StartOver}); err != nil {
			return pgxerr.Classify(err, "start the errand again", nil, nil)
		}
		return errandChanged(ctx, q, cur)
	})
}

// unheard and waited are the clock's limits as the queries take them.
const (
	unheard = int32(document.MaxErrandSilence / time.Second)
	waited  = int32(document.MaxErrandWait / time.Second)
)

func runFrom(r db.CoworkErrand) (document.ErrandRun, error) {
	e, err := errandFrom(r)
	return document.ErrandRun{Errand: e, Conversation: int(r.Conversation.Int32), Fresh: r.Fresh}, err
}

// TakeErrand implements document.ErrandStore. The session is held
// before the errands, as where it ends, and after the organization's
// lock, as where its person is deleted.
func (s *Store) TakeErrand(ctx context.Context, owner string, e document.Errand, by document.ErrandTaker) (document.ErrandRun, error) {
	var run document.ErrandRun
	session, err := nodeID(by.Session)
	if err != nil {
		return run, errorx.New(errorx.KindUnauthenticated, "no session")
	}
	err = s.tx(ctx, e.Org, "begin a run", func(q *queries) error {
		if err := q.LockMoves(ctx, e.Org.String()); err != nil {
			return pgxerr.Classify(err, "lock moves", nil, nil)
		}
		if _, err := q.HoldErrandSession(ctx, db.HoldErrandSessionParams{ID: session, OwnerGrn: owner}); err != nil {
			return pgxerr.Classify(err, "read the session", errorx.New(errorx.KindUnauthenticated, "no session"), nil)
		}
		if err := errandsOn(ctx, q, e.Org); err != nil {
			return err
		}
		bot, botErr := holdParty(ctx, q, e.Org, owner, e.Bot)
		if botErr != nil && !errors.Is(botErr, document.ErrErrandBot) {
			return botErr
		}
		cur, err := lockTask(ctx, q, e.Org, e.Page)
		if err != nil {
			return err
		}
		id := mustID(e.ID)
		row, err := q.HoldErrand(ctx, db.HoldErrandParams{OwnerGrn: owner, ID: id})
		if err != nil {
			return pgxerr.Classify(err, "read the errand", document.ErrUnknownErrand, nil)
		}
		if run, err = runFrom(row); err != nil {
			return err
		}
		switch {
		case run.Errand.State == cowork.ErrandWorking && row.SessionID == session && row.RunKey.String == by.Key:
			return nil
		case run.Errand.State != cowork.ErrandWaiting:
			return document.ErrErrandState
		case botErr != nil:
			return botErr
		case bot.SwitchedOffAt.Valid:
			return document.ErrErrandBotOff
		}
		pc, err := q.ErrandBotPC(ctx, db.ErrandBotPCParams{BotGrn: e.Bot, OwnerGrn: owner})
		if err != nil {
			return pgxerr.Classify(err, "read the bot's PC", document.ErrErrandBot, nil)
		}
		if !pc.Valid || pc.String != by.PC {
			return document.ErrErrandPC
		}
		was, err := q.LastErrandConversation(ctx, db.LastErrandConversationParams{NodeID: row.NodeID, BotGrn: e.Bot})
		if err != nil {
			return pgxerr.Classify(err, "read the conversation", nil, nil)
		}
		// The task may have readers who may not read what the last
		// conversation did, or its owner had it start over, and then this
		// run begins another.
		goes := was > 0 && !row.StartOver
		if goes {
			past, err := conversationMisses(ctx, q, e.Org, conversation{task: row.NodeID, bot: e.Bot, number: was, owner: owner, errand: id}, row.NodeID, by.Asked)
			if err != nil && !errors.Is(err, document.ErrErrandReadMore) {
				return err
			}
			goes = err == nil && len(past) == 0
		}
		if !goes {
			was++
		}
		if row, err = q.TakeErrand(ctx, db.TakeErrandParams{
			OwnerGrn: owner, ID: id, SessionID: session, RunKey: by.Key, Conversation: was, Fresh: !goes,
		}); err != nil {
			return pgxerr.Classify(err, "begin the run", nil, nil)
		}
		if run, err = runFrom(row); err != nil {
			return err
		}
		return errandChanged(ctx, q, cur)
	})
	if err != nil {
		return document.ErrandRun{}, err
	}
	return run, nil
}

// RunOf implements document.ErrandStore.
func (s *Store) RunOf(ctx context.Context, w document.ErrandWord) (int, error) {
	id, err := nodeID(w.ID)
	if err != nil {
		return 0, document.ErrUnknownErrand
	}
	row, err := s.reads().GetErrand(ctx, db.GetErrandParams{OwnerGrn: w.Owner, ID: id})
	if err != nil {
		return 0, pgxerr.Classify(err, "read the errand", document.ErrUnknownErrand, nil)
	}
	e, err := errandFrom(row)
	if err != nil {
		return 0, err
	}
	if e.State != cowork.ErrandWorking || e.Bot != w.Bot || uuidString(row.SessionID) != w.Session || row.RunKey.String != w.Key {
		return 0, document.ErrErrandState
	}
	return e.Runs, nil
}

// HearErrand implements document.ErrandStore.
func (s *Store) HearErrand(ctx context.Context, w document.ErrandWord) (document.Errand, error) {
	id, err := nodeID(w.ID)
	if err != nil {
		return document.Errand{}, document.ErrUnknownErrand
	}
	session, err := nodeID(w.Session)
	if err != nil {
		return document.Errand{}, document.ErrErrandState
	}
	q := s.reads()
	row, err := q.HearErrand(ctx, db.HearErrandParams{
		OwnerGrn: w.Owner, ID: id, BotGrn: w.Bot, Run: int32(w.Run), SessionID: session, RunKey: w.Key, UnheardSeconds: unheard,
	})
	if err == nil {
		return s.stillTheirs(ctx, row)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return document.Errand{}, pgxerr.Classify(err, "hear the run", nil, nil)
	}
	if _, err := q.LapseErrand(ctx, db.LapseErrandParams{OwnerGrn: w.Owner, ID: id, UnheardSeconds: unheard}); err != nil {
		return document.Errand{}, pgxerr.Classify(err, "stop the run", nil, nil)
	}
	e, err := s.Errand(ctx, w.Owner, w.ID)
	switch {
	case err != nil:
		return document.Errand{}, err
	case e.State == cowork.ErrandOver:
		return document.Errand{}, document.ErrErrandOver
	}
	if err := errandsOn(ctx, q, e.Org); err != nil {
		return document.Errand{}, err
	}
	return document.Errand{}, document.ErrErrandState
}

// StopErrand implements document.ErrandStore.
func (s *Store) StopErrand(ctx context.Context, owner, id, session string, run int, why document.ErrandStop) error {
	e, err := s.Errand(ctx, owner, id)
	if err != nil {
		return err
	}
	held, err := nodeID(session)
	if err != nil {
		return errorx.New(errorx.KindUnauthenticated, "no session")
	}
	if e.State != cowork.ErrandWorking {
		return nil
	}
	return s.tx(ctx, e.Org, "end a run", func(q *queries) error {
		cur, err := lockTask(ctx, q, e.Org, e.Page)
		if err != nil {
			return err
		}
		n, err := q.StopErrand(ctx, db.StopErrandParams{
			OwnerGrn: owner, ID: mustID(e.ID), Run: int32(run), SessionID: held, Why: string(why), UnheardSeconds: unheard,
		})
		if err != nil || n == 0 {
			return pgxerr.Classify(err, "end the run", nil, nil)
		}
		return errandChanged(ctx, q, cur)
	})
}

// ErrandsOf implements document.ErrandStore.
func (s *Store) ErrandsOf(ctx context.Context, owner, pc, session string) ([]document.Errand, error) {
	held, err := nodeID(session)
	if err != nil {
		return nil, errorx.New(errorx.KindUnauthenticated, "no session")
	}
	rows, err := s.reads().ErrandsOfPC(ctx, db.ErrandsOfPCParams{OwnerGrn: owner, Pc: pc, SessionID: held})
	if err != nil {
		return nil, pgxerr.Classify(err, "list the errands", nil, nil)
	}
	var out []document.Errand
	for _, r := range rows {
		e, err := errandFrom(r)
		if err != nil {
			return nil, err
		}
		if e.State == cowork.ErrandWaiting || e.State == cowork.ErrandWorking {
			out = append(out, e)
		}
	}
	return out, nil
}

// ErrandWaits implements document.ErrandStore.
func (s *Store) ErrandWaits(ctx context.Context, owner, runner string) (bool, error) {
	waits, err := s.reads().ErrandWaits(ctx, db.ErrandWaitsParams{OwnerGrn: owner, Runner: runner, WaitSeconds: waited})
	return waits, pgxerr.Classify(err, "read whether an errand waits", nil, nil)
}

// ErrandClosed implements document.ErrandStore. Only what is read to be
// so is said: a page that cannot be read is an error.
func (s *Store) ErrandClosed(ctx context.Context, e document.Errand) (document.ErrandClosed, error) {
	q := s.reads()
	row, err := q.GetErrand(ctx, db.GetErrandParams{OwnerGrn: e.Owner, ID: mustID(e.ID)})
	if err != nil {
		return document.ErrandClosed{}, pgxerr.Classify(err, "read the errand", document.ErrUnknownErrand, nil)
	}
	in, err := q.ErrandOwnerIn(ctx, db.ErrandOwnerInParams{OrgGrn: e.Org.String(), OwnerGrn: e.Owner})
	switch {
	case err != nil:
		return document.ErrandClosed{}, pgxerr.Classify(err, "read the membership", nil, nil)
	case !in && row.LeftAt.Valid:
		return document.ErrandClosed{Why: document.ErrandOwnerLeft, At: row.LeftAt.Time}, nil
	case row.GoneAt.Valid:
		return document.ErrandClosed{Why: document.ErrandPageGone, At: row.GoneAt.Time}, nil
	}
	n, err := s.Node(ctx, e.Org, e.Page)
	switch {
	case err != nil:
		return document.ErrandClosed{}, err
	case n.TrashedAt != nil:
		return document.ErrandClosed{Why: document.ErrandPageGone, At: *n.TrashedAt}, nil
	}
	if t := document.TaskOf(n); !t.Is() || document.StatusOf(t) != cowork.StatusDone {
		return document.ErrandClosed{}, nil
	}
	last, err := q.lastMoves(ctx, e.Org, n)
	if err != nil {
		return document.ErrandClosed{}, err
	}
	return document.ErrandClosed{Why: document.ErrandTaskDone, At: last[n.ID].At}, nil
}

// stillTheirs is the errand of a row whose task is its owner's to do.
// The change that gave the task on or finished it ends the errand
// itself, but a server of before that is still running does not.
func (s *Store) stillTheirs(ctx context.Context, row db.CoworkErrand) (document.Errand, error) {
	e, err := errandFrom(row)
	if err != nil {
		return document.Errand{}, err
	}
	n, err := s.Node(ctx, e.Org, e.Page)
	if err != nil {
		return document.Errand{}, err
	}
	t := document.TaskOf(n)
	if n.TrashedAt == nil && t.Is() && t.Assignee == e.Owner && document.StatusOf(t) != cowork.StatusDone {
		return e, nil
	}
	if err := s.EndErrand(ctx, e.Owner, e.ID, document.EndOf(t)); err != nil {
		return document.Errand{}, err
	}
	return document.Errand{}, document.ErrErrandOver
}

// EndErrand implements document.ErrandStore.
func (s *Store) EndErrand(ctx context.Context, owner, id string, why document.ErrandEnd) error {
	uid, err := nodeID(id)
	if err != nil {
		return document.ErrUnknownErrand
	}
	_, err = s.reads().EndErrandOf(ctx, db.EndErrandOfParams{OwnerGrn: owner, ID: uid, Why: string(why)})
	return pgxerr.Classify(err, "end the errand", nil, nil)
}

// LiveErrands implements document.ErrandStore.
func (s *Store) LiveErrands(ctx context.Context, owner string) ([]document.Errand, error) {
	rows, err := s.reads().LiveErrandsOfOwner(ctx, owner)
	if err != nil {
		return nil, pgxerr.Classify(err, "list the errands", nil, nil)
	}
	out := make([]document.Errand, 0, len(rows))
	for _, r := range rows {
		e, err := errandFrom(r)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}
