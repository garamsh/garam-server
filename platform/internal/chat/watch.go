package chat

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/grn"
)

const (
	// StopGrace is how long after a stop garam takes the last report and
	// the reply of the turn (ADR-0418 decision 7).
	StopGrace = 30 * time.Second
	// WatchWait is how long a held request waits for the turn's state to
	// change before answering it as it is (ADR-0418 decision 4).
	WatchWait = 25 * time.Second
)

// TurnState is what the process running a turn is told of it.
type TurnState struct {
	// Watched is whether the person of the conversation is looking at
	// the work.
	Watched bool
	// Stop is whether they stopped the turn.
	Stop bool
	// Gone is whether the turn was deleted.
	Gone bool
}

// TurnWakes is where a held request waits for its turn to be written.
type TurnWakes struct {
	mu      sync.Mutex
	waiters map[string]map[chan struct{}]struct{}
}

// NewTurnWakes constructs an empty TurnWakes.
func NewTurnWakes() *TurnWakes {
	return &TurnWakes{waiters: map[string]map[chan struct{}]struct{}{}}
}

// Subscribe answers a channel that receives once turn is written, and
// the func that stops it. A write while nothing receives is kept, once,
// so one between a read and the wait after it is not lost. A nil
// TurnWakes wakes nothing.
func (w *TurnWakes) Subscribe(turn string) (<-chan struct{}, func()) {
	if w == nil {
		return nil, func() {}
	}
	ch := make(chan struct{}, 1)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.waiters[turn] == nil {
		w.waiters[turn] = map[chan struct{}]struct{}{}
	}
	w.waiters[turn][ch] = struct{}{}
	return ch, func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		delete(w.waiters[turn], ch)
		if len(w.waiters[turn]) == 0 {
			delete(w.waiters, turn)
		}
	}
}

// Wake tells every request held on turn that it was written.
func (w *TurnWakes) Wake(turn string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	wake(w.waiters[turn])
}

// WakeAll tells every held request to read again, for when a write may
// have gone unheard.
func (w *TurnWakes) WakeAll() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, waiters := range w.waiters {
		wake(waiters)
	}
}

func wake(waiters map[chan struct{}]struct{}) {
	for ch := range waiters {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// WatchTurn holds a process's request for the turn it runs under claim:
// it answers the turn's state as soon as it is watched other than the
// process last heard, is to be stopped or is gone, and after wait or
// when ctx ends otherwise. It reads the turn when it is woken and when
// the time it is watched runs out, and holds nothing in between.
func WatchTurn(ctx context.Context, works Works, wakes *TurnWakes, bot grn.GRN, turn, claim string, heard bool, wait time.Duration) (TurnState, error) {
	id, err := uuid.Parse(turn)
	if err != nil {
		return TurnState{}, ErrNoTurn
	}
	// The wake names the turn in its canonical form.
	turn = id.String()
	woken, unsubscribe := wakes.Subscribe(turn)
	defer unsubscribe()
	deadline := time.Now().Add(wait)
	for {
		state, watchedFor, err := works.TurnState(ctx, bot, turn, claim)
		if err != nil {
			return TurnState{}, err
		}
		left := time.Until(deadline)
		if state.Watched != heard || state.Stop || state.Gone || left <= 0 {
			return state, nil
		}
		// Nothing is written when the time it is watched runs out.
		if state.Watched {
			left = min(left, watchedFor+time.Millisecond)
		}
		timer := time.NewTimer(left)
		select {
		case <-ctx.Done():
			timer.Stop()
			return state, nil
		case <-woken:
		case <-timer.C:
		}
		timer.Stop()
	}
}
