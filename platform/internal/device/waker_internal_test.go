package device

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// pushStore is the store of a waker alone: what a claim answers is what the
// test says.
type pushStore struct {
	Store
	mu       sync.Mutex
	platform map[remote.Hash]Platform
	// bound is until when a claim of a phone is refused.
	bound  map[remote.Hash]time.Time
	waits  bool
	looked []remote.Hash
}

func (s *pushStore) ClaimPush(
	_ context.Context, _ grn.GRN, _, to remote.Hash, _ []Platform, apart time.Duration, _ int32,
) (PushToken, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Now().Before(s.bound[to]) {
		return PushToken{}, false, nil
	}
	s.bound[to] = time.Now().Add(apart)
	return PushToken{Platform: s.platform[to], Token: "t", Language: "en"}, true, nil
}

func (s *pushStore) PushWait(_ context.Context, _ grn.GRN, to remote.Hash, _ time.Duration) (time.Duration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return max(time.Until(s.bound[to]), 0), nil
}

func (s *pushStore) StillWaits(_ context.Context, _ grn.GRN, from []remote.Hash, _ remote.Hash) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.looked = from
	return s.waits, nil
}

type pushes struct {
	mu   sync.Mutex
	at   []time.Time
	hang bool
}

func (p *pushes) Push(ctx context.Context, _ PushToken) error {
	p.mu.Lock()
	p.at = append(p.at, time.Now())
	p.mu.Unlock()
	if p.hang {
		<-ctx.Done()
		return ErrPushLater
	}
	return nil
}

func (p *pushes) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.at)
}

type woke struct {
	store         *pushStore
	apple, google *pushes
	waker         *Waker
	end           context.CancelFunc
	ran           chan struct{}
}

func newWoke() woke {
	w := woke{store: &pushStore{platform: map[remote.Hash]Platform{}, bound: map[remote.Hash]time.Time{}, waits: true},
		apple: &pushes{}, google: &pushes{}, ran: make(chan struct{})}
	w.waker = NewWaker(NewService(w.store, time.Now),
		map[Platform]Pusher{PlatformIOS: w.apple, PlatformAndroid: w.google}, func(error) {})
	return w
}

func (w *woke) run() {
	ctx, end := context.WithCancel(context.Background())
	w.end = end
	go func() { w.waker.Run(ctx); close(w.ran) }()
}

func (w *woke) stop() {
	w.end()
	<-w.ran
}

func (w *woke) ask(from, to byte) { w.waker.Ask(grn.GRN{}, remote.Hash{from}, remote.Hash{to}) }

func TestWaker_OneServicesSlownessIsNotTheOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWoke()
		for i := range byte(40) {
			w.store.platform[remote.Hash{i}] = PlatformAndroid
		}
		w.store.platform[remote.Hash{100}] = PlatformIOS
		w.google.hang = true
		w.run()
		for i := range byte(40) {
			w.ask(200, i)
		}
		synctest.Wait()
		w.ask(200, 100)
		synctest.Wait()
		assert.Equal(t, 1, w.apple.count())
		assert.Equal(t, wakesAtOnce, w.google.count())
		w.stop()
	})
}

func TestWaker_AnAskWithinTheBoundIsOnePushAtItsEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWoke()
		to := remote.Hash{1}
		w.store.platform[to] = PlatformIOS
		w.run()
		began := time.Now()
		w.ask(2, 1)
		synctest.Wait()
		for _, from := range []byte{2, 3, 3} {
			w.ask(from, 1)
			synctest.Wait()
		}
		time.Sleep(pushesApart - time.Second)
		synctest.Wait()
		assert.Equal(t, 1, w.apple.count())
		time.Sleep(2 * time.Second)
		synctest.Wait()
		assert.Equal(t, 2, w.apple.count())
		assert.GreaterOrEqual(t, w.apple.at[1].Sub(began), pushesApart)
		assert.Equal(t, []remote.Hash{{2}, {3}}, w.store.looked)

		// Nothing waits for the phone any more, so the held ask is none.
		w.ask(2, 1)
		synctest.Wait()
		w.store.mu.Lock()
		w.store.waits = false
		w.store.mu.Unlock()
		time.Sleep(2 * pushesApart)
		synctest.Wait()
		assert.Equal(t, 2, w.apple.count())
		w.stop()
	})
}

func TestWaker_AnEndedOneSendsWhatItHoldsForFiveSecondsAtMost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWoke()
		for i := range byte(30) {
			w.store.platform[remote.Hash{i}] = PlatformIOS
		}
		// Asked before the waker runs and ended at once, all of them are
		// sent still.
		for i := range byte(30) {
			w.ask(200, i)
		}
		w.run()
		w.stop()
		assert.Equal(t, 30, w.apple.count())
	})
	synctest.Test(t, func(t *testing.T) {
		w := newWoke()
		w.apple.hang = true
		for i := range byte(30) {
			w.store.platform[remote.Hash{i}] = PlatformIOS
			w.ask(200, i)
		}
		w.run()
		synctest.Wait()
		began := time.Now()
		w.stop()
		assert.Equal(t, drainsFor, time.Since(began))
	})
}

func TestWaker_AnEndedOneDropsWhatIsHeld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWoke()
		w.store.platform[remote.Hash{1}] = PlatformIOS
		w.run()
		w.ask(2, 1)
		synctest.Wait()
		w.ask(2, 1)
		synctest.Wait()
		w.stop()
		assert.Empty(t, w.waker.held)
		time.Sleep(2 * pushesApart)
		synctest.Wait()
		assert.Equal(t, 1, w.apple.count())
	})
}
