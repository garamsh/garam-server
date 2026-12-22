package postgres

import (
	"context"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/pglisten"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam/lib/grn"
)

// Channel is the Postgres LISTEN/NOTIFY channel a change of presence is
// announced on, from the transaction that made it. The payload is the
// organization's GRN and nothing else. The trigger of the migration
// that ends a replaced bot's work announces on it too.
const Channel = "garam_presence"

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

// Listening is the channel the Feed tells from.
func (f *Feed) Listening() pglisten.Channel {
	return pglisten.Channel{
		Name: Channel,
		// What was announced while nothing listened is lost, so every
		// follower reads again.
		Connected: func() { f.tell("") },
		Notified: func(_ context.Context, org string) error {
			f.tell(org)
			return nil
		},
	}
}

// Receive listens for the Feed alone until ctx ends. A process that
// listens to more than one channel gives Listening to pglisten.Listen
// with the others.
func (f *Feed) Receive(ctx context.Context) error {
	return pglisten.Listen(ctx, f.pool, f.Listening())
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
