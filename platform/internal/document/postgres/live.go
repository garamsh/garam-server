package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ document.LiveStore = (*Store)(nil)

// lockLive locks a page or a canvas the call reaches and that is
// neither reserved, a bot's home page nor in the trash, and reads it.
func lockLive(ctx context.Context, q *db.Queries, org grn.GRN, id, reach string) (document.Node, error) {
	n, err := lock(ctx, q, org, id, reach)
	if err != nil {
		return document.Node{}, err
	}
	if n.Reserved != "" || n.ID == reach || n.TrashedAt != nil {
		return document.Node{}, document.ErrReserved
	}
	if !document.Live(n.Kind) {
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
	ups, err := q.LiveUpdates(ctx, db.LiveUpdatesParams{NodeID: pid, After: row.Revision, Through: math.MaxInt64})
	if err != nil {
		return document.LiveState{}, pgxerr.Classify(err, "read the live updates", nil, nil)
	}
	st := document.LiveState{State: row.State, Revision: row.Revision, Updates: make([][]byte, len(ups))}
	for i, u := range ups {
		st.Updates[i] = u.Data
		st.Revision = u.Revision
	}
	if n := len(ups); n > 0 && time.Since(ups[n-1].At.Time) > document.FoldIdle {
		return s.fold(ctx, q, pid, st)
	}
	return st, nil
}

// fold takes st's updates into its state. The updates stay, and the
// state they came after does where none was kept near it: a version is
// read from the two.
func (s *Store) fold(ctx context.Context, q *db.Queries, id pgtype.UUID, st document.LiveState) (document.LiveState, error) {
	if err := q.InsertLiveCheckpoint(ctx, db.InsertLiveCheckpointParams{
		NodeID: id, Revision: st.Revision - int64(len(st.Updates)), State: st.State, Every: document.FoldAfter,
	}); err != nil {
		return document.LiveState{}, pgxerr.Classify(err, "keep the state folded", nil, nil)
	}
	folded, err := document.Fold(s.engine, st)
	if err != nil {
		return document.LiveState{}, err
	}
	if err := q.FoldLiveState(ctx, db.FoldLiveStateParams{NodeID: id, State: folded, Revision: st.Revision}); err != nil {
		return document.LiveState{}, pgxerr.Classify(err, "fold the live state", nil, nil)
	}
	return document.LiveState{State: folded, Revision: st.Revision}, nil
}

// keepLive keeps update as the next of st's, by editor, and folds the
// updates into the state once there are document.FoldAfter of them. It
// answers the revision the update was kept at.
func (s *Store) keepLive(ctx context.Context, q *db.Queries, id pgtype.UUID, st document.LiveState, editor string, update []byte) (int64, error) {
	rev := st.Revision + 1
	if err := q.InsertLiveUpdate(ctx, db.InsertLiveUpdateParams{NodeID: id, Revision: rev, Data: update, EditorGrn: editor}); err != nil {
		return 0, pgxerr.Classify(err, "keep the live update", nil, nil)
	}
	if err := announce(ctx, q, liveAnnouncement{Node: uuidString(id), Revision: rev}); err != nil {
		return 0, err
	}
	st.Updates, st.Revision = append(st.Updates, update), rev
	if len(st.Updates) < document.FoldAfter {
		return rev, nil
	}
	_, err := s.fold(ctx, q, id, st)
	return rev, err
}

// announce tells every process a stream may be open in what happened,
// when the transaction commits.
func announce(ctx context.Context, q *db.Queries, a liveAnnouncement) error {
	payload, err := json.Marshal(a)
	if err != nil {
		return errorx.Wrap(err, "announce the change", errorx.KindInternal)
	}
	return pgxerr.Classify(q.AnnounceLive(ctx, string(payload)), "announce the change", nil, nil)
}

// JoinLive implements document.LiveStore.
func (s *Store) JoinLive(ctx context.Context, org grn.GRN, id string) (document.LiveSync, error) {
	var out document.LiveSync
	err := s.tx(ctx, org, "join live", func(q *db.Queries) error {
		n, err := lockLive(ctx, q, org, id, "")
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
		n, err := lockLive(ctx, q, org, id, "")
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
// the other. The body it leaves is a change of the editor's in the
// page's automatic version (ADR-0380).
func (s *Store) PushLive(ctx context.Context, org grn.GRN, editor, id string, update []byte) (document.LivePush, error) {
	var out document.LivePush
	err := s.tx(ctx, org, "push live", func(q *db.Queries) error {
		cur, err := lockLive(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		st, err := s.live(ctx, q, cur)
		if err != nil {
			return err
		}
		body, err := document.ApplyUpdate(s.engine, cur.Kind, st, update)
		if err != nil {
			return err
		}
		if body == cur.Body {
			if err := fits(ctx, q, org, int64(len(update))); err != nil {
				return err
			}
			rev, err := s.keepLive(ctx, q, mustID(cur.ID), st, editor, update)
			out = document.LivePush{Node: cur, Revision: rev}
			return err
		}
		next := cur
		next.Body, next.Editor, next.Version = body, editor, cur.Version+1
		w := write{kind: kindEdit, live: &st, update: update}
		if err := s.keep(ctx, q, org, cur, &next, w); err != nil {
			return err
		}
		out = document.LivePush{Node: next, Revision: st.Revision + 1}
		return nil
	})
	return out, err
}

// Writing implements document.LiveStore.
func (s *Store) Writing(ctx context.Context, org grn.GRN, id string) ([]document.WritingMark, error) {
	if _, err := s.Node(ctx, org, id); err != nil {
		return nil, err
	}
	return marksOf(ctx, s.q, mustID(id))
}

// CheckLive implements document.LiveStore.
func (s *Store) CheckLive(ctx context.Context, org grn.GRN, id string) error {
	return s.tx(ctx, org, "check live", func(q *db.Queries) error {
		_, err := lockLive(ctx, q, org, id, "")
		return err
	})
}
