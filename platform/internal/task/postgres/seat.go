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
			t := task.Seated{ID: uuid.UUID(r.ID.Bytes).String(), MovedAt: r.MovedAt.Time}
			said, err := o.head(ctx, r.ID.Bytes, r.KeyVersion, r.Head)
			if err != nil {
				return err
			}
			if said == nil {
				t.Unreadable = true
			} else if t.Assignee = said.Assignee; !slices.Contains(whom, t.Assignee) {
				continue
			}
			out = append(out, t)
		}
		return nil
	})
	return out, err
}

// head opens a task's head, nil where it does not open.
func (o ofOrg) head(ctx context.Context, id uuid.UUID, version int32, sealed []byte) (*headSaid, error) {
	var said headSaid
	err := o.on(id).key.open(ctx, task.ColumnHead, id, version, sealed, &said)
	if errors.Is(err, seal.ErrSealed) || err == nil && said.Assignee == "" {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &said, nil
}

// SeatedFor implements task.SeatStore.
func (s *Store) SeatedFor(
	ctx context.Context, org grn.GRN, viewer string, whom []string, after *task.Place, limit int,
) ([]task.Seated, error) {
	afterAt, afterID, err := at(after)
	if err != nil {
		return nil, err
	}
	var out []task.Seated
	err = s.reading(ctx, org, viewer, "read the tasks of seats", func(o ofOrg) error {
		rows, err := o.q.ListSeatedFor(ctx, db.ListSeatedForParams{
			OrgGrn: org.String(), Viewer: viewer, Whom: whom, AfterAt: afterAt, AfterID: afterID, Max: int32(limit),
		})
		if err != nil {
			return pgxerr.Classify(err, "read the tasks of seats", nil, nil)
		}
		out = make([]task.Seated, len(rows))
		for i, r := range rows {
			out[i] = task.Seated{ID: uuid.UUID(r.ID.Bytes).String(), MovedAt: r.MovedAt.Time}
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
		if cur.Unreadable {
			stayed = org.String()
			return nil
		}
		if cur.Head.Status == rules.StatusDone || !slices.Contains(r.From, cur.Head.Assignee) {
			return nil
		}
		whom := []string{r.To}
		if r.To == "" {
			whom = []string{cur.Head.RequestedBy, cur.Head.Accountable}
		}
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
			c, err := cur.Reseat(r.By, p, r.Note)
			if errors.Is(err, task.ErrNoPerson) {
				continue
			}
			if err != nil {
				return err
			}
			return t.apply(ctx, task.Actor{ID: r.By, Passing: true}, cur, c, "move a task of a seat")
		}
		stayed, err = t.answering(ctx, cur.Head.RequestedBy, cur.Head.Accountable)
		return err
	})
	// A task that was deleted since has nobody to go to.
	if errors.Is(err, task.ErrNotFound) {
		return "", nil
	}
	return stayed, err
}

// Answering implements task.SeatStore.
func (s *Store) Answering(ctx context.Context, org grn.GRN, id string) (string, error) {
	out := org.String()
	err := s.on(ctx, org, id, "read who answers for a task", func(t onTask) error {
		cur, err := t.load(ctx, false, "")
		if err != nil || cur.Unreadable {
			return err
		}
		out, err = t.answering(ctx, cur.Head.RequestedBy, cur.Head.Accountable)
		return err
	})
	if errors.Is(err, task.ErrNotFound) {
		return "", nil
	}
	return out, err
}

// answering is the first of whom that an active member answers for: that
// member, and the organization where there is none.
func (t onTask) answering(ctx context.Context, whom ...string) (string, error) {
	for _, who := range whom {
		member, err := t.q.AnsweringMember(ctx, db.AnsweringMemberParams{OrgGrn: t.org(), Who: who})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return "", pgxerr.Classify(err, "read who answers for a task", nil, nil)
		}
		return member, nil
	}
	return t.key.org.String(), nil
}
