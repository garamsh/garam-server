package orgexport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"runtime/debug"
	"slices"
	"time"

	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam/lib/errorx"
)

// makeNext makes the next export, and says whether there was one.
func (s *service) makeNext(ctx context.Context) bool {
	t, ok, err := s.rows.Take(ctx, s.pace.Lease)
	if err != nil {
		if ctx.Err() == nil {
			slog.WarnContext(ctx, "no company's file is begun until the next look", slog.String("error", err.Error()))
		}
		return false
	}
	if ok {
		s.make(ctx, t)
	}
	return ok
}

// make makes the file of t and says to its row how that ended.
func (s *service) make(ctx context.Context, t Try) {
	log := slog.With(slog.String("export", t.ID), slog.String("org", t.Org.String()), slog.Int("try", t.Number))
	held, leave := context.WithCancelCause(ctx)
	renewed := make(chan struct{})
	go func() {
		defer close(renewed)
		s.keepHeld(held, t, leave)
	}()
	err := s.write(held, t)
	// What was canceled fails for that, whatever its last call answered.
	if cause := context.Cause(held); err != nil && cause != nil {
		err = cause
	}
	leave(nil)
	<-renewed

	end := func(what string, row func(context.Context) error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), giveBackWithin)
		defer cancel()
		if err := row(ctx); err != nil && !errors.Is(err, ErrEnded) {
			log.WarnContext(ctx, what+" waits for its lease to end", slog.String("error", err.Error()))
		}
	}
	switch {
	case err == nil:
		log.InfoContext(ctx, "a company's file is ready")
	case errors.Is(err, ErrEnded):
		log.InfoContext(ctx, "a company's file is no longer made here")
	case ctx.Err() != nil:
		end("a company's file given back", func(ctx context.Context) error { return s.rows.GiveBack(ctx, t, false) })
	case errors.Is(err, errTooLarge):
		log.ErrorContext(ctx, "a company's file has failed", slog.String("error", err.Error()))
		end("a company's file that failed", func(ctx context.Context) error { return s.rows.Abandon(ctx, t) })
	default:
		log.ErrorContext(ctx, "a try at a company's file has failed", slog.String("error", err.Error()))
		end("a company's file that failed", func(ctx context.Context) error { return s.rows.GiveBack(ctx, t, true) })
	}
}

// keepHeld renews the hold of t until ctx is done, and has the try left
// once it is no longer this process's, or may not be.
func (s *service) keepHeld(ctx context.Context, t Try, leave context.CancelCauseFunc) {
	tick := time.NewTicker(s.pace.Lease / 4)
	defer tick.Stop()
	until := time.Now().Add(s.pace.Lease)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		began := time.Now()
		err := s.rows.Renew(ctx, t, s.pace.Lease)
		switch {
		case err == nil:
			until = began.Add(s.pace.Lease)
		case errors.Is(err, ErrEnded), !time.Now().Before(until):
			leave(ErrEnded)
			return
		}
	}
}

// write writes the file of t and makes it ready. A part that panics on
// what it reads fails the try and not the process.
func (s *service) write(ctx context.Context, t Try) (err error) {
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(ctx, "a part of a company's file panicked", slog.String("stack", string(debug.Stack())))
			err = errorx.New(errorx.KindInternal, fmt.Sprintf("a part panicked: %v", r))
		}
	}()
	m := &making{service: s, try: t}
	sealed := blob.NewUnsizedWriter(ctx, waitingStore{s.store, m}, t.Key, t.ID, t.Number, m.object)
	m.archive = newArchive(sealed, time.Now())
	for _, part := range s.parts {
		if err := part.WriteExport(ctx, t.Org, m); err != nil {
			return err
		}
	}
	if err := m.archive.close(t.Org, time.Now(), m.passed, m.named); err != nil {
		return err
	}
	if err := sealed.Close(); err != nil {
		return err
	}
	return s.pace.waiting(ctx, s.pace.Patience, func(ctx context.Context) error {
		return s.rows.Finish(ctx, t, sealed.Size(), sealed.Pieces(), m.passed, m.named)
	})
}

// making is one try under way, and the Writer its parts write to.
type making struct {
	*service
	try     Try
	archive *archive
	passed  int
	named   []Item
}

var _ Writer = (*making)(nil)

// Read implements Writer.
func (m *making) Read(ctx context.Context, read func(ctx context.Context) error) error {
	return m.pace.waiting(ctx, m.pace.Patience, func(ctx context.Context) error {
		if err := m.rows.Held(ctx, m.try); err != nil {
			return err
		}
		return read(ctx)
	})
}

// waiting runs do again for as long as what it asks is out of reach and
// patience lasts.
func (p Pace) waiting(ctx context.Context, patience time.Duration, do func(ctx context.Context) error) error {
	began := time.Now()
	for again := p.Again; ; again = min(2*again, p.Slowest) {
		err := do(ctx)
		if err == nil || !errorx.IsKind(err, errorx.KindUnavailable) || time.Since(began) >= patience {
			return err
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(again):
		}
	}
}

// Create implements Writer.
func (m *making) Create(name string, packed bool) (io.Writer, error) {
	return m.archive.add(name, packed)
}

// LeaveOutOlder implements Writer.
func (m *making) LeaveOutOlder(n int) { m.archive.olderEmails += n }

// Pass implements Writer.
func (m *making) Pass(item Item) {
	// A thing of which more than one part does not open counts once.
	if slices.Contains(m.named, item) {
		return
	}
	m.passed++
	if len(m.named) < MaxPassed {
		m.named = append(m.named, item)
	}
}

// object names where the piece number goes.
func (m *making) object(ctx context.Context, number int) (object string, err error) {
	if int64(number)*blob.UnsizedPieceSize >= m.room.File {
		return "", errTooLarge
	}
	err = m.pace.waiting(ctx, m.pace.Patience, func(ctx context.Context) (err error) {
		// The store is waited for too, and answers its last call after.
		object, err = m.rows.NamePiece(ctx, m.try, number, m.pace.Patience+2*blob.CallLimit)
		return err
	})
	return object, err
}

// waitingStore is a store whose Put waits while it is out of reach.
type waitingStore struct {
	blob.Store
	of *making
}

// Put implements blob.Store.
func (s waitingStore) Put(ctx context.Context, name string, data []byte) error {
	return s.of.pace.waiting(ctx, s.of.pace.Patience, func(ctx context.Context) error { return s.Store.Put(ctx, name, data) })
}
