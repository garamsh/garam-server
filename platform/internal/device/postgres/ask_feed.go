package postgres

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam-server/platform/internal/pglisten"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// AskChannel is the Postgres LISTEN/NOTIFY channel a request to a PC and
// its answer travel on. The payload is a device.AskNote.
const AskChannel = "garam_remote_ask"

// How many notes a follower may leave unread before the next is dropped.
// An account is handed a few an hour.
const asksKept = 16

// AskFeed tells the followers in this process of the requests and answers
// of their person, whichever process took them. What is sent while
// nothing listens is lost, and the asker is answered as by a PC that is
// off.
type AskFeed struct {
	mu        sync.Mutex
	followers map[string]map[chan device.AskNote]struct{}
}

var _ device.Asks = (*AskFeed)(nil)

// NewAskFeed constructs an AskFeed, which tells what Listening hears.
func NewAskFeed() *AskFeed {
	return &AskFeed{followers: map[string]map[chan device.AskNote]struct{}{}}
}

// Follow implements device.Asks.
func (f *AskFeed) Follow(owner grn.GRN) (<-chan device.AskNote, func()) {
	notes := make(chan device.AskNote, asksKept)
	key := owner.String()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.followers[key] == nil {
		f.followers[key] = map[chan device.AskNote]struct{}{}
	}
	f.followers[key][notes] = struct{}{}
	return notes, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		delete(f.followers[key], notes)
		if len(f.followers[key]) == 0 {
			delete(f.followers, key)
		}
	}
}

// Listening is the channel the AskFeed tells from.
func (f *AskFeed) Listening() pglisten.Channel {
	return pglisten.Channel{
		Name:      AskChannel,
		Connected: func() {},
		Notified: func(_ context.Context, payload string) error {
			var note device.AskNote
			if err := json.Unmarshal([]byte(payload), &note); err != nil {
				return errorx.Wrap(err, "read a request")
			}
			f.tell(note)
			return nil
		},
	}
}

func (f *AskFeed) tell(note device.AskNote) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for notes := range f.followers[note.Owner] {
		select {
		case notes <- note:
		default:
		}
	}
}
