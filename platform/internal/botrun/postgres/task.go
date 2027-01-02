package postgres

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/botrun/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
)

// AskedIn answers, in tx, who asked in the run id of bot, which is
// nobody for an ID that names no run of it.
func AskedIn(ctx context.Context, tx pgx.Tx, id, bot string) ([]string, error) {
	run, ok := parse(id)
	if !ok {
		return nil, nil
	}
	who, err := db.New(tx).AskersOfBotRun(ctx, db.AskersOfBotRunParams{RunID: run, BotGrn: bot})
	return who, pgxerr.Classify(err, "read who asked in a bot run", nil, nil)
}

// Writing is a write that words a task or gives it, as the runs on the
// task take it.
type Writing struct {
	Org  string
	Task uuid.UUID
	// Askers are everybody the write was made for, empty where that is
	// not known.
	Askers []string
	// Starts reports whether each of who may start bot. Nil lets nobody.
	Starts func(ctx context.Context, bot string, who []string) (bool, error)
}

// AskOnTask adds, in tx, the askers of w to every run in hand on its
// task (garam ADR-0481 decision 8). A run is told to stop where that
// makes more than [botrun.MaxAskers] or one of them may not start its
// bot, and is over at once where who wrote is not known. What it waits
// for goes with it, and is otherwise for who wrote too.
//
// The caller holds the task's row for update, so that two writes of one
// task do not count a run's askers at once.
func AskOnTask(ctx context.Context, tx pgx.Tx, w Writing) error {
	q := db.New(tx)
	runs, err := q.RunsOnTask(ctx, db.RunsOnTaskParams{
		OrgGrn: w.Org, TaskID: pgtype.UUID{Bytes: w.Task, Valid: true}, GivenFor: interval(botrun.GivenFor),
	})
	if err != nil {
		return pgxerr.Classify(err, "read the runs on a task", nil, nil)
	}
	for _, run := range runs {
		if len(w.Askers) == 0 {
			if err := hold(ctx, q, run.ID); err != nil {
				return err
			}
			if err := q.StopRun(ctx, db.StopRunParams{ID: run.ID, Since: interval(botrun.StopGrace)}); err != nil {
				return pgxerr.Classify(err, "end a bot run", nil, nil)
			}
			if err := dropWaits(ctx, q, run.ID); err != nil {
				return err
			}
			continue
		}
		had, err := q.RunAskers(ctx, run.ID)
		if err != nil {
			return pgxerr.Classify(err, "read who asked in a bot run", nil, nil)
		}
		// The run's own bot is asked about every request of the run.
		added := slices.DeleteFunc(slices.Clone(w.Askers), func(who string) bool {
			return who == run.BotGrn || slices.Contains(had, who)
		})
		if len(added) == 0 {
			continue
		}
		may := len(had)+len(added) <= botrun.MaxAskers && w.Starts != nil
		if may {
			if may, err = w.Starts(ctx, run.BotGrn, added); err != nil {
				return err
			}
		}
		// They are added to a run that is stopped too: it stands a while,
		// and each is asked about what it does meanwhile.
		for _, who := range added {
			if err := q.AddAskerMidway(ctx, db.AddAskerMidwayParams{RunID: run.ID, WhoGrn: who}); err != nil {
				return pgxerr.Classify(err, "keep who asked for a run", nil, nil)
			}
		}
		if !may {
			if err := hold(ctx, q, run.ID); err != nil {
				return err
			}
			if err := q.StopRun(ctx, db.StopRunParams{ID: run.ID, Since: interval(0)}); err != nil {
				return pgxerr.Classify(err, "stop a bot run", nil, nil)
			}
			if err := dropWaits(ctx, q, run.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// hold locks a run and then those split from it, before a stop of them.
func hold(ctx context.Context, q *db.Queries, run pgtype.UUID) error {
	if _, err := q.HoldRun(ctx, run); err != nil {
		return pgxerr.Classify(err, "hold a bot run", nil, nil)
	}
	_, err := q.HoldSplitRuns(ctx, run)
	return pgxerr.Classify(err, "hold the runs split from a bot run", nil, nil)
}

// Restart has the rows of the run id wait to start again, once: a run
// that was cut off or set aside. It is [botrun.ErrState] for any other
// run, and nil where it was restarted before. The caller asks who may.
func Restart(ctx context.Context, tx pgx.Tx, id string) error {
	run, ok := parse(id)
	if !ok {
		return botrun.ErrNotFound
	}
	q := db.New(tx)
	before, err := q.RunForRestart(ctx, run)
	if err != nil {
		return pgxerr.Classify(err, "read bot run", botrun.ErrNotFound, nil)
	}
	// Read under the lock RunForRestart took, so that one gone on with
	// meanwhile is seen.
	goneOn, err := q.RunGoneOn(ctx, run)
	if err != nil {
		return pgxerr.Classify(err, "read bot run", nil, nil)
	}
	if !before.May || goneOn {
		return botrun.ErrState
	}
	if before.Again {
		return nil
	}
	return pgxerr.Classify(q.RestartRun(ctx, run), "start a bot run again", nil, nil)
}
