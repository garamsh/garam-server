package orgservice

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
)

// EventsChannel is what a service announces on as it writes an event.
const EventsChannel = "garam_service_events"

const (
	// takeEvery is how long a taker waits where nothing wakes it.
	takeEvery = 10 * time.Second
	// sweepEvery is how often what is done with is deleted.
	sweepEvery = time.Hour
	// admitWait is how long one event's question is waited for.
	admitWait = 10 * time.Second
)

// Inbox is what the base does with the events it takes.
type Inbox interface {
	// AddEvent makes the row of e, or takes rows back where e is gone, in
	// tx. One given twice makes one row.
	AddEvent(ctx context.Context, tx pgx.Tx, e Event) error
	// SweepRows deletes the rows taken back long ago, and those that came
	// a year ago and ask nothing still open.
	SweepRows(ctx context.Context) error
}

// Taker takes one service's events into the Inbox. Any number of
// processes may run one: the service takes one at a time.
type Taker struct {
	Service string
	Events  Events
	Inbox   Inbox
	// Admit, where set, is asked of each event before it is handed over.
	// False ends the event with no row and for good; an error leaves it
	// to be tried again.
	Admit func(context.Context, Event) (bool, error)
	// Report, where set, is told how the events not taken stand.
	Report func(Waiting)
	wake   chan struct{}
}

// NewTaker takes the events of the service into inbox.
func NewTaker(service string, events Events, inbox Inbox) *Taker {
	return &Taker{Service: service, Events: events, Inbox: inbox, wake: make(chan struct{}, 1)}
}

// Wake has the taker look now.
func (t *Taker) Wake() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

// Take takes every event that may be taken now. One that fails is put
// off and does not stop the others, and once a question got no answer
// those that must be asked wait for the next time.
func (t *Taker) Take(ctx context.Context) {
	silent := false
	for ctx.Err() == nil {
		var unasked int64
		took, err := t.Events.TakeEvent(ctx, silent, func(ctx context.Context, tx pgx.Tx, e Event) error {
			e.Service = t.Service
			if t.Admit != nil {
				ask, cancel := context.WithTimeout(ctx, admitWait)
				defer cancel()
				ok, err := t.Admit(ask, e)
				if err != nil {
					unasked = e.Number
					return err
				}
				if !ok {
					return nil
				}
			}
			return t.Inbox.AddEvent(ctx, tx, e)
		})
		silent = silent || errors.Is(err, ErrUnanswered)
		switch {
		case err == nil:
		case unasked != 0:
			// The number alone: what was asked names who may read what.
			slog.WarnContext(ctx, "an event's reader is not asked about",
				slog.String("service", t.Service), slog.Int64("event", unasked))
		default:
			slog.WarnContext(ctx, "an event is not taken",
				slog.String("service", t.Service), slog.String("error", err.Error()))
		}
		if !took {
			return
		}
	}
}

// Run takes events until ctx ends.
func (t *Taker) Run(ctx context.Context) {
	look := time.NewTicker(takeEvery)
	defer look.Stop()
	var swept time.Time
	for {
		t.Take(ctx)
		t.report(ctx)
		if time.Since(swept) >= sweepEvery {
			t.sweep(ctx)
			swept = time.Now()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.wake:
		case <-look.C:
		}
	}
}

func (t *Taker) report(ctx context.Context) {
	if t.Report == nil {
		return
	}
	waiting, err := t.Events.EventsWaiting(ctx)
	if err != nil {
		slog.WarnContext(ctx, "events that wait are not counted",
			slog.String("service", t.Service), slog.String("error", err.Error()))
		return
	}
	t.Report(waiting)
}

func (t *Taker) sweep(ctx context.Context) {
	if err := t.Events.SweepEvents(ctx); err != nil {
		slog.WarnContext(ctx, "taken events are not swept",
			slog.String("service", t.Service), slog.String("error", err.Error()))
	}
	if err := t.Inbox.SweepRows(ctx); err != nil {
		slog.WarnContext(ctx, "rows taken back are not swept",
			slog.String("service", t.Service), slog.String("error", err.Error()))
	}
}
