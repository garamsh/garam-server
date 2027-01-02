package postgres

import (
	"bytes"
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/botrun/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
)

// Answered answers the run whose asks the rows b names tell of, with who
// asked in it, and nothing where none of them is of a call (ADR-0477
// decision 10). Rows no run can follow any more are closed.
func (s *Store) Answered(ctx context.Context, b botrun.Beginning) (botrun.Answered, error) {
	from, over, err := asking(ctx, s.q, b)
	if len(over) > 0 {
		if closing := s.q.CloseCallRows(ctx, over); closing != nil {
			return botrun.Answered{}, pgxerr.Classify(closing, "close rows of the Inbox", nil, nil)
		}
	}
	if err != nil || !from.run.Valid {
		return botrun.Answered{}, err
	}
	out := botrun.Answered{Run: uuid.UUID(from.run.Bytes).String()}
	if from.task.Valid {
		out.Task = uuid.UUID(from.task.Bytes).String()
	}
	if out.Askers, err = s.Askers(ctx, out.Run); err != nil {
		return out, err
	}
	if len(out.Askers) == 0 || len(out.Askers) > botrun.MaxAskers {
		return out, botrun.ErrNoAsker
	}
	return out, nil
}

// CloseCallRows closes in tx the rows of calls named.
func CloseCallRows(ctx context.Context, tx pgx.Tx, rows []string) error {
	return pgxerr.Classify(db.New(tx).CloseCallRows(ctx, idsOf(rows)), "close rows of the Inbox", nil, nil)
}

// idsOf are the rows named as they are kept, each once, and nil where one
// is not a name of a row.
func idsOf(rows []string) []pgtype.UUID {
	ids := make([]pgtype.UUID, 0, len(rows))
	for _, row := range rows {
		id, ok := parse(row)
		if !ok {
			return nil
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// asker is the run that asked for the calls rows tell of.
type asker struct {
	run, task    pgtype.UUID
	conversation string
}

// asking holds the rows b names until the transaction of q ends, and
// answers the one run whose calls they all are. The run is none where no
// row is of a call. Rows that can start nothing any more, which it
// answers with botrun.ErrStarted, are those put away and those of a run
// that none can follow.
func asking(ctx context.Context, q *db.Queries, b botrun.Beginning) (asker, []pgtype.UUID, error) {
	var none asker
	ids := idsOf(b.Rows)
	if ids == nil {
		return none, nil, nil
	}
	rows, err := q.NamedRows(ctx, db.NamedRowsParams{Who: b.Bot.String(), OrgGrn: b.Org.String(), Ids: ids})
	if err != nil {
		return none, nil, pgxerr.Classify(err, "read the rows a run is to begin for", nil, nil)
	}
	if !slices.ContainsFunc(rows, func(r db.NamedRowsRow) bool { return r.OfType == ofCall }) {
		return none, nil, nil
	}
	if len(rows) != len(ids) {
		return none, nil, botrun.ErrNoRow
	}
	from := rows[0].RunID
	for _, r := range rows {
		if !r.RunID.Valid || r.RunID != from {
			return none, nil, botrun.ErrMixedRows
		}
	}
	var over []pgtype.UUID
	// ids are in the order rows are answered in: by ID.
	slices.SortFunc(ids, func(a, b pgtype.UUID) int { return bytes.Compare(a.Bytes[:], b.Bytes[:]) })
	for i, r := range rows {
		switch {
		case r.Started:
			return none, nil, botrun.ErrStarted
		case r.PutAway || r.Over:
			over = append(over, ids[i])
		}
	}
	if len(over) > 0 {
		return none, over, botrun.ErrStarted
	}
	waiting, err := q.CountWaitingCallRows(ctx, from)
	if err != nil {
		return none, nil, pgxerr.Classify(err, "count the rows of a run", nil, nil)
	}
	if waiting > int64(len(ids)) {
		return none, nil, botrun.ErrMixedRows
	}
	// The run that asked, and one a row started before it came to wait
	// again, are let end first: what they read marks what follows.
	busy, err := q.RowsInOpenRun(ctx, ids)
	if err != nil {
		return none, nil, pgxerr.Classify(err, "read what runs on rows", nil, nil)
	}
	if rows[0].Open || busy {
		return none, nil, botrun.ErrStarted
	}
	return asker{run: from, task: rows[0].TaskID, conversation: rows[0].Conversation}, nil, nil
}

// ofCall is the of_type of a row that is of a call.
const ofCall = "call"

// Follow begins the run for the rows of calls b names, of a run that was
// on no task.
func (s *Store) Follow(ctx context.Context, b botrun.Beginning, asked botrun.Answered) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := LockDesk(ctx, tx, b); err != nil {
			return err
		}
		return FollowAtDesk(ctx, tx, b, asked)
	})
}

// FollowAtDesk begins in tx the run for the rows of calls b names. It
// takes the kind and the askers of the run that asked, and the mark and
// the depth of every run garam knows to go with it, and goes on in its
// conversation only where everybody of those asked in every one of them.
// It counts in no limit of starts. The caller holds the session's lock,
// and the task's row where the run that asked was on one.
func FollowAtDesk(ctx context.Context, tx pgx.Tx, b botrun.Beginning, asked botrun.Answered) error {
	q := db.New(tx)
	from, _, err := asking(ctx, q, b)
	if err != nil {
		return err
	}
	if !from.run.Valid || uuid.UUID(from.run.Bytes).String() != asked.Run {
		return botrun.ErrState
	}
	if err := sameAskers(ctx, q, from.run, asked.Askers); err != nil {
		return err
	}
	runs, err := q.RunsOfConversation(ctx, db.RunsOfConversationParams{
		ID: from.run, BotGrn: b.Bot.String(), Conversation: from.conversation,
	})
	if err != nil {
		return pgxerr.Classify(err, "read the conversation of a run", nil, nil)
	}
	course := course{from: from.run, outside: b.Outside, conversation: from.conversation}
	for _, r := range runs {
		course.outside = course.outside || r.Outside
		course.depth = max(course.depth, r.Depth)
		if slices.ContainsFunc(asked.Askers, func(a string) bool { return !slices.Contains(r.Askers, a) }) {
			course.conversation = uuid.NewString()
		}
	}
	run, err := newFollowRun(ctx, q, b, course)
	if err != nil {
		return err
	}
	for _, id := range idsOf(b.Rows) {
		if err := q.KeepRunRow(ctx, db.KeepRunRowParams{RunID: run, RowID: id}); err != nil {
			return pgxerr.Classify(err, "keep what a run was started for", nil, nil)
		}
	}
	if err := q.StartRunRows(ctx, run); err != nil {
		return pgxerr.Classify(err, "mark the rows started", nil, nil)
	}
	return keepDesk(ctx, q, b)
}

// GoOnFollowing begins the run that goes on in place of b.After, which
// was begun for rows of calls and was on no task.
func (s *Store) GoOnFollowing(ctx context.Context, b botrun.Beginning, before botrun.Before) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := LockDesk(ctx, tx, b); err != nil {
			return err
		}
		return GoOnFollowingAtDesk(ctx, tx, b, before)
	})
}

// GoOnFollowingAtDesk begins in tx the run that goes on in place of
// b.After, and keeps what that one had. The caller holds what
// [FollowAtDesk]'s does.
func GoOnFollowingAtDesk(ctx context.Context, tx pgx.Tx, b botrun.Beginning, before botrun.Before) error {
	after, ok := parse(b.After)
	_, session, err := place(botrun.Place{Session: b.Session})
	if !ok || err != nil {
		return cmp.Or(err, error(botrun.ErrNotFound))
	}
	q := db.New(tx)
	held, err := q.RunBefore(ctx, db.RunBeforeParams{
		ID: after, BotGrn: b.Bot.String(), SessionID: session, RenewWithin: interval(botrun.RenewWithin),
	})
	if err != nil {
		return pgxerr.Classify(err, "read the run before", botrun.ErrNotFound, nil)
	}
	begun, err := q.ChainBegunAt(ctx, after)
	if err != nil {
		return pgxerr.Classify(err, "read since when the work runs", nil, nil)
	}
	if !held.May || before.Kind == botrun.KindGiven && time.Since(begun.Time) >= botrun.GivenFor {
		return botrun.ErrState
	}
	if err := sameAskers(ctx, q, after, before.Askers); err != nil {
		return err
	}
	if err := q.CutOffRun(ctx, after); err != nil {
		return pgxerr.Classify(err, "end the run before", nil, nil)
	}
	run, err := newFollowRun(ctx, q, b, course{
		from: after, after: after, outside: b.Outside || held.Outside, conversation: held.Conversation, depth: held.Depth,
	})
	if err != nil {
		return err
	}
	if err := q.CopyRunRows(ctx, db.CopyRunRowsParams{FromRun: after, ToRun: run}); err != nil {
		return pgxerr.Classify(err, "keep what a run was started for", nil, nil)
	}
	return keepDesk(ctx, q, b)
}

// sameAskers is botrun.ErrState unless who asked in the run are still
// those that were asked of.
func sameAskers(ctx context.Context, q *db.Queries, run pgtype.UUID, asked []string) error {
	who, err := q.RunAskers(ctx, run)
	if err != nil {
		return pgxerr.Classify(err, "read who asked in a run", nil, nil)
	}
	want := slices.Clone(asked)
	slices.Sort(who)
	slices.Sort(want)
	if !slices.Equal(who, want) {
		return botrun.ErrState
	}
	return nil
}

// course is what a run takes of the one it follows.
type course struct {
	from, after  pgtype.UUID
	outside      bool
	conversation string
	depth        int32
}

// newFollowRun makes the run of c at the session of b, with who asked in
// the run it follows, within [botrun.MaxOpen].
func newFollowRun(ctx context.Context, q *db.Queries, b botrun.Beginning, c course) (pgtype.UUID, error) {
	var none pgtype.UUID
	request, ok := parse(b.Request)
	_, session, err := place(botrun.Place{Session: b.Session})
	if !ok || err != nil {
		return none, cmp.Or(err, error(botrun.ErrState))
	}
	open, err := q.OpenRuns(ctx, db.OpenRunsParams{SessionID: session, BotGrn: b.Bot.String()})
	if err != nil {
		return none, pgxerr.Classify(err, "count the open runs", nil, nil)
	}
	if open >= botrun.MaxOpen {
		return none, full()
	}
	run, err := q.NewFollowRun(ctx, db.NewFollowRunParams{
		FromRun: c.from, SessionID: session, RequestID: request, AfterID: c.after, Outside: c.outside,
		Conversation: c.conversation, Depth: c.depth,
	})
	if err != nil {
		return none, pgxerr.Classify(err, "begin the run that follows an ask", botrun.ErrState, botrun.ErrState)
	}
	err = q.CopyAskers(ctx, db.CopyAskersParams{FromRun: c.from, ToRun: run})
	return run, pgxerr.Classify(err, "keep who asked for a run", nil, nil)
}

// follows is the run whose asks the run was begun for and whose
// conversation it goes on in, empty for none.
func follows(ctx context.Context, q *db.Queries, run pgtype.UUID) (string, error) {
	rows, err := q.AskingRun(ctx, run)
	if err != nil || len(rows) == 0 || !rows[0].Continued {
		return "", pgxerr.Classify(err, "read what a run follows", nil, nil)
	}
	return uuid.UUID(rows[0].ID.Bytes).String(), nil
}
