package orgexport

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/garamsh/garam-server/platform/internal/blob"
)

// Service makes the files of companies' data.
type Service interface {
	// Run makes them one at a time and clears away what has ended, until
	// ctx is done. It answers once what it was making is given back.
	Run(ctx context.Context)
}

// Pace is how long the service takes over what it does.
type Pace struct {
	// Look is how often it looks for an export to make, and Clear for
	// what to clear away.
	Look, Clear time.Duration
	// Lease is how long a process that stopped keeps an export.
	Lease time.Duration
	// Patience is how long one read or store waits for what is out of
	// reach, looking again after Again at first and Slowest at last.
	Patience, Again, Slowest time.Duration
	// GiveUp is how long after it was asked for an export that nobody
	// makes has failed.
	GiveUp time.Duration
}

// DefaultPace is the pace of a deployment.
var DefaultPace = Pace{
	Look: 5 * time.Second, Clear: time.Minute, Lease: time.Minute,
	Patience: 10 * time.Minute, Again: time.Second, Slowest: 15 * time.Second,
	GiveUp: 24 * time.Hour,
}

// giveBackWithin bounds the giving back of an export by a process that
// was told to stop.
const giveBackWithin = 3 * time.Second

// clearBatch is how many objects one call to the store deletes.
const clearBatch = 1000

type service struct {
	rows  Repository
	store blob.Store
	parts []Part
	limit int64
	pace  Pace
}

// NewService makes files of what parts write, in that order, of at most
// limit bytes, and keeps them in store.
func NewService(rows Repository, store blob.Store, parts []Part, limit int64, pace Pace) Service {
	return &service{rows: rows, store: store, parts: parts, limit: limit, pace: pace}
}

func (s *service) Run(ctx context.Context) {
	var both sync.WaitGroup
	both.Go(func() { every(ctx, s.pace.Clear, s.clear) })
	both.Go(func() {
		every(ctx, s.pace.Look, func(ctx context.Context) {
			for ctx.Err() == nil && s.makeNext(ctx) {
			}
		})
	})
	both.Wait()
}

// every runs do at once and then every while, until ctx is done.
func every(ctx context.Context, while time.Duration, do func(context.Context)) {
	tick := time.NewTicker(while)
	defer tick.Stop()
	for {
		do(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// clear ends what has lapsed, and deletes the objects of what ended.
func (s *service) clear(ctx context.Context) {
	if err := s.clearOnce(ctx); err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "the clearing of companies' files stopped and goes on at its next pass", slog.String("error", err.Error()))
	}
}

func (s *service) clearOnce(ctx context.Context) error {
	if err := s.rows.Lapse(ctx, Keep, s.pace.GiveUp); err != nil {
		return err
	}
	for after := ""; ; {
		due, err := s.rows.DueObjects(ctx, after, clearBatch)
		if err != nil || len(due) == 0 {
			return err
		}
		after = due[len(due)-1]
		if err := s.delete(ctx, due); err != nil {
			return err
		}
	}
}
