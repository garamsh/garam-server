package agentemail_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// heldOf is a store of held emails that fails every one of the
// organization it names.
type heldOf struct {
	due   []agentemail.HeldEmail
	fails grn.GRN
	with  error
	tried map[grn.GRN]int
}

func (*heldOf) Drop(context.Context) error { return nil }

func (h *heldOf) Due(_ context.Context, _ agentemail.Skipped, _ int) ([]agentemail.HeldEmail, error) {
	return h.due, nil
}

func (h *heldOf) Release(_ context.Context, one agentemail.HeldEmail) error {
	h.tried[one.Org]++
	if one.Org == h.fails {
		return h.with
	}
	return nil
}

func TestHeld_LeavesAnOrganizationThatIsNotHadForThePass(t *testing.T) {
	closed, open := grn.Org("closed"), grn.Org("open")
	var due []agentemail.HeldEmail
	for range 3 {
		due = append(due, agentemail.HeldEmail{Org: closed, ID: uuid.New()}, agentemail.HeldEmail{Org: open, ID: uuid.New()})
	}
	for name, c := range map[string]struct {
		with  error
		tried int
	}{
		"its mailboxes are held": {with: agentemail.ErrOrgBusy, tried: 1},
		"its keys are not had":   {with: errorx.New(errorx.KindUnavailable, "no key"), tried: 1},
		"one email does not go":  {with: errorx.New(errorx.KindDataLoss, "does not open"), tried: 3},
	} {
		t.Run(name, func(t *testing.T) {
			repo := &heldOf{due: due, fails: closed, with: c.with, tried: map[grn.GRN]int{}}
			held := &agentemail.Held{Repo: repo, Clear: func(context.Context) error { return nil }}

			require.Error(t, held.Pass(t.Context()))

			assert.Equal(t, c.tried, repo.tried[closed])
			assert.Equal(t, 3, repo.tried[open])
		})
	}
}
