package agentemail

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/grn"
)

// How long what is deleted for its age is kept (ADR-0493): spam since it
// came (ADR-0476 decision 22), and what a send that reached nobody
// said since it ended.
const (
	SpamKeptFor   = 30 * 24 * time.Hour
	UnsentKeptFor = 30 * 24 * time.Hour
)

// expiryBatch bounds what is listed to be deleted at once.
const expiryBatch = 100

// Expired is one thing due to be deleted: an email of spam by its ID, or
// what a send that did not go said, by its key.
type Expired struct {
	Org  grn.GRN
	Of   uuid.UUID
	Spam bool
}

// ErrOrgBusy is a deletion that did not get hold of its organization's
// mailboxes.
var ErrOrgBusy = errors.New("the organization's mailboxes are held")

// Skipped is what a pass leaves out of what is due: what it could not
// delete, and the organizations it did not get hold of.
type Skipped struct {
	Of   []uuid.UUID
	Orgs []grn.GRN
}

// Expiring holds what is deleted for its age.
type Expiring interface {
	// Due is at most most of what is due before the two times, each
	// organization's first before any's second.
	Due(ctx context.Context, spamBefore, unsentBefore time.Time, skip Skipped, most int) ([]Expired, error)
	// Delete deletes one that is still due before the time, and lists its
	// objects to be deleted in the same transaction. One deleted already
	// is no error. It is ErrOrgBusy where the organization is not had in
	// time.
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

// Pass deletes what is due, a batch after another until none is left.
// One that fails keeps no other waiting, and is tried by the next pass.
func (e *Expiry) Pass(ctx context.Context) error {
	now := e.Now()
	spam, unsent := now.Add(-SpamKeptFor), now.Add(-UnsentKeptFor)
	var skip Skipped
	var failed error
	for ctx.Err() == nil {
		due, err := e.Repo.Due(ctx, spam, unsent, skip, expiryBatch)
		if err != nil {
			return errors.Join(failed, err)
		}
		for _, one := range due {
			if slices.Contains(skip.Orgs, one.Org) {
				continue
			}
			before := unsent
			if one.Spam {
				before = spam
			}
			err := e.Repo.Delete(ctx, one, before)
			switch {
			case errors.Is(err, ErrOrgBusy):
				skip.Orgs = append(skip.Orgs, one.Org)
			case err != nil:
				skip.Of = append(skip.Of, one.Of)
			}
			failed = errors.Join(failed, err)
		}
		if len(due) < expiryBatch {
			break
		}
	}
	return errors.Join(failed, e.Clear(ctx))
}
