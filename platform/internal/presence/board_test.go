package presence_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam/lib/grn"
)

// heardAgain is a store whose one participant is heard again at each
// read, saying what they said before.
type heardAgain struct {
	presence.Store
	mu    sync.Mutex
	reads int
	first time.Time
}

func (h *heardAgain) Entries(context.Context, grn.GRN, time.Time) ([]presence.Entry, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reads++
	return []presence.Entry{{Who: "who", Status: presence.Online, SeenAt: h.first.Add(time.Duration(h.reads) * time.Second)}}, nil
}

type told chan struct{}

func (c told) Follow(grn.GRN) (<-chan struct{}, func()) { return c, func() {} }

// TestBoard_OneWhoBeginsToWatchIsToldWhenEachWasLastHeard holds that a
// read which changes no status still moves what a later watcher is told.
func TestBoard_OneWhoBeginsToWatchIsToldWhenEachWasLastHeard(t *testing.T) {
	store := &heardAgain{first: time.Now()}
	changes := make(told)
	board := presence.NewBoard(store, changes, time.Millisecond)
	org := grn.New(grn.RootOwner, "org", "acme")
	early, stop := board.Watch(org)
	t.Cleanup(stop)
	require.Equal(t, store.first.Add(time.Second), (<-early)[0].SeenAt)

	// The board takes a change only when it has read the last one, so the
	// third is taken once the second read is kept.
	changes <- struct{}{}
	changes <- struct{}{}

	late, stopLate := board.Watch(org)
	t.Cleanup(stopLate)
	assert.True(t, (<-late)[0].SeenAt.After(store.first.Add(time.Second)))
	assert.Empty(t, early, "who already watches is told nothing that did not change")
}
