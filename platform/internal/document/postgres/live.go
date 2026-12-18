package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

var _ document.LiveStore = (*Store)(nil)

// lockLive locks a page or a canvas the organization's members reach
// and that is neither reserved nor in the trash, and reads it.
func lockLive(ctx context.Context, q *db.Queries, org grn.GRN, id string) (document.Node, error) {
	n, err := lock(ctx, q, org, id, "")
	if err != nil {
		return document.Node{}, err
	}
	if n.Reserved != "" || document.InTrash(n.Path) {
		return document.Node{}, document.ErrReserved
	}
	if !document.Live(n.Type) {
		return document.Node{}, document.ErrNotLive
	}
	return n, nil
}

// live reads the Yjs state of n, which q's transaction holds locked,
// making it from n's body where it has none yet.
func (s *Store) live(ctx context.Context, q *db.Queries, n document.Node) (document.LiveState, error) {
	pid, _ := nodeID(n.ID)
	row, err := q.LiveState(ctx, pid)
	if errors.Is(err, pgx.ErrNoRows) {
		seed, err := document.Seed(s.engine, n.Body)
		if err != nil {
			return document.LiveState{}, err
		}
		if err := q.InsertLiveState(ctx, db.InsertLiveStateParams{NodeID: pid, State: seed}); err != nil {
			return document.LiveState{}, pgxerr.Classify(err, "keep the live state", nil, nil)
		}
		return document.LiveState{State: seed}, nil
	}
	if err != nil {
		return document.LiveState{}, pgxerr.Classify(err, "read the live state", nil, nil)
	}
	ups, err := q.LiveUpdates(ctx, pid)
	if err != nil {
		return document.LiveState{}, pgxerr.Classify(err, "read the live updates", nil, nil)
	}
	st := document.LiveState{State: row.State, Revision: row.Revision, Updates: make([][]byte, len(ups))}
	for i, u := range ups {
		st.Updates[i] = u.Data
		st.Revision = u.Revision
	}
	return st, nil
}

// keepLive keeps update as the next of st's, by editor, and folds the
// updates into the state once there are document.FoldAfter of them. It
// answers the revision the update was kept at.
func (s *Store) keepLive(ctx context.Context, q *db.Queries, id pgtype.UUID, st document.LiveState, editor string, update []byte) (int64, error) {
	rev := st.Revision + 1
	if err := q.InsertLiveUpdate(ctx, db.InsertLiveUpdateParams{NodeID: id, Revision: rev, Data: update, EditorGrn: editor}); err != nil {
		return 0, pgxerr.Classify(err, "keep the live update", nil, nil)
	}
	payload, err := json.Marshal(liveAnnouncement{Node: uuid.UUID(id.Bytes).String(), Revision: rev})
	if err != nil {
		return 0, err
	}
	if err := q.AnnounceLive(ctx, string(payload)); err != nil {
		return 0, pgxerr.Classify(err, "announce the live update", nil, nil)
	}
	st.Updates = append(st.Updates, update)
	if len(st.Updates) < document.FoldAfter {
		return rev, nil
	}
	folded, err := document.Fold(s.engine, st)
	if err != nil {
		return 0, err
	}
	if err := q.FoldLiveState(ctx, db.FoldLiveStateParams{NodeID: id, State: folded, Revision: rev}); err != nil {
		return 0, pgxerr.Classify(err, "fold the live state", nil, nil)
	}
	if err := q.DeleteLiveUpdatesThrough(ctx, db.DeleteLiveUpdatesThroughParams{NodeID: id, Revision: rev}); err != nil {
		return 0, pgxerr.Classify(err, "fold the live state", nil, nil)
	}
	return rev, nil
}

// liveText makes n's body, just written whole, its Yjs state's by one
// update, where it has a state: one without makes it from the body when
// an editor first joins.
func (s *Store) liveText(ctx context.Context, q *db.Queries, n document.Node) error {
	if !document.Live(n.Type) {
		return nil
	}
	pid, _ := nodeID(n.ID)
	if _, err := q.LiveState(ctx, pid); errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return pgxerr.Classify(err, "read the live state", nil, nil)
	}
	st, err := s.live(ctx, q, n)
	if err != nil {
		return err
	}
	update, err := document.TextUpdate(s.engine, st, n.Body)
	if err != nil || update == nil {
		return err
	}
	_, err = s.keepLive(ctx, q, pid, st, n.Editor, update)
	return err
}

// JoinLive implements document.LiveStore.
func (s *Store) JoinLive(ctx context.Context, org grn.GRN, id string) (document.LiveSync, error) {
	var out document.LiveSync
	err := s.tx(ctx, org, "join live", func(q *db.Queries) error {
		n, err := lockLive(ctx, q, org, id)
		if err != nil {
			return err
		}
		st, err := s.live(ctx, q, n)
		if err != nil {
			return err
		}
		state, err := document.Fold(s.engine, st)
		if err != nil {
			return err
		}
		out = document.LiveSync{Update: state, Revision: st.Revision}
		return nil
	})
	return out, err
}

// LiveSince implements document.LiveStore.
func (s *Store) LiveSince(ctx context.Context, org grn.GRN, id string, vector []byte) (document.LiveSync, error) {
	var out document.LiveSync
	err := s.tx(ctx, org, "read live", func(q *db.Queries) error {
		n, err := lockLive(ctx, q, org, id)
		if err != nil {
			return err
		}
		st, err := s.live(ctx, q, n)
		if err != nil {
			return err
		}
		missing, err := document.Missing(s.engine, st, vector)
		if err != nil {
			return err
		}
		out = document.LiveSync{Update: missing, Revision: st.Revision}
		return nil
	})
	return out, err
}

// PushLive implements document.LiveStore. The node's row is locked
// while the update is merged, so two editors' pushes are kept one after
// the other. The body it leaves is a version of the editor's, which
// their next push within a minute takes over, so a person typing makes
// a version a minute rather than one a keystroke (ADR-0338 decision 5).
func (s *Store) PushLive(ctx context.Context, org grn.GRN, editor, id string, update []byte) (document.LivePush, error) {
	var out document.LivePush
	err := s.tx(ctx, org, "push live", func(q *db.Queries) error {
		cur, err := lockLive(ctx, q, org, id)
		if err != nil {
			return err
		}
		st, err := s.live(ctx, q, cur)
		if err != nil {
			return err
		}
		body, err := document.ApplyUpdate(s.engine, cur.Type, st, update)
		if err != nil {
			return err
		}
		pid, _ := nodeID(cur.ID)
		if err := fits(ctx, q, org, int64(len(update))); err != nil {
			return err
		}
		rev, err := s.keepLive(ctx, q, pid, st, editor, update)
		if err != nil {
			return err
		}
		out = document.LivePush{Node: cur, Revision: rev}
		if body == cur.Body {
			return nil
		}
		if _, err := q.DropLiveVersion(ctx, db.DropLiveVersionParams{NodeID: pid, Version: int32(cur.Version), EditorGrn: editor}); err != nil {
			return pgxerr.Classify(err, "take over the live version", nil, nil)
		}
		next := cur
		next.Body, next.Editor, next.Version = body, editor, cur.Version+1
		if err := rewrite(ctx, q, org, cur, &next, "live"); err != nil {
			return err
		}
		out.Node = next
		return nil
	})
	return out, err
}

// CheckLive implements document.LiveStore.
func (s *Store) CheckLive(ctx context.Context, org grn.GRN, id string) error {
	return s.tx(ctx, org, "check live", func(q *db.Queries) error {
		_, err := lockLive(ctx, q, org, id)
		return err
	})
}
