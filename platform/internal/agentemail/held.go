package agentemail

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// heldBatch bounds how many held emails are listed at once.
const heldBatch = 100

// HeldEmail is one email that came while its domain was stopped, whose
// domain has gone on.
type HeldEmail struct {
	Org, Bot grn.GRN
	ID       uuid.UUID
}

// Holding is the store of held emails.
type Holding interface {
	// Drop deletes the held emails whose connection ended.
	Drop(ctx context.Context) error
	// Due is at most most of the held emails whose domain has gone on,
	// the first received first, without those of skip.
	Due(ctx context.Context, skip Skipped, most int) ([]HeldEmail, error)
	// Release puts one that is still due into its thread and its
	// Inboxes. One released or deleted already is no error. It is
	// ErrOrgBusy where the organization is not had in time.
	Release(ctx context.Context, one HeldEmail) error
}

// Held releases what was held once its domain goes on, and deletes it
// where the connection ended (garam ADR-0482 decision 3).
type Held struct {
	Repo Holding
	// Clear deletes from the store the objects that are listed.
	Clear func(context.Context) error
}

// Sweep does what is due every so often until ctx ends.
func (h *Held) Sweep(ctx context.Context, every time.Duration, warn func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := h.Pass(ctx); err != nil && ctx.Err() == nil {
			warn(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Pass deletes before it releases, and releases a batch after another
// until none is left. One that fails keeps no other waiting, and is tried
// by the next pass. An organization that is not had in time, or whose
// keys are not reached, is left for that pass with all it holds.
func (h *Held) Pass(ctx context.Context) error {
	failed := h.Repo.Drop(ctx)
	var skip Skipped
	for ctx.Err() == nil {
		due, err := h.Repo.Due(ctx, skip, heldBatch)
		if err != nil {
			return errors.Join(failed, err)
		}
		for _, one := range due {
			if slices.Contains(skip.Orgs, one.Org) {
				continue
			}
			err := h.Repo.Release(ctx, one)
			switch {
			case errors.Is(err, ErrOrgBusy), errorx.IsKind(err, errorx.KindUnavailable):
				skip.Orgs = append(skip.Orgs, one.Org)
			case err != nil:
				skip.Of = append(skip.Of, one.ID)
			}
			failed = errors.Join(failed, err)
		}
		if len(due) < heldBatch {
			break
		}
	}
	return errors.Join(failed, h.Clear(ctx))
}
