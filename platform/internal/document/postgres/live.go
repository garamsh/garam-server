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
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ document.LiveStore = (*Store)(nil)

// lockLive locks a page or a canvas the call reaches and that is
// neither reserved, a bot's home page nor in the trash, and reads it.
func lockLive(ctx context.Context, q *queries, org grn.GRN, id, reach string) (document.Node, error) {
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
func (s *Store) live(ctx context.Context, q *queries, org grn.GRN, n document.Node) (document.LiveState, error) {
	pid, _ := nodeID(n.ID)
	row, err := q.LiveState(ctx, pid)
	if errors.Is(err, pgx.ErrNoRows) {
		seed, err := document.Seed(s.engine, n.Body)
		if err != nil {
			return document.LiveState{}, err
		}
		if err := q.insertLiveState(ctx, org, pid, seed); err != nil {
			return document.LiveState{}, err
		}
		return document.LiveState{State: seed}, nil
	}
	if err != nil {
		return document.LiveState{}, pgxerr.Classify(err, "read the live state", nil, nil)
	}
	ups, err := q.liveUpdates(ctx, org, pid, row.Revision, math.MaxInt64)
	if err != nil {
		return document.LiveState{}, err
	}
	st := document.LiveState{Revision: row.Revision, Updates: make([][]byte, len(ups))}
	if st.State, err = q.openLive(ctx, org, pid, colLiveState, row.Revision, row.KeyVersion, row.State, row.StateSealed); err != nil {
		return document.LiveState{}, err
	}
	for i, u := range ups {
		st.Updates[i], st.Revision = u.data, u.revision
	}
	if n := len(ups); n > 0 && time.Since(ups[n-1].at) > document.FoldIdle {
		return s.fold(ctx, q, org, pid, st)
	}
	return st, nil
}

// fold takes st's updates into its state. The updates stay, and the
// state they came after does where none was kept near it: a version is
// read from the two.
func (s *Store) fold(ctx context.Context, q *queries, org grn.GRN, id pgtype.UUID, st document.LiveState) (document.LiveState, error) {
	if err := q.insertLiveCheckpoint(ctx, org, id, st.Revision-int64(len(st.Updates)), st.State); err != nil {
		return document.LiveState{}, err
	}
	folded, err := document.Fold(s.engine, st)
	if err != nil {
		return document.LiveState{}, err
	}
	if err := q.foldLiveState(ctx, org, id, st.Revision, folded); err != nil {
		return document.LiveState{}, err
	}
	return document.LiveState{State: folded, Revision: st.Revision}, nil
}

// keepLive keeps update as the next of st's, by editor, and folds the
// updates into the state once there are document.FoldAfter of them. It
// answers the revision the update was kept at.
func (s *Store) keepLive(ctx context.Context, q *queries, org grn.GRN, id pgtype.UUID, st document.LiveState, editor string, update []byte) (int64, error) {
	rev := st.Revision + 1
	if err := q.insertLiveUpdate(ctx, org, id, rev, editor, update); err != nil {
		return 0, err
	}
	if err := announce(ctx, q, liveAnnouncement{Node: uuidString(id), Revision: rev}); err != nil {
		return 0, err
	}
	st.Updates, st.Revision = append(st.Updates, update), rev
	if len(st.Updates) < document.FoldAfter {
		return rev, nil
	}
	_, err := s.fold(ctx, q, org, id, st)
	return rev, err
}

// announce tells every process a stream may be open in what happened,
// when the transaction commits.
func announce(ctx context.Context, q *queries, a liveAnnouncement) error {
	payload, err := json.Marshal(a)
	if err != nil {
		return errorx.Wrap(err, "announce the change", errorx.KindInternal)
	}
	return pgxerr.Classify(q.AnnounceLive(ctx, string(payload)), "announce the change", nil, nil)
}

// JoinLive implements document.LiveStore.
func (s *Store) JoinLive(ctx context.Context, org grn.GRN, id string) (document.LiveSync, error) {
	var out document.LiveSync
	err := s.tx(ctx, org, "join live", func(q *queries) error {
		n, err := lockLive(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		st, err := s.live(ctx, q, org, n)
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
	err := s.tx(ctx, org, "read live", func(q *queries) error {
		n, err := lockLive(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		st, err := s.live(ctx, q, org, n)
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
	err := s.tx(ctx, org, "push live", func(q *queries) error {
		cur, err := lockLive(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		st, err := s.live(ctx, q, org, cur)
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
			rev, err := s.keepLive(ctx, q, org, mustID(cur.ID), st, editor, update)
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
	return marksOf(ctx, s.reads(), mustID(id))
}

// CheckLive implements document.LiveStore.
func (s *Store) CheckLive(ctx context.Context, org grn.GRN, id string) error {
	return s.tx(ctx, org, "check live", func(q *queries) error {
		_, err := lockLive(ctx, q, org, id, "")
		return err
	})
}
