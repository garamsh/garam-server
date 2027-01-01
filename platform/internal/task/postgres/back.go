package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Unopened is a page that did not open, which gave no task.
type Unopened struct {
	Org  grn.GRN
	Page string
}

// ChangedError refuses to take the move back where that many tasks and
// pages were made or changed since.
type ChangedError struct{ Count int64 }

func (e ChangedError) Error() string {
	return fmt.Sprintf("%d tasks and pages were made or changed since the move, which would be lost", e.Count)
}

// UnopenedPages answers the pages the move could not open.
func (s *Store) UnopenedPages(ctx context.Context) ([]Unopened, error) {
	var out []Unopened
	err := s.keys.WithPages(ctx, "read the pages that did not open", func(t pgx.Tx, _ seal.PageKeys) error {
		rows, err := db.New(t).UnopenedPages(ctx)
		if err != nil {
			return pgxerr.Classify(err, "read the pages that did not open", nil, nil)
		}
		out = make([]Unopened, len(rows))
		for i, r := range rows {
			org, err := grn.Parse(r.OrgGrn)
			if err != nil {
				return err
			}
			out[i] = Unopened{Org: org, Page: uuid.UUID(r.PageID.Bytes).String()}
		}
		return nil
	})
	return out, err
}

// Leave lets a page that does not open go, and reports whether it was
// listed (ADR-0467 decision 20).
func (s *Store) Leave(ctx context.Context, org grn.GRN, page string) (bool, error) {
	id, err := uuid.Parse(page)
	if err != nil {
		return false, errorx.Wrap(err, "the page's id", errorx.KindInvalidArgument)
	}
	var left int64
	err = s.keys.WithPages(ctx, "let a page go", func(t pgx.Tx, _ seal.PageKeys) error {
		left, err = db.New(t).LeaveUnopened(ctx, db.LeaveUnopenedParams{OrgGrn: org.String(), PageID: pgtype.UUID{Bytes: id, Valid: true}})
		return pgxerr.Classify(err, "let a page go", nil, nil)
	})
	return left > 0, err
}

// Back deletes what the move made and takes its marks away, so that the
// old rows are written again (ADR-0467 decision 19). pages is how many
// pages changed since. Where anything did it answers a [ChangedError] and
// does nothing, unless lose is set. forget deletes, in the same
// transaction, what Cowork still had to tell. No `serve api` runs
// meanwhile.
func (s *Store) Back(ctx context.Context, pages int64, lose bool, forget func(context.Context, pgx.Tx) error) error {
	return s.keys.WithPages(ctx, "take the move of tasks back", func(t pgx.Tx, _ seal.PageKeys) error {
		q := db.New(t)
		if err := q.ShutMovedTasks(ctx); err != nil {
			return pgxerr.Classify(err, "take the move back", nil, nil)
		}
		changed, err := q.CountChangedSinceMove(ctx)
		if err != nil {
			return pgxerr.Classify(err, "count what changed since the move", nil, nil)
		}
		if changed+pages > 0 && !lose {
			return ChangedError{Count: changed + pages}
		}
		// The errands before their tasks, whose going would end them.
		for _, drop := range []func(context.Context) error{
			q.DropMovedInboxRows, q.DropMovedErrands, q.DropMovedErrandRecords,
			q.DropMovedTasks, q.DropMovedGone, q.DropMovedUnopened, q.UnmarkNotices, q.UnmarkTasks,
			q.ForgetForbidden,
		} {
			if err := drop(ctx); err != nil {
				return pgxerr.Classify(err, "take the move back", nil, nil)
			}
		}
		return forget(ctx, t)
	})
}
