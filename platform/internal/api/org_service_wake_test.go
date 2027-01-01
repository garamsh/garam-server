package api

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// dueWakes has one meeting due and counts the looks at its page.
type dueWakes struct {
	document.NodeStore
	looked int
	waits  error
}

func (d *dueWakes) TakeWakes(ctx context.Context, _ int, ready func(context.Context, grn.GRN) error) ([]document.PlannedWake, error) {
	if d.waits = ready(ctx, grn.GRN{}); d.waits != nil {
		return nil, nil
	}
	return []document.PlannedWake{{}}, nil
}

func (d *dueWakes) Node(context.Context, grn.GRN, string) (document.Node, error) {
	d.looked++
	return document.Node{}, errorx.New(errorx.KindNotFound, "no page")
}

type oneSwitch struct {
	orgservice.Store
	on   bool
	fail error
}

func (s oneSwitch) On(context.Context, grn.GRN, string) (bool, error) { return s.on, s.fail }

// A meeting that comes due while Cowork is off calls nobody: its page
// is not looked at, though its wake is taken.
func TestOrgService_AMeetingDueWithCoworkOffCallsNobody(t *testing.T) {
	for _, on := range []bool{true, false} {
		store := &dueWakes{}
		(&Server{cowork: store, services: oneSwitch{on: on}}).wakeMeetings(context.Background())
		assert.Equal(t, on, store.looked == 1, "on=%v", on)
	}
}

// A wake whose switch cannot be read is left for a later sweep.
func TestOrgService_AMeetingsWakeWaitsWhereItsSwitchIsNotRead(t *testing.T) {
	down := errorx.New(errorx.KindUnavailable, "down")
	store := &dueWakes{}
	(&Server{cowork: store, services: oneSwitch{fail: down}}).wakeMeetings(context.Background())
	assert.ErrorIs(t, store.waits, down)
	assert.Zero(t, store.looked)
}
