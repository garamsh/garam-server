package postgres

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Channel is the Postgres LISTEN/NOTIFY channel a change of presence is
// announced on, from the transaction that made it. The payload is the
// organization's GRN and nothing else. The trigger of the migration
// that ends a replaced bot's work announces on it too.
const Channel = "garam_presence"

// How long Receive waits before reopening a connection: short at first,
// because every open stream is told nothing until it reconnects, and
// capped so a database that is down is not retried into an outage.
const (
	reconnectMin = 100 * time.Millisecond
	reconnectMax = 30 * time.Second
)

// Feed tells the followers in this process of the organizations
// something was said of, whichever process kept it.
type Feed struct {
	pool *pgxpool.Pool

	mu        sync.Mutex
	followers map[string]map[chan struct{}]struct{}
}

var _ presence.Changes = (*Feed)(nil)

// NewFeed constructs a Feed over pool. Receive must run for it to tell.
func NewFeed(pool *pgxpool.Pool) *Feed {
	return &Feed{pool: pool, followers: map[string]map[chan struct{}]struct{}{}}
}

// Follow implements presence.Changes.
func (f *Feed) Follow(org grn.GRN) (<-chan struct{}, func()) {
	changed := make(chan struct{}, 1)
	key := org.String()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.followers[key] == nil {
		f.followers[key] = map[chan struct{}]struct{}{}
	}
	f.followers[key][changed] = struct{}{}
	return changed, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		delete(f.followers[key], changed)
		if len(f.followers[key]) == 0 {
			delete(f.followers, key)
		}
	}
}

// Receive listens until ctx ends, reopening a connection that is lost.
func (f *Feed) Receive(ctx context.Context) error {
	delay := reconnectMin
	for {
		connected, err := f.receive(ctx)
		if ctx.Err() != nil {
			return errorx.Wrap(err, "presence feed: stopped", errorx.KindUnavailable)
		}
		if connected {
			delay = reconnectMin
		}
		slog.WarnContext(ctx, "presence feed reconnecting",
			slog.String("error", err.Error()),
			slog.Duration("in", delay))
		select {
		case <-ctx.Done():
			return errorx.Wrap(ctx.Err(), "presence feed: stopped", errorx.KindUnavailable)
		case <-time.After(delay):
		}
		delay = min(delay*2, reconnectMax)
	}
}

// receive holds one connection for as long as it lasts and reports
// whether it was established.
func (f *Feed) receive(ctx context.Context) (bool, error) {
	conn, err := f.pool.Acquire(ctx)
	if err != nil {
		return false, errorx.Wrap(err, "presence feed: acquire", errorx.KindUnavailable)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "LISTEN "+Channel); err != nil {
		return false, errorx.Wrap(err, "presence feed: listen", errorx.KindUnavailable)
	}
	// What was announced while nothing listened is lost, so every
	// follower reads again.
	f.tell("")
	for {
		n, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			return true, errorx.Wrap(err, "presence feed: wait", errorx.KindUnavailable)
		}
		f.tell(n.Payload)
	}
}

// tell marks the followers of org changed, those of every organization
// where org is empty. A follower that has not read the last mark needs
// no second one.
func (f *Feed) tell(org string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for key, followers := range f.followers {
		if org != "" && key != org {
			continue
		}
		for changed := range followers {
			select {
			case changed <- struct{}{}:
			default:
			}
		}
	}
}
