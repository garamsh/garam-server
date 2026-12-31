package device

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// How many asks and pushes a process holds, how many it works on at once
// in each step, how long one step may take, and how long a waker that is
// told to end goes on with what it holds.
const (
	wakesHeld    = 1024
	wakesAtOnce  = 8
	wakeLastsFor = 10 * time.Second
	drainsFor    = 5 * time.Second
)

// heldSlack is how much later than the database's bound a held ask is
// taken up, so that the bound has passed by then.
const heldSlack = 100 * time.Millisecond

type wake struct {
	owner    grn.GRN
	from, to remote.Hash
	// senders are those whose asks were held, and is nil for an ask that
	// comes from a host.
	senders []remote.Hash
}

type push struct {
	owner grn.GRN
	to    remote.Hash
	token PushToken
}

type phone struct {
	owner grn.GRN
	to    remote.Hash
}

type held struct {
	from    remote.Hash
	senders []remote.Hash
	timer   *time.Timer
}

// Waker sends pushes apart from what asks for them, so that a push
// service that is slow or gone delays no envelope. Each platform has its
// own room and workers, so that one service's slowness is not the other's.
// What it has no room for is dropped: what it told of waits in any case.
type Waker struct {
	service *Service
	pushers map[Platform]Pusher
	asked   chan wake
	sends   map[Platform]chan push
	report  func(error)

	mu sync.Mutex
	// held has the one ask of each phone that waits for the bound between
	// two pushes to pass.
	held  map[phone]*held
	ended bool
}

// NewWaker constructs a Waker, which tells report what failed.
func NewWaker(service *Service, pushers map[Platform]Pusher, report func(error)) *Waker {
	sends := map[Platform]chan push{}
	for platform := range pushers {
		sends[platform] = make(chan push, wakesHeld)
	}
	return &Waker{service: service, pushers: pushers, asked: make(chan wake, wakesHeld),
		sends: sends, report: report, held: map[phone]*held{}}
}

// Ask takes a host's ask that the phone to be woken, without waiting.
func (w *Waker) Ask(owner grn.GRN, from, to remote.Hash) {
	w.offer(wake{owner: owner, from: from, to: to})
}

func (w *Waker) offer(one wake) {
	select {
	case w.asked <- one:
	default:
	}
}

// Run sends what is asked until ctx ends, then what it already holds, for
// drainsFor at most. An ask held for the bound between two pushes is not
// sent early and is dropped.
func (w *Waker) Run(ctx context.Context) {
	work, abandon := context.WithCancel(context.WithoutCancel(ctx))
	defer abandon()
	stop := context.AfterFunc(ctx, func() {
		w.drop()
		time.AfterFunc(drainsFor, abandon)
	})
	defer stop()

	var claimers, senders sync.WaitGroup
	for range wakesAtOnce {
		claimers.Go(func() {
			drain(ctx, work, w.asked, func(one wake) { w.claim(work, one) })
		})
	}
	// claimed ends once nothing more is put where the senders take from.
	claimed, done := context.WithCancel(context.Background())
	for _, from := range w.sends {
		for range wakesAtOnce {
			senders.Go(func() {
				drain(claimed, work, from, func(one push) { w.send(work, one) })
			})
		}
	}
	claimers.Wait()
	done()
	senders.Wait()
	// The drop that ctx's end started may still be running.
	w.drop()
}

// drain does what comes from queue, and once ending is over what is left
// in it, until work is abandoned.
func drain[T any](ending, work context.Context, queue <-chan T, do func(T)) {
	for work.Err() == nil {
		select {
		case one := <-queue:
			do(one)
			continue
		default:
		}
		select {
		case one := <-queue:
			do(one)
		case <-ending.Done():
			if len(queue) == 0 {
				return
			}
		case <-work.Done():
			return
		}
	}
}

func (w *Waker) claim(ctx context.Context, one wake) {
	ctx, cancel := context.WithTimeout(ctx, wakeLastsFor)
	defer cancel()
	if one.senders != nil {
		waits, err := w.service.StillWaits(ctx, one.owner, one.senders, one.to)
		if err != nil {
			w.report(err)
		}
		if !waits {
			return
		}
	}
	token, due, err := w.service.TakePush(ctx, one.owner, one.from, one.to, w.pushers)
	if err != nil {
		w.report(err)
		return
	}
	if due {
		select {
		case w.sends[token.Platform] <- push{owner: one.owner, to: one.to, token: token}:
		default:
		}
		return
	}
	// A held ask that is refused now was answered by a push made since.
	if one.senders != nil {
		return
	}
	wait, err := w.service.PushWait(ctx, one.owner, one.to)
	if err != nil {
		w.report(err)
		return
	}
	if wait > 0 {
		w.hold(one, wait)
	}
}

// hold keeps one until the bound between two pushes has passed. A phone
// has one held ask, which every later one joins.
func (w *Waker) hold(one wake, wait time.Duration) {
	key := phone{owner: one.owner, to: one.to}
	w.mu.Lock()
	defer w.mu.Unlock()
	if at, ok := w.held[key]; ok {
		at.from = one.from
		if !slices.Contains(at.senders, one.from) {
			at.senders = append(at.senders, one.from)
		}
		return
	}
	if w.ended || len(w.held) >= wakesHeld {
		return
	}
	at := &held{from: one.from, senders: []remote.Hash{one.from}}
	w.held[key] = at
	at.timer = time.AfterFunc(wait+heldSlack, func() {
		w.mu.Lock()
		delete(w.held, key)
		again := wake{owner: key.owner, to: key.to, from: at.from, senders: at.senders}
		w.mu.Unlock()
		w.offer(again)
	})
}

func (w *Waker) drop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ended = true
	for key, at := range w.held {
		at.timer.Stop()
		delete(w.held, key)
	}
}

func (w *Waker) send(ctx context.Context, one push) {
	ctx, cancel := context.WithTimeout(ctx, wakeLastsFor)
	defer cancel()
	if err := w.service.SendPush(ctx, one.owner, one.to, one.token, w.pushers[one.token.Platform]); err != nil {
		w.report(err)
	}
}
