package presence

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/garamsh/garam/lib/grn"
)

// Changes tells that something was said of an organization's
// participants.
type Changes interface {
	// Follow answers a channel that has a value after something was said
	// of org's participants, or may have been, until stop is called.
	Follow(org grn.GRN) (changed <-chan struct{}, stop func())
}

// How a stream of statuses is paced: changes are gathered for Gather
// before they are told, a line with nothing in it is written every Beat
// so a quiet stream is told from a cut one, and what a viewer may read
// is asked again every Recheck.
const (
	Gather  = time.Second
	Beat    = 30 * time.Second
	Recheck = time.Minute
)

// Board tells whoever watches an organization its participants'
// statuses as they change. It reads an organization once for all that
// watch it, and reads nothing of one nobody watches.
type Board struct {
	store   Store
	changes Changes
	gather  time.Duration

	mu    sync.Mutex
	rooms map[grn.GRN]*room
}

// room is an organization that is watched.
type room struct {
	viewers map[chan []Entry]struct{}
	last    []Entry
	end     context.CancelFunc
}

// NewBoard constructs a Board that tells changes gathered for gather.
func NewBoard(store Store, changes Changes, gather time.Duration) *Board {
	return &Board{store: store, changes: changes, gather: gather, rooms: map[grn.GRN]*room{}}
}

// Watch answers a channel of every participant's status, the present
// one first and then after each change, until stop is called. A watcher
// that is slow misses those between and is given the latest. The
// channel is closed where the statuses can no longer be read, so nobody
// shows an old one.
func (b *Board) Watch(org grn.GRN) (entries <-chan []Entry, stop func()) {
	viewer := make(chan []Entry, 1)
	b.mu.Lock()
	defer b.mu.Unlock()
	at := b.rooms[org]
	if at == nil {
		ctx, end := context.WithCancel(context.Background())
		at = &room{viewers: map[chan []Entry]struct{}{}, end: end}
		b.rooms[org] = at
		go b.run(ctx, org, at)
	}
	at.viewers[viewer] = struct{}{}
	if at.last != nil {
		viewer <- at.last
	}
	return viewer, sync.OnceFunc(func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		delete(at.viewers, viewer)
		if len(at.viewers) == 0 {
			b.close(org, at)
		}
	})
}

// close ends a room. b.mu is held.
func (b *Board) close(org grn.GRN, at *room) {
	at.end()
	if b.rooms[org] == at {
		delete(b.rooms, org)
	}
}

// run reads org and tells its viewers, whenever something was said of
// it and when a status ends by itself.
func (b *Board) run(ctx context.Context, org grn.GRN, at *room) {
	changed, stop := b.changes.Follow(org)
	defer stop()
	for {
		entries, err := b.store.Entries(ctx, org, time.Now().UTC())
		if err != nil {
			if ctx.Err() == nil {
				slog.WarnContext(ctx, "presence board: not read", slog.String("org", org.String()), slog.String("error", err.Error()))
			}
			b.abandon(org, at)
			return
		}
		b.tell(at, entries)
		ends := time.NewTimer(untilNext(entries, time.Now()))
		select {
		case <-ctx.Done():
			ends.Stop()
			return
		case <-ends.C:
		case <-changed:
			ends.Stop()
			select {
			case <-ctx.Done():
				return
			case <-time.After(b.gather):
			}
		}
	}
}

// untilNext is how long until the first status may end by itself.
func untilNext(entries []Entry, now time.Time) time.Duration {
	first := now.Add(TTL)
	for _, e := range entries {
		if !e.Until.IsZero() && e.Until.Before(first) {
			first = e.Until
		}
	}
	// A status holds up to its end and not past it.
	return max(first.Sub(now), 0) + 10*time.Millisecond
}

// tell gives entries to every viewer, where they are others than the
// last.
func (b *Board) tell(at *room, entries []Entry) {
	b.mu.Lock()
	defer b.mu.Unlock()
	same := at.last != nil && slices.EqualFunc(at.last, entries, Entry.Same)
	// Kept though nothing changed, so that one who begins to watch is told
	// when each was last heard and not when it last changed.
	at.last = entries
	if same {
		return
	}
	for viewer := range at.viewers {
		select {
		case <-viewer:
		default:
		}
		viewer <- entries
	}
}

// abandon closes every viewer's channel and the room.
func (b *Board) abandon(org grn.GRN, at *room) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for viewer := range at.viewers {
		delete(at.viewers, viewer)
		close(viewer)
	}
	b.close(org, at)
}
