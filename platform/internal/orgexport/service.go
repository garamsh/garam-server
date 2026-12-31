package orgexport

import (
	"context"
	"errors"
	"iter"
	"log/slog"
	"sync"
	"time"

	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Service makes the files of companies' data and gives them to the
// owners who asked. Who a caller is, is asked before.
type Service interface {
	// Prepare asks for a file of org for by, as [Repository.Prepare]
	// says.
	Prepare(ctx context.Context, org, by grn.GRN) (Export, error)
	// List, Get, Passed, Cancel and Delete are the [Repository]'s.
	List(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]Export, error)
	Get(ctx context.Context, org grn.GRN, id string) (Export, error)
	Passed(ctx context.Context, org grn.GRN, id string, f listfilter.Filter) ([]Item, error)
	Cancel(ctx context.Context, org grn.GRN, id string) error
	Delete(ctx context.Context, org grn.GRN, id string) error
	// Download answers the size of the file id and its bytes, a piece at
	// a time, to by, who asked for it. It is recorded and told before
	// the first piece is answered. Before each piece live is asked, and
	// whether the file is there and by an active owner: what one of them
	// refuses ends the pieces with an error.
	Download(ctx context.Context, org, by grn.GRN, id string, live func(ctx context.Context) error) (int64, iter.Seq2[[]byte, error], error)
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

// downloadPatience is how long a download waits for what is out of reach
// before it is cut.
const downloadPatience = 30 * time.Second

// giveBackWithin bounds the giving back of an export by a process that
// was told to stop.
const giveBackWithin = 3 * time.Second

// clearBatch is how many objects one call to the store deletes.
const clearBatch = 1000

// Room is how much the files hold.
type Room struct {
	// File is the most bytes of one, and Together of all that are kept
	// and being prepared.
	File, Together int64
	// Kept answers the bytes an organization keeps, which a file of it is
	// taken to hold until it is made.
	Kept func(ctx context.Context, org grn.GRN) (int64, error)
}

type service struct {
	rows  Repository
	store blob.Store
	parts []Part
	room  Room
	pace  Pace
}

// NewService makes files of what parts write, in that order, and keeps
// them in store.
func NewService(rows Repository, store blob.Store, parts []Part, room Room, pace Pace) Service {
	return &service{rows: rows, store: store, parts: parts, room: room, pace: pace}
}

func (s *service) Prepare(ctx context.Context, org, by grn.GRN) (Export, error) {
	kept, err := s.room.Kept(ctx, org)
	if err != nil {
		return Export{}, err
	}
	return s.rows.Prepare(ctx, org, by, kept, s.room.Together)
}

func (s *service) List(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]Export, error) {
	return s.rows.List(ctx, org, f)
}

func (s *service) Get(ctx context.Context, org grn.GRN, id string) (Export, error) {
	return s.rows.Get(ctx, org, id)
}

func (s *service) Passed(ctx context.Context, org grn.GRN, id string, f listfilter.Filter) ([]Item, error) {
	if _, err := s.rows.Get(ctx, org, id); err != nil {
		return nil, err
	}
	return s.rows.Passed(ctx, org, id, f)
}

func (s *service) Cancel(ctx context.Context, org grn.GRN, id string) error {
	return s.rows.Cancel(ctx, org, id)
}

func (s *service) Delete(ctx context.Context, org grn.GRN, id string) error {
	return s.rows.Delete(ctx, org, id)
}

func (s *service) Download(ctx context.Context, org, by grn.GRN, id string, live func(ctx context.Context) error) (int64, iter.Seq2[[]byte, error], error) {
	f, err := s.rows.File(ctx, org, id)
	if err != nil {
		return 0, nil, err
	}
	if f.AskedBy != by {
		return 0, nil, ErrNotAsker
	}
	return f.Size, func(yield func([]byte, error) bool) {
		for number := range f.Objects {
			piece, err := s.piece(ctx, org, f, number, live)
			if number == 0 {
				if err == nil {
					err = s.rows.Downloaded(ctx, org, by, id)
				}
				if errors.Is(err, ErrEnded) {
					err = ErrState
				}
			}
			if err != nil {
				yield(nil, err)
				return
			}
			if !yield(piece, nil) {
				return
			}
		}
	}, nil
}

// piece answers the piece number of f where it may still be read once it
// is at hand.
func (s *service) piece(ctx context.Context, org grn.GRN, f File, number int, live func(ctx context.Context) error) ([]byte, error) {
	var sealed []byte
	if err := s.pace.waiting(ctx, downloadPatience, func(ctx context.Context) (err error) {
		sealed, err = s.store.Get(ctx, f.Objects[number])
		return err
	}); errors.Is(err, blob.ErrNotFound) {
		// The pieces of a file that ended go before its download knows.
		if ended := s.rows.Readable(ctx, org, f); ended != nil {
			return nil, ended
		}
		return nil, errorx.Wrap(err, "read a piece of a company's file", errorx.KindDataLoss)
	} else if err != nil {
		return nil, err
	}
	plain, err := f.Piece(number).Open(f.Key, sealed)
	if err != nil {
		return nil, err
	}
	return plain, s.pace.waiting(ctx, downloadPatience, func(ctx context.Context) error {
		if err := live(ctx); err != nil {
			return err
		}
		return s.rows.Readable(ctx, org, f)
	})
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
