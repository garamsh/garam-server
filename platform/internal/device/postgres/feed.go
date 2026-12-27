package postgres

import (
	"context"
	"sync"

	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam-server/platform/internal/pglisten"
	"github.com/garamsh/garam/lib/grn"
)

// Channel is the Postgres LISTEN/NOTIFY channel a change of a person's
// devices is announced on, by the triggers of their tables. The payload
// is the person's GRN and nothing else.
const Channel = "garam_remote"

// Feed tells the followers in this process of the people something
// changed of, whichever process changed it.
type Feed struct {
	mu        sync.Mutex
	followers map[string]map[chan struct{}]struct{}
}

var _ device.Changes = (*Feed)(nil)

// NewFeed constructs a Feed, which tells what Listening hears.
func NewFeed() *Feed {
	return &Feed{followers: map[string]map[chan struct{}]struct{}{}}
}

// Follow implements device.Changes.
func (f *Feed) Follow(owner grn.GRN) (<-chan struct{}, func()) {
	changed := make(chan struct{}, 1)
	key := owner.String()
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
		Notified: func(_ context.Context, owner string) error {
			f.tell(owner)
			return nil
		},
	}
}

// tell marks the followers of owner, everyone's where owner is empty. A
// follower that has not read the last mark needs no second one.
func (f *Feed) tell(owner string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for key, followers := range f.followers {
		if owner != "" && key != owner {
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
