package postgres

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/botrun/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
)

// past is the refusal of a limit whose oldest counted start was at.
func past(which error, at time.Time) error {
	return &botrun.Limited{Err: which, After: max(time.Second, time.Until(at.Add(time.Hour)))}
}

// full is the refusal of [botrun.MaxOpen]: one nobody renews is ended
// after [botrun.RenewWithin].
func full() error {
	return &botrun.Limited{Err: botrun.ErrTooMany, After: botrun.RenewWithin}
}

// Made answers the run that the request of b made, told to stop where it
// is over, and false where it made none. It is botrun.ErrState where it
// made a run that b does not ask for.
func (s *Store) Made(ctx context.Context, b botrun.Beginning) (botrun.Standing, bool, error) {
	request, ok := parse(b.Request)
	_, session, err := place(botrun.Place{Session: b.Session})
	if !ok || err != nil {
		return botrun.Standing{}, false, cmp.Or(err, error(botrun.ErrState))
	}
	row, err := s.q.RunOfRequest(ctx, db.RunOfRequestParams{SessionID: session, BotGrn: b.Bot.String(), RequestID: request})
	if errors.Is(err, pgx.ErrNoRows) {
		return botrun.Standing{}, false, nil
	}
	if err != nil {
		return botrun.Standing{}, false, pgxerr.Classify(err, "read the run of a request", nil, nil)
	}
	rows, err := s.rowsOf(ctx, s.q, row.ID)
	if err != nil {
		return botrun.Standing{}, false, err
	}
	after := ""
	if row.AfterID.Valid {
		after = uuid.UUID(row.AfterID.Bytes).String()
	}
	asked := after == b.After && (!b.Outside || row.Outside)
	if b.After == "" {
		asked = asked && len(rows) > 0 &&
			!slices.ContainsFunc(rows, func(r string) bool { return !slices.Contains(b.Rows, r) })
	}
	if !asked {
		return botrun.Standing{}, false, botrun.ErrState
	}
	id := uuid.UUID(row.ID.Bytes).String()
	made, err := standing(ctx, s.q, id, b.Bot, botrun.Place{Session: b.Session})
	if errors.Is(err, botrun.ErrOver) {
		made, err = botrun.Standing{ID: id, Kind: botrun.Kind(row.Kind), Outside: row.Outside, ByPerson: row.ByPerson, Stopping: true}, nil
	}
	if err != nil {
		return botrun.Standing{}, false, err
	}
	made.Rows, made.Conversation = rows, row.Conversation.String
	if after == "" {
		if made.Follows, err = follows(ctx, s.q, row.ID); err != nil {
			return botrun.Standing{}, false, err
		}
	}
	if made.Kind == botrun.KindGiven {
		if made.Askers, err = s.Askers(ctx, id); err != nil {
			return botrun.Standing{}, false, err
		}
		slices.Sort(made.Askers)
	}
	return made, true, nil
}

// Before answers the run id of bot and the session, or botrun.ErrNotFound.
func (s *Store) Before(ctx context.Context, b botrun.Beginning) (botrun.Before, error) {
	id, ok := parse(b.After)
	_, session, err := place(botrun.Place{Session: b.Session})
	if !ok || err != nil {
		return botrun.Before{}, cmp.Or(err, error(botrun.ErrNotFound))
	}
	run, err := s.q.RunBefore(ctx, db.RunBeforeParams{
		ID: id, BotGrn: b.Bot.String(), SessionID: session, RenewWithin: interval(botrun.RenewWithin),
	})
	if err != nil {
		return botrun.Before{}, pgxerr.Classify(err, "read the run before", botrun.ErrNotFound, nil)
	}
	out := botrun.Before{Kind: botrun.Kind(run.Kind)}
	if run.TaskID.Valid {
		out.Task = uuid.UUID(run.TaskID.Bytes).String()
	}
	if !run.May {
		return out, botrun.ErrState
	}
	if out.Rows, err = s.rowsOf(ctx, s.q, id); err != nil {
		return out, err
	}
	kinds, err := s.q.RunRowKinds(ctx, id)
	if err != nil {
		return out, pgxerr.Classify(err, "read what a run was started for", nil, nil)
	}
	out.OfCall = slices.ContainsFunc(kinds, func(k db.RunRowKindsRow) bool { return k.OfType == ofCall })
	out.Askers, err = s.Askers(ctx, b.After)
	return out, err
}

func (s *Store) rowsOf(ctx context.Context, q *db.Queries, run pgtype.UUID) ([]string, error) {
	rows, err := q.RunRows(ctx, run)
	if err != nil {
		return nil, pgxerr.Classify(err, "read what a run was started for", nil, nil)
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = uuid.UUID(r.Bytes).String()
	}
	return out, nil
}

// LockDesk has one request at a time begin a run of the bot from the
// session, in tx. It comes before the lock of a task, and holds the
// organization first, as its deletion takes it before its tasks.
func LockDesk(ctx context.Context, tx pgx.Tx, b botrun.Beginning) error {
	q := db.New(tx)
	if err := q.ShareOrg(ctx, b.Org.String()); err != nil {
		return pgxerr.Classify(err, "hold the organization", nil, nil)
	}
	return pgxerr.Classify(q.LockRunsOf(ctx, db.LockRunsOfParams{SessionID: b.Session, BotGrn: b.Bot.String()}),
		"lock the runs of a session", nil, nil)
}

// BeginAtDesk makes, in tx, the run of g at the session of b, and marks
// its rows started. The caller holds the session's lock and the task's row
// for update, and has asked of every asker.
func BeginAtDesk(ctx context.Context, tx pgx.Tx, b botrun.Beginning, g Given, l botrun.Limits) (string, error) {
	q := db.New(tx)
	if err := startable(ctx, q, b, g, l); err != nil {
		return "", err
	}
	task := pgtype.UUID{Bytes: g.Task, Valid: true}
	conversation, err := conversation(ctx, q, g, task)
	if err != nil {
		return "", err
	}
	run, err := newDeskRun(ctx, q, b, g, pgtype.UUID{}, conversation, b.Outside)
	if err != nil {
		return "", err
	}
	for _, who := range g.Askers {
		if err := q.AddAsker(ctx, db.AddAskerParams{RunID: run, WhoGrn: who}); err != nil {
			return "", pgxerr.Classify(err, "keep who asked for a run", nil, nil)
		}
	}
	for _, row := range g.Rows {
		if err := q.KeepRunRow(ctx, db.KeepRunRowParams{RunID: run, RowID: pgtype.UUID{Bytes: row, Valid: true}}); err != nil {
			return "", pgxerr.Classify(err, "keep what a run was started for", nil, nil)
		}
	}
	if err := q.StartRunRows(ctx, run); err != nil {
		return "", pgxerr.Classify(err, "mark the rows started", nil, nil)
	}
	return uuid.UUID(run.Bytes).String(), keepDesk(ctx, q, b)
}

// GoOnAtDesk makes, in tx, the run that goes on in place of b.After,
// where that one was cut off, is gone on from once, and who asked in it
// are still asked, as g says them. The caller holds what [BeginAtDesk]'s
// does.
func GoOnAtDesk(ctx context.Context, tx pgx.Tx, b botrun.Beginning, g Given, l botrun.Limits) (string, error) {
	q := db.New(tx)
	after, ok := parse(b.After)
	_, session, err := place(botrun.Place{Session: b.Session})
	if !ok || err != nil {
		return "", cmp.Or(err, error(botrun.ErrNotFound))
	}
	before, err := q.RunBefore(ctx, db.RunBeforeParams{
		ID: after, BotGrn: b.Bot.String(), SessionID: session, RenewWithin: interval(botrun.RenewWithin),
	})
	if err != nil {
		return "", pgxerr.Classify(err, "read the run before", botrun.ErrNotFound, nil)
	}
	who, err := q.RunAskers(ctx, after)
	if err != nil {
		return "", pgxerr.Classify(err, "read who asked in a run", nil, nil)
	}
	slices.Sort(who)
	slices.Sort(g.Askers)
	begun, err := q.ChainBegunAt(ctx, after)
	if err != nil {
		return "", pgxerr.Classify(err, "read since when the work runs", nil, nil)
	}
	if !before.May || !slices.Equal(who, g.Askers) || time.Since(begun.Time) >= botrun.GivenFor {
		return "", botrun.ErrState
	}
	if err := q.CutOffRun(ctx, after); err != nil {
		return "", pgxerr.Classify(err, "end the run before", nil, nil)
	}
	if err := startable(ctx, q, b, g, l); err != nil {
		return "", err
	}
	g.Depth = int(before.Depth)
	run, err := newDeskRun(ctx, q, b, g, after, before.Conversation, b.Outside || before.Outside)
	if err != nil {
		return "", err
	}
	if err := q.CopyAskers(ctx, db.CopyAskersParams{FromRun: after, ToRun: run}); err != nil {
		return "", pgxerr.Classify(err, "keep who asked for the run before", nil, nil)
	}
	if err := q.CopyRunRows(ctx, db.CopyRunRowsParams{FromRun: after, ToRun: run}); err != nil {
		return "", pgxerr.Classify(err, "keep what a run was started for", nil, nil)
	}
	return uuid.UUID(run.Bytes).String(), keepDesk(ctx, q, b)
}

// startable holds b to the open runs of a session and g to the limits.
func startable(ctx context.Context, q *db.Queries, b botrun.Beginning, g Given, l botrun.Limits) error {
	_, session, err := place(botrun.Place{Session: b.Session})
	if err != nil {
		return err
	}
	open, err := q.OpenRuns(ctx, db.OpenRunsParams{SessionID: session, BotGrn: b.Bot.String()})
	if err != nil {
		return pgxerr.Classify(err, "count the open runs", nil, nil)
	}
	if open >= botrun.MaxOpen {
		return full()
	}
	if err := q.LockStartsOf(ctx, g.Org); err != nil {
		return pgxerr.Classify(err, "lock the starts of an organization", nil, nil)
	}
	return within(ctx, q, g, l)
}

func newDeskRun(
	ctx context.Context, q *db.Queries, b botrun.Beginning, g Given, after pgtype.UUID, conversation string, outside bool,
) (pgtype.UUID, error) {
	request, ok := parse(b.Request)
	_, session, err := place(botrun.Place{Session: b.Session})
	if !ok || err != nil {
		return pgtype.UUID{}, cmp.Or(err, error(botrun.ErrState))
	}
	run, err := q.NewDeskRun(ctx, db.NewDeskRunParams{
		OrgGrn: g.Org, BotGrn: g.Bot.String(), SessionID: session, RequestID: request, AfterID: after, Outside: outside,
		TaskID: pgtype.UUID{Bytes: g.Task, Valid: true}, Conversation: conversation, Depth: int32(g.Depth),
	})
	return run, pgxerr.Classify(err, "begin the run of given work", botrun.ErrState, botrun.ErrState)
}

// keepDesk keeps that the session names its runs and that the bot's were
// begun.
func keepDesk(ctx context.Context, q *db.Queries, b botrun.Beginning) error {
	if err := q.KeepBot(ctx, b.Bot.String()); err != nil {
		return pgxerr.Classify(err, "keep that a bot's runs were begun", nil, nil)
	}
	return keep(ctx, q, botrun.Place{Session: b.Session})
}
