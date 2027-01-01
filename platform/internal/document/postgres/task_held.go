package postgres

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/grn"
)

// moveHeld is what opens and deletes the tasks the move holds.
type moveHeld struct {
	to  HeldTaker
	may document.MayRead
}

// WithHeldTasks has a page taken out of the trash open its held task,
// after asking may who reads it, and a page deleted for good delete it
// (garam-server ADR-0467 decision 17).
func (s *Store) WithHeldTasks(to HeldTaker, may document.MayRead) *Store {
	s.moveHeld = &moveHeld{to: to, may: may}
	return s
}

// heldUnder answers those of pages whose task is held, as they are read
// for the move.
func (s *Store) heldUnder(ctx context.Context, org grn.GRN, pages func(held []string, q *queries) ([]string, error)) (
	[]db.MovingTasksRow, error,
) {
	var rows []db.MovingTasksRow
	err := s.plain(ctx, "read the held tasks", func(q *queries) error {
		rows = nil
		held, err := s.moveHeld.to.HeldTasks(ctx, q.t, org)
		if err != nil || len(held) == 0 {
			return err
		}
		of, err := pages(held, q)
		if err != nil {
			return err
		}
		for _, id := range of {
			read, err := q.MovingTask(ctx, db.MovingTaskParams{OrgGrn: org.String(), NodeID: mustID(id)})
			if err != nil {
				return pgxerr.Classify(err, "read a held task", nil, nil)
			}
			for _, r := range read {
				rows = append(rows, db.MovingTasksRow(r))
			}
		}
		return nil
	})
	return rows, err
}

// openRows keeps anew, in the transaction of q, each held task of rows
// that somebody may now see.
func (s *Store) openRows(ctx context.Context, q *queries, org grn.GRN, rows []db.MovingTasksRow,
	answers map[[16]byte]taskReaders,
) error {
	for _, r := range rows {
		a, asked := answers[r.NodeID.Bytes]
		if !asked {
			continue
		}
		now, err := q.MovingTask(ctx, db.MovingTaskParams{OrgGrn: org.String(), NodeID: r.NodeID})
		if err != nil {
			return pgxerr.Classify(err, "read a held task", nil, nil)
		}
		if len(now) == 0 || now[0].TrashedAt.Valid {
			continue
		}
		row := db.MovingTasksRow(now[0])
		in, ok, err := q.incoming(ctx, org, row)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if err := q.settle(ctx, row, &in, a); err != nil {
			return err
		}
		// Held still, it stays as it is.
		if in.Held {
			continue
		}
		if err := s.moveHeld.to.Reimport(ctx, q.t, q.keys.Pages(seal.Tasks), org, in); err != nil {
			return err
		}
	}
	return nil
}

// askHeld asks who may read the pages of rows as they will stand out of
// the trash.
func (s *Store) askHeld(ctx context.Context, org grn.GRN, rows []db.MovingTasksRow) (map[[16]byte]taskReaders, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	answers, err := s.askWhoReads(ctx, org, rows, s.moveHeld.may)
	if err != nil {
		return nil, err
	}
	out := make(map[[16]byte]taskReaders, len(answers))
	for id, a := range answers {
		out[id.Bytes] = a
	}
	return out, nil
}

// OpenHeld asks again who reads the held tasks of org whose pages are out
// of the trash, and opens those somebody now may.
func (s *Store) OpenHeld(ctx context.Context, org grn.GRN) error {
	if s.moveHeld == nil {
		return nil
	}
	rows, err := s.heldUnder(ctx, org, func(held []string, _ *queries) ([]string, error) { return held, nil })
	if err != nil {
		return err
	}
	rows = slices.DeleteFunc(rows, func(r db.MovingTasksRow) bool { return r.TrashedAt.Valid })
	answers, err := s.askHeld(ctx, org, rows)
	if err != nil || len(answers) == 0 {
		return err
	}
	return s.moving(ctx, org, "open held tasks", func(_ pgx.Tx, q *queries) error {
		return s.openRows(ctx, q, org, rows, answers)
	})
}

// heldBelow answers the held pages among id and what is under it, in the
// trash or not.
func (s *Store) heldBelow(ctx context.Context, org grn.GRN, id string) ([]db.MovingTasksRow, error) {
	if s.moveHeld == nil {
		return nil, nil
	}
	pid, err := nodeID(id)
	if err != nil {
		return nil, nil
	}
	return s.heldUnder(ctx, org, func(held []string, q *queries) ([]string, error) {
		under, err := q.ListSubtree(ctx, db.ListSubtreeParams{OrgGrn: org.String(), ID: pid})
		if err != nil {
			return nil, pgxerr.Classify(err, "list the pages under a page", nil, nil)
		}
		ids := uuidStrings(under)
		return slices.DeleteFunc(held, func(h string) bool { return !slices.Contains(ids, h) }), nil
	})
}

// dropHeldUnder deletes the held tasks of pid and what is under it, in
// the transaction that deletes the pages.
func (s *Store) dropHeldUnder(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID) error {
	if s.moveHeld == nil {
		return nil
	}
	held, err := s.moveHeld.to.HeldTasks(ctx, q.t, org)
	if err != nil || len(held) == 0 {
		return err
	}
	under, err := q.ListSubtree(ctx, db.ListSubtreeParams{OrgGrn: org.String(), ID: pid})
	if err != nil {
		return pgxerr.Classify(err, "list the pages under a page", nil, nil)
	}
	for _, id := range uuidStrings(under) {
		if !slices.Contains(held, id) {
			continue
		}
		if _, err := s.moveHeld.to.DropHeld(ctx, q.t, org, id); err != nil {
			return err
		}
	}
	return nil
}
