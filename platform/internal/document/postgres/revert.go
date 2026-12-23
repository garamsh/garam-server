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
	q      *queries
	org    grn.GRN
	editor string
	// reach is the home page of the bot whose memory the root is in.
	reach string
	root  string
	why   document.Cause
	// moment is the time the pages under the root go back to.
	moment time.Time
	// then says of the pages looked up where they stood at the moment.
	then map[string]place
	// may refuses a page the caller may not change.
	may   func(id string) error
	grant document.Grant
	// unasked is whom the revert gives tasks back to that grant does not
	// answer for, by page.
	unasked map[string]string
	// read are the texts made before the pages were locked.
	read texts
	out  []document.Reverted
}

// place is where a page stood at the moment: under the root or not, and
// in the trash, by a trip of its own or of a page between it and the
// root, or not.
type place struct{ under, trashed bool }

// granted answers what refuses a page a call under grant may not
// change. The caller holds LockMoves, under which who may change them
// stands: ErrGrant is a grant made before that changed.
func granted(ctx context.Context, q *queries, org grn.GRN, id, reach string, under bool, grant document.Grant) (func(id string) error, error) {
	now, err := writes(ctx, q, org, id, reach, under)
	if err != nil {
		return nil, err
	}
	if now.Stamp != grant.Stamp {
		return nil, document.ErrGrant
	}
	return func(id string) error {
		if !grant.Pages[id] {
			return document.ErrNotWritable
		}
		return nil
	}, nil
}

// Writes implements document.VersionStore.
func (s *Store) Writes(ctx context.Context, org grn.GRN, id, reach string, under bool) (document.Writes, error) {
	if _, err := s.node(ctx, org, id, reach); err != nil {
		return document.Writes{}, err
	}
	return writes(ctx, s.reads(), org, id, reach, under)
}

// writes answers the pages a call on id may change: those under it, or
// its children alone, which lose the values a sheet taken back does not
// read.
func writes(ctx context.Context, q *queries, org grn.GRN, id, reach string, under bool) (document.Writes, error) {
	pid := mustID(id)
	var ids []pgtype.UUID
	if under {
		rows, err := subtree(ctx, q, org, pid)
		if err != nil {
			return document.Writes{}, err
		}
		for _, r := range rows {
			ids = append(ids, r.ID)
		}
	} else {
		var err error
		if ids, err = q.PageAndChildren(ctx, db.PageAndChildrenParams{OrgGrn: org.String(), ID: pid}); err != nil {
			return document.Writes{}, pgxerr.Classify(err, "read the pages under it", nil, nil)
		}
	}
	stamp, err := q.AccessStamp(ctx, db.AccessStampParams{OrgGrn: org.String(), Root: pid, Ids: ids})
	if err != nil {
		return document.Writes{}, pgxerr.Classify(err, "read who may change the pages", nil, nil)
	}
	return document.Writes{Pages: uuidStrings(ids), Stamp: stamp}, nil
}

// subtree reads a page and the pages under it, and refuses more than a
// revert takes back.
func subtree(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID) ([]db.SubtreeRow, error) {
	rows, err := q.Subtree(ctx, db.SubtreeParams{OrgGrn: org.String(), ID: pid, Max: document.MaxRevertPages + 2})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the pages under it", nil, nil)
	}
	if len(rows) > document.MaxRevertPages+1 {
		return nil, document.ErrRevertPages
	}
	return rows, nil
}

// Revert implements document.VersionStore. The pages under the one
// reverted go back each after the page above it, whose properties their
// values are read by.
func (s *Store) Revert(ctx context.Context, org grn.GRN, editor, id, reach string, to document.Revert) ([]document.Reverted, error) {
	to, err := to.Check()
	if err != nil {
		return nil, err
	}
	r := &revert{
		store: s, q: s.reads(), org: org, editor: editor, reach: reach, root: id, moment: to.At, grant: to.Grant, read: texts{},
		why: document.Cause{Kind: document.CauseRevert, Version: to.Version, At: to.At, Note: to.Note},
	}
	if err := r.ahead(ctx, to); err != nil {
		return nil, err
	}
	err = s.tx(ctx, org, "revert page", func(q *queries) error {
		r.q, r.moment, r.out, r.unasked = q, to.At, nil, map[string]string{}
		if err := q.LockMoves(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "lock moves", nil, nil)
		}
		cur, err := lockChangeable(ctx, q, org, id, reach)
		if err != nil {
			return err
		}
		if r.may, err = granted(ctx, q, org, id, reach, to.Under, to.Grant); err != nil {
			return err
		}
		r.root, r.then = cur.ID, map[string]place{cur.ID: {under: true}}
		was, err := r.rootThen(ctx, cur, to)
		if err != nil {
			return err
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
		return allAsked(r.unasked)
	})
	if err != nil {
		return nil, err
	}
	return r.out, nil
}

// rootThen answers what the page reverted goes back to, and sets the
// moment the pages under it do.
func (r *revert) rootThen(ctx context.Context, cur document.Node, to document.Revert) (document.NodeVersion, error) {
	if to.Version > 0 {
		was, err := r.store.versionAt(ctx, r.q, r.org, cur, to.Version, r.read)
		r.moment = was.At
		return was, err
	}
	v, err := r.versionThen(ctx, mustID(cur.ID))
	if err != nil {
		return document.NodeVersion{}, err
	}
	if v == 0 {
		return document.NodeVersion{}, document.ErrRevert
	}
	return r.versionAt(ctx, cur, v)
}

// versionAt answers cur as it stood at version v, which it had at the
// moment. Where the changes that made it are no longer kept one by one
// it is the last version kept before.
func (r *revert) versionAt(ctx context.Context, cur document.Node, v int) (document.NodeVersion, error) {
	was, err := r.store.versionAt(ctx, r.q, r.org, cur, v, r.read)
	if !errors.Is(err, document.ErrHistory) {
		return was, err
	}
	kept, untilErr := r.q.KeptVersionUntil(ctx, db.KeptVersionUntilParams{NodeID: mustID(cur.ID), Version: int32(v)})
	if untilErr != nil {
		return document.NodeVersion{}, pgxerr.Classify(untilErr, "read the version kept", nil, nil)
	}
	if kept == 0 {
		return document.NodeVersion{}, err
	}
	return r.store.versionAt(ctx, r.q, r.org, cur, int(kept), r.read)
}

// ahead makes the texts the revert puts back before anything is locked,
// since that replays updates. What cannot be read here is answered for
// under the lock, but for a page the call does not reach.
func (r *revert) ahead(ctx context.Context, to document.Revert) error {
	cur, err := r.store.node(ctx, r.org, r.root, r.reach)
	if err != nil {
		return err
	}
	if _, err := r.rootThen(ctx, cur, to); err != nil || !to.Under {
		return nil
	}
	rows, err := subtree(ctx, r.q, r.org, mustID(cur.ID))
	if err != nil {
		return err
	}
	for _, row := range rows[1:] {
		if v, err := r.versionThen(ctx, row.ID); err == nil && v > 0 {
			_, _ = r.versionAt(ctx, document.Node{ID: uuidString(row.ID), Version: int(row.Version)}, v)
		}
	}
	return nil
}

// versionThen is the version a page stood at at the moment, 0 where it
// was not made yet.
func (r *revert) versionThen(ctx context.Context, pid pgtype.UUID) (int, error) {
	v, err := r.q.VersionAtMoment(ctx, db.VersionAtMomentParams{NodeID: pid, At: moment(r.moment)})
	return int(v), pgxerr.Classify(err, "read the version of the moment", nil, nil)
}

// content takes cur's content back to what was holds, and answers the
// version that made, 0 where it held that already. Its values stay the
// ones its parent's properties and its own read, beside those it keeps out of sight,
// and a room gone since is not named again.
func (r *revert) content(ctx context.Context, cur document.Node, was document.NodeVersion) (int, error) {
	in, err := parentOf(ctx, r.q, r.org, cur)
	if err != nil {
		return 0, err
	}
	next := cur
	next.Title, next.Body, next.Sheet, next.Editor = was.Title, was.Body, was.Sheet, r.editor
	next.OwnSheet = was.OwnSheet
	next.Properties = document.FitOver(in, was.Sheet, was.Properties, cur.Properties)
	if err := checkRoom(ctx, r.q, r.org, next.Properties); errors.Is(err, document.ErrRoom) {
		next.Properties = withValue(next.Properties, string(cowork.PropertyRoom), nil)
	} else if err != nil {
		return 0, err
	}
	held, err := keepAssignable(ctx, r.q, r.org, cur, next.Properties)
	if err != nil {
		return 0, err
	}
	next.Properties = document.KeepServer(cur.Properties, held)
	// A version that recorded no file says nothing about it, so the page
	// keeps the one it has (ADR-0385 decision 8).
	other := was.FileID != "" && (cur.File == nil || cur.File.ID != was.FileID)
	if other {
		if next.File, err = r.q.fileInfo(ctx, r.org, was.FileID); err != nil {
			return 0, err
		}
	}
	same, err := sameContent(cur, next)
	if err != nil || same {
		return 0, err
	}
	if err := r.may(cur.ID); err != nil {
		return 0, err
	}
	if other {
		if err := r.q.putFile(ctx, mustID(cur.ID), mustID(was.FileID)); err != nil {
			return 0, err
		}
	}
	return cur.Version + 1, r.store.putBack(ctx, r.q, r.org, cur, &next, write{
		kind: kindRevert, why: r.why, status: true, loses: func(id string) bool { return r.may(id) == nil },
		back: func(cur document.Node, to string) error {
			return giveBack(ctx, r.q, r.org, r.editor, cur, to, r.grant, r.unasked)
		},
	})
}

// below takes back the pages under the root: one made since goes to the
// trash, one trashed since comes back, and the rest take their content
// back where they stand. One moved in since is left as it is, with what
// was made under it, and so is one that was in the trash then.
func (r *revert) below(ctx context.Context) error {
	if err := lockSubtree(ctx, r.q, r.org, mustID(r.root)); err != nil {
		return err
	}
	rows, err := subtree(ctx, r.q, r.org, mustID(r.root))
	if err != nil {
		return err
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
				if !row.TrashedAt.Valid {
					if err := r.may(id); err != nil {
						return err
					}
				}
				if err := r.trash(ctx, id); err != nil {
					return err
				}
			}
			continue
		}
		was, err := r.stood(ctx, row.ID)
		if err != nil {
			return err
		}
		if !was.under {
			left[id] = true
			continue
		}
		if was.trashed {
			continue
		}
		if err := r.page(ctx, id, then[id]); err != nil {
			return err
		}
	}
	return nil
}

// stood answers where a page stood at the moment. A trip to the trash
// is read off the versions, whose kinds name it: a page's changes do
// not, and no later change takes such a version over.
func (r *revert) stood(ctx context.Context, pid pgtype.UUID) (place, error) {
	id := uuidString(pid)
	if known, ok := r.then[id]; ok {
		return known, nil
	}
	r.then[id] = place{}
	v, err := r.versionThen(ctx, pid)
	if err != nil || v == 0 {
		return place{}, err
	}
	row, err := r.q.VersionFrom(ctx, db.VersionFromParams{NodeID: pid, Version: int32(v)})
	if err != nil {
		return place{}, pgxerr.Classify(err, "read where the page stood", document.ErrHistory, nil)
	}
	if !row.ParentID.Valid {
		return place{}, nil
	}
	at, err := r.stood(ctx, row.ParentID)
	if err != nil {
		return place{}, err
	}
	if !at.trashed {
		if at.trashed, err = r.q.TrashedAtMoment(ctx, db.TrashedAtMomentParams{NodeID: pid, At: moment(r.moment)}); err != nil {
			return place{}, pgxerr.Classify(err, "read whether the page was in the trash", nil, nil)
		}
	}
	r.then[id] = at
	return at, nil
}

// trash puts a page made since in the trash, with what is under it, all
// of it made since too.
func (r *revert) trash(ctx context.Context, id string) error {
	cur, err := lock(ctx, r.q, r.org, id, r.reach)
	if err != nil || cur.TrashedAt != nil {
		return err
	}
	if _, err := r.q.SetSubtreeTrashed(ctx, db.SetSubtreeTrashedParams{Trashed: true, OrgGrn: r.org.String(), ID: mustID(id)}); err != nil {
		return pgxerr.Classify(err, "trash page", nil, nil)
	}
	if err := r.unpublish(ctx, id); err != nil {
		return err
	}
	return r.moved(ctx, cur, document.RevertTrashed)
}

// unpublish takes the page id and what is under it off their public
// links, as every trip to the trash and out of it does (ADR-0373).
func (r *revert) unpublish(ctx context.Context, id string) error {
	return pgxerr.Classify(r.q.RevokeSubtreePublications(ctx, db.RevokeSubtreePublicationsParams{OrgGrn: r.org.String(), ID: mustID(id)}),
		"take back the public links", nil, nil)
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
	cur, err := lock(ctx, r.q, r.org, id, r.reach)
	if err != nil {
		return err
	}
	outcome := document.RevertChanged
	if cur.TrashedAt != nil {
		above, err := readHeld(ctx, r.q, r.org, mustID(cur.Parent))
		if err != nil || !cur.TrashedAt.After(r.moment) || above.TrashedAt != nil {
			return err
		}
		if err := r.may(id); err != nil {
			return err
		}
		if err := r.q.SetPageTrashed(ctx, db.SetPageTrashedParams{Trashed: false, OrgGrn: r.org.String(), ID: mustID(id)}); err != nil {
			return pgxerr.Classify(err, "restore page", nil, nil)
		}
		if err := r.unpublish(ctx, id); err != nil {
			return err
		}
		outcome = document.RevertRestored
		if err := r.moved(ctx, cur, outcome); err != nil {
			return err
		}
		if cur, err = readHeld(ctx, r.q, r.org, mustID(id)); err != nil {
			return err
		}
	}
	was, err := r.versionAt(ctx, cur, v)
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
