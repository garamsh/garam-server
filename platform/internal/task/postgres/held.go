package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// HeldTasks answers the moved tasks of org nobody may see yet.
func (s *Store) HeldTasks(ctx context.Context, t pgx.Tx, org grn.GRN) ([]string, error) {
	rows, err := db.New(t).HeldTasks(ctx, org.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "read the held tasks", nil, nil)
	}
	out := make([]string, len(rows))
	for i, id := range rows {
		out[i] = uuid.UUID(id.Bytes).String()
	}
	return out, nil
}

// HeldOrgs answers the organizations with a held task.
func (s *Store) HeldOrgs(ctx context.Context) ([]grn.GRN, error) {
	var out []grn.GRN
	err := s.keys.WithPages(ctx, "read who holds tasks", func(t pgx.Tx, _ seal.PageKeys) error {
		rows, err := db.New(t).HeldOrgs(ctx)
		if err != nil {
			return pgxerr.Classify(err, "read who holds tasks", nil, nil)
		}
		out = out[:0]
		for _, r := range rows {
			g, err := grn.Parse(r)
			if err != nil {
				return errorx.Wrap(err, "stored organization", errorx.KindInternal)
			}
			out = append(out, g)
		}
		return nil
	})
	return out, err
}

// Reimport keeps a held task anew as in says it is now, and does nothing
// of one no longer held.
func (s *Store) Reimport(ctx context.Context, t pgx.Tx, keys seal.PageKeys, org grn.GRN, in task.Incoming) error {
	held, err := s.DropHeld(ctx, t, org, in.ID)
	if err != nil || !held {
		return err
	}
	return s.Import(ctx, t, keys, org, in)
}

// DropHeld deletes the task id, with its errands, where it is still held,
// and reports whether it was.
func (s *Store) DropHeld(ctx context.Context, t pgx.Tx, org grn.GRN, id string) (bool, error) {
	of, err := uuid.Parse(id)
	if err != nil {
		return false, errorx.Wrap(err, "stored task", errorx.KindInternal)
	}
	fail := func(err error) (bool, error) {
		return false, pgxerr.Classify(err, "delete a held task", nil, nil)
	}
	q := db.New(t)
	if err := q.DropHeldErrands(ctx, db.DropHeldErrandsParams{OrgGrn: org.String(), TaskID: uid(of)}); err != nil {
		return fail(err)
	}
	if err := q.DropHeldErrandEvents(ctx, db.DropHeldErrandEventsParams{OrgGrn: org.String(), TaskID: uid(of)}); err != nil {
		return fail(err)
	}
	n, err := q.DropHeld(ctx, db.DropHeldParams{OrgGrn: org.String(), TaskID: uid(of)})
	if err != nil || n == 0 {
		return fail(err)
	}
	if err := q.ForgetGone(ctx, db.ForgetGoneParams{OrgGrn: org.String(), TaskID: uid(of)}); err != nil {
		return fail(err)
	}
	return true, nil
}
