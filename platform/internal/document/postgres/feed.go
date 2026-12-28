package postgres

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/lapsing"
	"github.com/garamsh/garam-server/platform/internal/pglisten"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// LiveChannel is the Postgres LISTEN/NOTIFY channel a kept update is
// announced on, from the transaction that kept it.
const LiveChannel = "garam_live_update"

// followBuffer is how many events a follower may hold unread before it
// loses the next ones.
const followBuffer = 64

// A process hands its followers no more than cursorsASecond places of
// one connection, and counts at most cursorCounted connections.
const (
	cursorsASecond = 5
	cursorCounted  = 10_000
)

// liveAnnouncement is what a notification carries: which node something
// happened to, and either the revision it kept an update at, the bot
// that marked its blocks, the page whose fields or place changed, or a
// person's place in it. The update and the marks are read from their
// tables, since a notification takes under 8000 bytes and either may be
// larger. A place has no table, so it travels here, sealed (ADR-0428).
type liveAnnouncement struct {
	Node     string `json:"node"`
	Revision int64  `json:"revision,omitempty"`
	Writing  string `json:"writing,omitempty"`
	Page     string `json:"page,omitempty"`
	Version  int    `json:"version,omitempty"`
	Cursor   string `json:"cursor,omitempty"`
}

// Feed delivers the updates kept for a node to the streams open in this
// process. Updates are kept by any process; each hears of them over
// LISTEN/NOTIFY and reads the one named, so a stream sees the updates of
// an editor, of a bot's whole write and of another process alike.
type Feed struct {
	pool *pgxpool.Pool
	keys *seal.Keyring
	// cursors seals the places announced between processes; nil
	// announces none.
	cursors ca.Sealer
	passed  *lapsing.Map[int]

	mu        sync.Mutex
	followers map[string]map[*follower]struct{}
}

type follower struct {
	events chan document.LiveEvent
}

var _ document.LiveFeed = (*Feed)(nil)

// NewFeed constructs a Feed over pool, which opens the updates with
// keys. It delivers while it is listened to.
func NewFeed(pool *pgxpool.Pool, keys *seal.Keyring) *Feed {
	return &Feed{pool: pool, keys: keys, followers: map[string]map[*follower]struct{}{},
		passed: lapsing.New[int](time.Second, cursorCounted, nil)}
}

// WithCursorSealer gives the Feed what seals the places announced, whose
// key every process that announces or listens must share.
func (f *Feed) WithCursorSealer(sealer ca.Sealer) *Feed {
	f.cursors = sealer
	return f
}

// AnnounceCaret implements document.CaretAnnouncer.
func (f *Feed) AnnounceCaret(ctx context.Context, node string, c document.Caret) error {
	if f.cursors == nil {
		return errorx.New(errorx.KindUnavailable, "cursors are not configured")
	}
	id, err := uuid.Parse(node)
	if err != nil {
		return document.ErrUnknownNode
	}
	plain, err := json.Marshal(c)
	if err != nil {
		return errorx.New(errorx.KindInternal, "cursor: encode")
	}
	sealed, err := f.cursors.Seal(ctx, cursorBinding(id.String()), plain)
	if err != nil {
		return errorx.New(errorx.KindInternal, "cursor: seal")
	}
	payload, err := json.Marshal(liveAnnouncement{Node: id.String(), Cursor: base64.StdEncoding.EncodeToString(sealed)})
	if err != nil {
		return errorx.New(errorx.KindInternal, "cursor: encode")
	}
	if _, err := f.pool.Exec(ctx, "SELECT pg_notify($1, $2)", LiveChannel, string(payload)); err != nil {
		return errorx.Wrap(err, "cursor: announce", errorx.KindUnavailable)
	}
	return nil
}

// cursorBinding names where a sealed place belongs, so one does not
// open as another node's.
func cursorBinding(node string) []byte { return []byte(LiveChannel + " cursor " + node) }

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
		// A follower that is behind loses places before updates.
		if e.Caret != nil && len(fl.events) >= followBuffer/2 {
			continue
		}
		select {
		case fl.events <- e:
		default:
		}
	}
}

// Listening is the channel announced updates are delivered from. An
// update announced while no connection was open is not delivered, which
// the stream's catch-up makes up for.
func (f *Feed) Listening() pglisten.Channel {
	return pglisten.Channel{
		Name: LiveChannel,
		// What is named is read from its table before it is delivered.
		Aside: true,
		// A page nobody here follows takes no place in the queue, which
		// the other channels of the connection would wait behind. One
		// that does not read is left to Notified to report.
		Wanted: func(payload string) bool {
			var a liveAnnouncement
			return json.Unmarshal([]byte(payload), &a) != nil || f.followed(a.Node)
		},
		Notified: func(ctx context.Context, payload string) error {
			var a liveAnnouncement
			if err := json.Unmarshal([]byte(payload), &a); err != nil {
				return errorx.Wrap(err, "live feed: payload", errorx.KindInternal)
			}
			id, err := uuid.Parse(a.Node)
			if err != nil {
				return errorx.Wrap(err, "live feed: node", errorx.KindInternal)
			}
			f.tell(ctx, a, pgtype.UUID{Bytes: id, Valid: true})
			return nil
		},
	}
}

// Receive listens for the Feed alone until ctx is done. A process that
// listens to more than one channel gives Listening to pglisten.Listen
// with the others.
func (f *Feed) Receive(ctx context.Context) error {
	return pglisten.Listen(ctx, f.pool, f.Listening())
}

// tell reads what a names and hands it to the node's followers. What
// cannot be read is not delivered: for an update its revision shows the
// gap, and followers catch up.
func (f *Feed) tell(ctx context.Context, a liveAnnouncement, id pgtype.UUID) {
	switch {
	case a.Cursor != "":
		f.tellCursor(ctx, a)
	case a.Page != "":
		f.deliver(a.Node, document.LiveEvent{Page: &document.PageChange{ID: a.Page, Version: a.Version}})
	case a.Writing != "":
		marks, err := marksOf(ctx, newQueries(db.New(f.pool), sealpg.NewKeySpace(f.pool, f.keys).Reads()), id)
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

// tellCursor opens the place a carries and hands it to the node's
// followers. One that does not open is dropped.
func (f *Feed) tellCursor(ctx context.Context, a liveAnnouncement) {
	if f.cursors == nil {
		return
	}
	var c document.Caret
	sealed, err := base64.StdEncoding.DecodeString(a.Cursor)
	if err == nil {
		var plain []byte
		if plain, err = f.cursors.Open(ctx, cursorBinding(a.Node), sealed); err == nil {
			err = json.Unmarshal(plain, &c)
		}
	}
	if err != nil {
		slog.WarnContext(ctx, "live feed: a place did not open")
		return
	}
	if lapsing.Take(f.passed, c.Connection, cursorsASecond) {
		f.deliver(a.Node, document.LiveEvent{Caret: &c})
	}
}

// update reads the update the page id kept at revision.
func (f *Feed) update(ctx context.Context, id pgtype.UUID, revision int64) ([]byte, error) {
	q := newQueries(db.New(f.pool), sealpg.NewKeySpace(f.pool, f.keys).Reads())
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
