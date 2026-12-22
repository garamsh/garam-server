package postgres

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
)

// historyPages is how many pages one read of those with a past to
// forget answers.
const historyPages = 200

// ForgetHistory deletes, every every until ctx ends, the updates and
// the states of pages' texts older than document.HistoryLasts
// (ADR-0380).
func (s *Store) ForgetHistory(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := s.ForgetPast(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "the pages' past was not forgotten", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// ForgetPast deletes the updates and the states older than
// document.HistoryLasts of every page, each in a transaction of its
// own. A page a write holds, or whose text cannot be read, is left for
// the next time.
func (s *Store) ForgetPast(ctx context.Context) error {
	after := zeroID
	for {
		pages, err := s.q.PagesPastHistory(ctx, db.PagesPastHistoryParams{
			LastsSeconds: document.HistoryLasts.Seconds(), After: after, Max: historyPages,
		})
		if err != nil {
			return pgxerr.Classify(err, "read the pages with a past", nil, nil)
		}
		for _, id := range pages {
			after = id
			if err := s.plain(ctx, "forget a page's past", func(q *db.Queries) error { return s.forget(ctx, q, id) }); err != nil {
				if ctx.Err() != nil {
					return err
				}
				slog.WarnContext(ctx, "a page's past was not forgotten",
					slog.String("page", uuidString(id)), slog.String("error", err.Error()))
			}
		}
		if len(pages) < historyPages {
			return nil
		}
	}
}

// forget deletes a page's updates up to the last one past
// document.HistoryLasts, and keeps the state they made, which the later
// ones go on from.
func (s *Store) forget(ctx context.Context, q *db.Queries, pid pgtype.UUID) error {
	if _, err := q.LockPageForHistory(ctx, pid); errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return pgxerr.Classify(err, "lock page", nil, nil)
	}
	cut, err := q.HistoryCut(ctx, db.HistoryCutParams{NodeID: pid, LastsSeconds: document.HistoryLasts.Seconds()})
	if err != nil {
		return pgxerr.Classify(err, "read where a page's past ends", nil, nil)
	}
	if cut < 0 {
		return nil
	}
	held, err := q.LiveState(ctx, pid)
	if err != nil {
		return pgxerr.Classify(err, "read the live state", nil, nil)
	}
	switch at, err := stateAt(ctx, q, pid, cut); {
	case errors.Is(err, document.ErrHistory) && cut <= held.Revision:
		// A server from before updates were kept folded some away: what
		// is left up to here leads to no later version.
	case err != nil:
		return err
	default:
		state, err := document.Fold(s.engine, at)
		if err != nil {
			return err
		}
		if cut > held.Revision {
			err = q.FoldLiveState(ctx, db.FoldLiveStateParams{NodeID: pid, State: state, Revision: cut})
		} else if cut < held.Revision {
			err = q.PutLiveCheckpoint(ctx, db.PutLiveCheckpointParams{NodeID: pid, Revision: cut, State: state})
		}
		if err != nil {
			return pgxerr.Classify(err, "keep the state a page's past made", nil, nil)
		}
	}
	if err := q.DeletePastUpdates(ctx, db.DeletePastUpdatesParams{NodeID: pid, Through: cut}); err != nil {
		return pgxerr.Classify(err, "forget a page's updates", nil, nil)
	}
	return pgxerr.Classify(q.DeletePastCheckpoints(ctx, db.DeletePastCheckpointsParams{NodeID: pid, Before: cut}), "forget a page's states", nil, nil)
}
