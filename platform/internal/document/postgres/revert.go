package postgres

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// revert is one revert as its transaction makes it.
type revert struct {
	store  *Store
	q      *db.Queries
	org    grn.GRN
	editor string
	root   string
	why    document.Cause
	// moment is the time the pages under the root go back to.
	moment time.Time
	// under says of the pages looked up whether they stood under the
	// root then.
	under map[string]bool
	out   []document.Reverted
}

// Revert implements document.VersionStore. The pages under the one
// reverted go back each after the page above it, whose properties their
// values are read by.
func (s *Store) Revert(ctx context.Context, org grn.GRN, editor, id string, to document.Revert) ([]document.Reverted, error) {
	to, err := to.Check()
	if err != nil {
		return nil, err
	}
	var out []document.Reverted
	err = s.tx(ctx, org, "revert page", func(q *db.Queries) error {
		if err := q.LockMoves(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "lock moves", nil, nil)
		}
		cur, err := lockChangeable(ctx, q, org, id)
		if err != nil {
			return err
		}
		r := &revert{
			store: s, q: q, org: org, editor: editor, root: cur.ID, moment: to.At, under: map[string]bool{cur.ID: true},
			why: document.Cause{Kind: document.CauseRevert, Version: to.Version, At: to.At, Note: to.Note},
		}
		v := to.Version
		if v == 0 {
			if v, err = r.versionThen(ctx, mustID(cur.ID)); err != nil {
				return err
			}
			if v == 0 {
				return document.ErrRevert
			}
		}
		was, err := s.versionAt(ctx, q, cur, v)
		if err != nil {
			return err
		}
		if to.Version > 0 {
			r.moment = was.At
		}
		made, err := r.content(ctx, cur, was)
		if err != nil {
			return err
		}
		if made > 0 {
			r.out = append(r.out, document.Reverted{Page: cur.ID, Outcome: document.RevertChanged, Version: made})
		}
		if to.Under {
			if err := r.below(ctx); err != nil {
				return err
			}
		}
		out = r.out
		return nil
	})
	return out, err
}

// versionThen is the version a page stood at at the moment, 0 where it
// was not made yet.
func (r *revert) versionThen(ctx context.Context, pid pgtype.UUID) (int, error) {
	v, err := r.q.VersionAtMoment(ctx, db.VersionAtMomentParams{NodeID: pid, At: moment(r.moment)})
	return int(v), pgxerr.Classify(err, "read the version of the moment", nil, nil)
}

// content takes cur's content back to what was holds, and answers the
// version that made, 0 where it held that already. Its values stay the
// ones its parent's properties read, and a room gone since is not named
// again.
func (r *revert) content(ctx context.Context, cur document.Node, was document.NodeVersion) (int, error) {
	in, err := parentOf(ctx, r.q, r.org, cur)
	if err != nil {
		return 0, err
	}
	next := cur
	next.Title, next.Body, next.Sheet, next.Editor = was.Title, was.Body, was.Sheet, r.editor
	next.Properties = document.Fit(in, was.Properties)
	if err := checkRoom(ctx, r.q, r.org, next.Properties); errors.Is(err, document.ErrRoom) {
		next.Properties = withValue(next.Properties, string(cowork.PropertyRoom), nil)
	} else if err != nil {
		return 0, err
	}
	same, err := sameContent(cur, next)
	if err != nil || same {
		return 0, err
	}
	return cur.Version + 1, r.store.putBack(ctx, r.q, r.org, cur, &next, write{kind: kindRevert, why: r.why})
}

// below takes back the pages under the root: one made since goes to the
// trash, one trashed since comes back, and the rest take their content
// back where they stand. One moved in since is left as it is, with what
// was made under it.
func (r *revert) below(ctx context.Context) error {
	rows, err := r.q.Subtree(ctx, db.SubtreeParams{OrgGrn: r.org.String(), ID: mustID(r.root), Max: document.MaxRevertPages + 2})
	if err != nil {
		return pgxerr.Classify(err, "read the pages under it", nil, nil)
	}
	if len(rows) > document.MaxRevertPages+1 {
		return document.ErrRevertPages
	}
	rows = rows[1:]
	then := make(map[string]int, len(rows))
	for _, row := range rows {
		if then[uuidString(row.ID)], err = r.versionThen(ctx, row.ID); err != nil {
			return err
		}
	}
	// A page made since stays where it holds one that is older.
	holds := map[string]bool{}
	for _, row := range slices.Backward(rows) {
		if id := uuidString(row.ID); then[id] > 0 || holds[id] {
			holds[uuidString(row.ParentID)] = true
		}
	}
	left := map[string]bool{}
	for _, row := range rows {
		id, parent := uuidString(row.ID), uuidString(row.ParentID)
		if then[id] == 0 {
			switch {
			case left[parent]:
				left[id] = true
			case holds[id]:
			default:
				if err := r.trash(ctx, id); err != nil {
					return err
				}
			}
			continue
		}
		under, err := r.wasUnder(ctx, row.ID)
		if err != nil {
			return err
		}
		if !under {
			left[id] = true
			continue
		}
		if err := r.page(ctx, id, then[id]); err != nil {
			return err
		}
	}
	return nil
}

// wasUnder says whether a page stood under the root at the moment.
func (r *revert) wasUnder(ctx context.Context, pid pgtype.UUID) (bool, error) {
	id := uuidString(pid)
	if known, ok := r.under[id]; ok {
		return known, nil
	}
	r.under[id] = false
	v, err := r.versionThen(ctx, pid)
	if err != nil || v == 0 {
		return false, err
	}
	row, err := r.q.VersionFrom(ctx, db.VersionFromParams{NodeID: pid, Version: int32(v)})
	if err != nil {
		return false, pgxerr.Classify(err, "read where the page stood", document.ErrHistory, nil)
	}
	if !row.ParentID.Valid {
		return false, nil
	}
	under, err := r.wasUnder(ctx, row.ParentID)
	r.under[id] = under
	return under, err
}

// trash puts a page made since in the trash, with what is under it, all
// of it made since too.
func (r *revert) trash(ctx context.Context, id string) error {
	cur, err := lock(ctx, r.q, r.org, id, "")
	if err != nil || cur.TrashedAt != nil {
		return err
	}
	if _, err := r.q.SetSubtreeTrashed(ctx, db.SetSubtreeTrashedParams{Trashed: true, OrgGrn: r.org.String(), ID: mustID(id)}); err != nil {
		return pgxerr.Classify(err, "trash page", nil, nil)
	}
	return r.moved(ctx, cur, document.RevertTrashed)
}

// moved records that cur went to the trash or came out of it.
func (r *revert) moved(ctx context.Context, cur document.Node, outcome document.RevertOutcome) error {
	pid := mustID(cur.ID)
	if err := r.q.MarkTrashed(ctx, db.MarkTrashedParams{OrgGrn: r.org.String(), ID: pid, EditorGrn: r.editor}); err != nil {
		return pgxerr.Classify(err, "change page", nil, nil)
	}
	next, err := readHeld(ctx, r.q, r.org, pid)
	if err != nil {
		return err
	}
	kind := kindTrash
	if outcome == document.RevertRestored {
		kind = kindRestore
	}
	if err := r.store.record(ctx, r.q, r.org, &cur, next, write{kind: kind, why: r.why, quiet: true}, unrevised); err != nil {
		return err
	}
	r.out = append(r.out, document.Reverted{Page: cur.ID, Outcome: outcome})
	return nil
}

// page takes a page that stood under the root back to its version v,
// out of the trash first where it went there since. One that was in the
// trash already, or is under one that is, stays as it is.
func (r *revert) page(ctx context.Context, id string, v int) error {
	cur, err := lock(ctx, r.q, r.org, id, "")
	if err != nil {
		return err
	}
	outcome := document.RevertChanged
	if cur.TrashedAt != nil {
		above, err := readHeld(ctx, r.q, r.org, mustID(cur.Parent))
		if err != nil || !cur.TrashedAt.After(r.moment) || above.TrashedAt != nil {
			return err
		}
		if err := r.q.SetPageTrashed(ctx, db.SetPageTrashedParams{Trashed: false, OrgGrn: r.org.String(), ID: mustID(id)}); err != nil {
			return pgxerr.Classify(err, "restore page", nil, nil)
		}
		outcome = document.RevertRestored
		if err := r.moved(ctx, cur, outcome); err != nil {
			return err
		}
		if cur, err = readHeld(ctx, r.q, r.org, mustID(id)); err != nil {
			return err
		}
	}
	was, err := r.store.versionAt(ctx, r.q, cur, v)
	if err != nil {
		return err
	}
	made, err := r.content(ctx, cur, was)
	if err != nil || made == 0 || outcome == document.RevertRestored {
		return err
	}
	r.out = append(r.out, document.Reverted{Page: id, Outcome: outcome, Version: made})
	return nil
}
