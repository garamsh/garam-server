package postgres

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// Seated implements task.SeatStore. Who has a task is in its sealed head,
// so the head of every open task that names one of whom is opened.
func (s *Store) Seated(ctx context.Context, org grn.GRN, whom []string) ([]task.Seated, error) {
	var out []task.Seated
	err := s.keys.SnapshotPages(ctx, "read the tasks of seats", func(tx pgx.Tx, keys seal.PageKeys) error {
		o := ofOrg{q: db.New(tx), keys: keys, org: org}
		rows, err := o.q.ListSeatedHeads(ctx, db.ListSeatedHeadsParams{OrgGrn: org.String(), Whom: whom})
		if err != nil {
			return pgxerr.Classify(err, "read the tasks of seats", nil, nil)
		}
		out = nil
		for _, r := range rows {
			var said headSaid
			err := o.on(r.ID.Bytes).key.open(ctx, task.ColumnHead, r.ID.Bytes, r.KeyVersion, r.Head, &said)
			if errors.Is(err, seal.ErrSealed) {
				continue
			}
			if err != nil {
				return err
			}
			if slices.Contains(whom, said.Assignee) {
				out = append(out, task.Seated{ID: uuid.UUID(r.ID.Bytes).String(), Assignee: said.Assignee, MovedAt: r.MovedAt.Time})
			}
		}
		return nil
	})
	return out, err
}

// Reseat implements task.SeatStore.
func (s *Store) Reseat(ctx context.Context, org grn.GRN, id string, r task.Reseat) (string, error) {
	stayed := ""
	err := s.on(ctx, org, id, "move a task of a seat", func(t onTask) error {
		stayed = ""
		if err := t.hold(ctx, true); err != nil {
			return err
		}
		cur, err := t.load(ctx, true, "")
		if err != nil {
			return err
		}
		if !cur.Unreadable && (cur.Head.Status == rules.StatusDone || !slices.Contains(r.From, cur.Head.Assignee)) {
			return nil
		}
		whom := []string{r.To}
		if r.To == "" {
			whom = []string{cur.Head.RequestedBy, cur.Head.Accountable}
		}
		to := ""
		for _, who := range whom {
			if who == "" || slices.Contains(r.From, who) {
				continue
			}
			p, err := t.party(ctx, who)
			if errors.Is(err, task.ErrOrg) {
				continue
			}
			if err != nil {
				return err
			}
			to = p.ID
			break
		}
		// A task of a deleted seat that nobody can take back stays with it.
		if to == "" && !cur.Unreadable {
			if r.To != "" {
				stayed = cur.Head.RequestedBy
			}
			return nil
		}
		c, err := cur.Reseat(r.By, to, r.Note)
		if err != nil {
			return err
		}
		return t.apply(ctx, task.Actor{ID: r.By}, cur, c, "move a task of a seat")
	})
	// A task that was deleted since has nobody to go to.
	if errors.Is(err, task.ErrNotFound) {
		return "", nil
	}
	return stayed, err
}
