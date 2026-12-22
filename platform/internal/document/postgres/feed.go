package postgres

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/document/seal"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// LiveChannel is the Postgres LISTEN/NOTIFY channel a kept update is
// announced on, from the transaction that kept it.
const LiveChannel = "garam_live_update"

// followBuffer is how many events a follower may hold unread before it
// loses the next ones.
const followBuffer = 64

// How long Receive waits before reopening a connection, as the watch
// relay's does: short at first, because every open stream is silent
// until it reconnects, and capped so a database that is down is not
// retried into an outage.
const (
	feedReconnectMin = 100 * time.Millisecond
	feedReconnectMax = 30 * time.Second
)

// liveAnnouncement is what a notification carries: which node something
// happened to, and either the revision it kept an update at, the bot
// that marked its blocks, or the page whose fields or place changed.
// The update and the marks are read from their tables, since a
// notification takes under 8000 bytes and either may be larger.
type liveAnnouncement struct {
	Node     string `json:"node"`
	Revision int64  `json:"revision,omitempty"`
	Writing  string `json:"writing,omitempty"`
	Page     string `json:"page,omitempty"`
	Version  int    `json:"version,omitempty"`
}

// Feed delivers the updates kept for a node to the streams open in this
// process. Updates are kept by any process; each hears of them over
// LISTEN/NOTIFY and reads the one named, so a stream sees the updates of
// an editor, of a bot's whole write and of another process alike.
type Feed struct {
	pool *pgxpool.Pool
	keys *seal.Keyring

	mu        sync.Mutex
	followers map[string]map[*follower]struct{}
}

type follower struct {
	events chan document.LiveEvent
}

var _ document.LiveFeed = (*Feed)(nil)

// NewFeed constructs a Feed over pool, which opens the updates with
// keys. Receive must run for it to deliver.
func NewFeed(pool *pgxpool.Pool, keys *seal.Keyring) *Feed {
	return &Feed{pool: pool, keys: keys, followers: map[string]map[*follower]struct{}{}}
}

// Follow implements document.LiveFeed.
func (f *Feed) Follow(ctx context.Context, node string) (<-chan document.LiveEvent, func()) {
	if id, err := uuid.Parse(node); err == nil {
		node = id.String()
	}
	fl := &follower{events: make(chan document.LiveEvent, followBuffer)}
	f.mu.Lock()
	if f.followers[node] == nil {
		f.followers[node] = map[*follower]struct{}{}
	}
	f.followers[node][fl] = struct{}{}
	f.mu.Unlock()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			f.mu.Lock()
			delete(f.followers[node], fl)
			if len(f.followers[node]) == 0 {
				delete(f.followers, node)
			}
			f.mu.Unlock()
		})
	}
	context.AfterFunc(ctx, stop)
	return fl.events, stop
}

// followed reports whether a stream here follows node.
func (f *Feed) followed(node string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.followers[node]) > 0
}

// deliver hands e to every follower of node. One whose buffer is full
// loses it: its revisions show the gap.
func (f *Feed) deliver(node string, e document.LiveEvent) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for fl := range f.followers[node] {
		select {
		case fl.events <- e:
		default:
		}
	}
}

// Receive delivers announced updates until ctx is done. It holds one
// connection for the process, and answers every failure by
// reconnecting; an update announced while no connection was open is
// not delivered, which the stream's catch-up makes up for.
func (f *Feed) Receive(ctx context.Context) error {
	delay := feedReconnectMin
	for {
		connected, err := f.receive(ctx)
		if ctx.Err() != nil {
			return errorx.Wrap(err, "live feed: stopped", errorx.KindUnavailable)
		}
		if connected {
			delay = feedReconnectMin
		}
		slog.WarnContext(ctx, "live feed reconnecting",
			slog.String("error", err.Error()),
			slog.Duration("in", delay))
		select {
		case <-ctx.Done():
			return errorx.Wrap(ctx.Err(), "live feed: stopped", errorx.KindUnavailable)
		case <-time.After(delay):
		}
		delay = min(delay*2, feedReconnectMax)
	}
}

// receive holds one connection for as long as it lasts and reports
// whether it was established.
func (f *Feed) receive(ctx context.Context) (bool, error) {
	conn, err := f.pool.Acquire(ctx)
	if err != nil {
		return false, errorx.Wrap(err, "live feed: acquire", errorx.KindUnavailable)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "LISTEN "+LiveChannel); err != nil {
		return false, errorx.Wrap(err, "live feed: listen", errorx.KindUnavailable)
	}
	for {
		n, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			return true, errorx.Wrap(err, "live feed: wait", errorx.KindUnavailable)
		}
		var a liveAnnouncement
		if err := json.Unmarshal([]byte(n.Payload), &a); err != nil {
			return true, errorx.Wrap(err, "live feed: payload", errorx.KindInternal)
		}
		id, err := uuid.Parse(a.Node)
		if err != nil {
			return true, errorx.Wrap(err, "live feed: node", errorx.KindInternal)
		}
		if !f.followed(a.Node) {
			continue
		}
		f.tell(ctx, a, pgtype.UUID{Bytes: id, Valid: true})
	}
}

// tell reads what a names and hands it to the node's followers. What
// cannot be read is not delivered: for an update its revision shows the
// gap, and followers catch up.
func (f *Feed) tell(ctx context.Context, a liveAnnouncement, id pgtype.UUID) {
	switch {
	case a.Page != "":
		f.deliver(a.Node, document.LiveEvent{Page: &document.PageChange{ID: a.Page, Version: a.Version}})
	case a.Writing != "":
		marks, err := marksOf(ctx, newQueries(db.New(f.pool), f.keys), id)
		if err != nil {
			slog.WarnContext(ctx, "live feed: marks not read", slog.String("error", err.Error()))
			return
		}
		for _, m := range marks {
			if m.By == a.Writing {
				f.deliver(a.Node, document.LiveEvent{Writing: &m})
			}
		}
	default:
		data, err := f.update(ctx, id, a.Revision)
		if err != nil {
			slog.WarnContext(ctx, "live feed: update not read", slog.String("error", err.Error()))
			return
		}
		f.deliver(a.Node, document.LiveEvent{Update: data, Revision: a.Revision})
	}
}

// update reads the update the page id kept at revision.
func (f *Feed) update(ctx context.Context, id pgtype.UUID, revision int64) ([]byte, error) {
	q := newQueries(db.New(f.pool), f.keys)
	r, err := q.LiveUpdateAt(ctx, db.LiveUpdateAtParams{NodeID: id, Revision: revision})
	if err != nil {
		return nil, pgxerr.Classify(err, "read a live update", nil, nil)
	}
	org, err := grn.Parse(r.OrgGrn)
	if err != nil {
		return nil, err
	}
	return q.openLive(ctx, org, id, colLiveUpdate, revision, r.KeyVersion, r.Data, r.DataSealed)
}
