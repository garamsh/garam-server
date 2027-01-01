package agentemail

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/grn"
)

// How long what is deleted for its age is kept (ADR-0493): spam since it
// came (ADR-0476 decision 22), and what a send that did not go said
// since it ended.
const (
	SpamKeptFor   = 30 * 24 * time.Hour
	UnsentKeptFor = 30 * 24 * time.Hour
)

// expiryBatch bounds what one pass deletes.
const expiryBatch = 100

// Expired is one thing due to be deleted: an email of spam by its ID, or
// what a send that did not go said, by its key.
type Expired struct {
	Org  grn.GRN
	Of   uuid.UUID
	Spam bool
}

// Expiring holds what is deleted for its age.
type Expiring interface {
	// Due is at most most of what is due before the two times, each
	// organization's first before any's second.
	Due(ctx context.Context, spamBefore, unsentBefore time.Time, most int) ([]Expired, error)
	// Delete deletes one that is still due before the time, and lists its
	// objects to be deleted in the same transaction. One deleted already
	// is no error.
	Delete(ctx context.Context, one Expired, before time.Time) error
}

// Expiry deletes what email is due for its age.
type Expiry struct {
	Repo Expiring
	// Clear deletes from the store the objects that are listed.
	Clear func(context.Context) error
	Now   func() time.Time
}

// Sweep does what is due every so often until ctx ends.
func (e *Expiry) Sweep(ctx context.Context, every time.Duration, warn func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := e.Pass(ctx); err != nil && ctx.Err() == nil {
			warn(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Pass deletes one batch of what is due. One that fails keeps no other
// waiting.
func (e *Expiry) Pass(ctx context.Context) error {
	now := e.Now()
	spam, unsent := now.Add(-SpamKeptFor), now.Add(-UnsentKeptFor)
	due, err := e.Repo.Due(ctx, spam, unsent, expiryBatch)
	if err != nil {
		return err
	}
	var failed error
	for _, one := range due {
		before := unsent
		if one.Spam {
			before = spam
		}
		failed = errors.Join(failed, e.Repo.Delete(ctx, one, before))
	}
	return errors.Join(failed, e.Clear(ctx))
}
