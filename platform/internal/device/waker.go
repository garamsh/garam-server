package device

import (
	"context"
	"sync"
	"time"

	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// How many asks a process holds, how many pushes it sends at once, and how
// long one may take.
const (
	wakesHeld    = 1024
	wakesAtOnce  = 8
	wakeLastsFor = 10 * time.Second
)

type wake struct {
	owner    grn.GRN
	from, to remote.Hash
}

// Waker sends pushes apart from what asks for them, so that a push
// service that is slow or gone delays no envelope. An ask it has no room
// for is dropped: what it told of waits in any case.
type Waker struct {
	service *Service
	pushers map[Platform]Pusher
	asked   chan wake
	report  func(error)
}

// NewWaker constructs a Waker, which tells report what failed.
func NewWaker(service *Service, pushers map[Platform]Pusher, report func(error)) *Waker {
	return &Waker{service: service, pushers: pushers, asked: make(chan wake, wakesHeld), report: report}
}

// Ask takes a host's ask that the phone to be woken, without waiting.
func (w *Waker) Ask(owner grn.GRN, from, to remote.Hash) {
	select {
	case w.asked <- wake{owner: owner, from: from, to: to}:
	default:
	}
}

// Run sends what is asked until ctx ends.
func (w *Waker) Run(ctx context.Context) {
	var workers sync.WaitGroup
	for range wakesAtOnce {
		workers.Go(func() {
			for {
				select {
				case <-ctx.Done():
					return
				case one := <-w.asked:
					w.send(ctx, one)
				}
			}
		})
	}
	workers.Wait()
}

func (w *Waker) send(ctx context.Context, one wake) {
	ctx, cancel := context.WithTimeout(ctx, wakeLastsFor)
	defer cancel()
	if err := w.service.Wake(ctx, one.owner, one.from, one.to, w.pushers); err != nil {
		w.report(err)
	}
}
