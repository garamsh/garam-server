package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/operator"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// TestOperatorIdentifier_IsUsedOnce holds that an identifier an
// operator has been registered under registers no other (ADR-0397),
// alone or in a pair, that the refusal is the one a live operator's
// identifier gets, and that a refused pair records neither.
func TestOperatorIdentifier_IsUsedOnce(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	require.NoError(t, orgpg.New(p).CreateOrg(ctx, org.NewOrganization(orgRootGRN("acme"), "acme")))
	store := operatorpg.New(p)
	record := func(id string, manager *grn.GRN) *operator.Operator {
		o, err := operator.New(orgRootGRN("acme"), id, scopedGRN("acme", "user", "ada"), operator.DetailsPatch{})
		require.NoError(t, err)
		o.Manager = manager
		return o
	}

	_, err := store.Register(ctx, record("once", nil))
	require.NoError(t, err)
	_, live := store.Register(ctx, record("once", nil))
	require.ErrorIs(t, live, operator.ErrOperatorAlreadyRegistered)

	require.NoError(t, store.Delete(ctx, record("once", nil).GRN))
	_, err = store.Register(ctx, record("once", nil))
	assert.Equal(t, live, err)

	manager := record("manager", nil)
	_, err = store.RegisterPair(ctx, manager, record("once", &manager.GRN))
	assert.ErrorIs(t, err, operator.ErrOperatorAlreadyRegistered)
	once := record("once", nil)
	_, err = store.RegisterPair(ctx, once, record("control", &once.GRN))
	assert.ErrorIs(t, err, operator.ErrOperatorAlreadyRegistered)
	for _, id := range []string{"manager", "control"} {
		_, err = store.Register(ctx, record(id, nil))
		assert.NoError(t, err, "%s: a refused pair takes no identifier", id)
	}
}

// TestOperatorIdentifier_OutlivesItsOrganization holds that an
// organization's deletion gives no identifier back, so one of the same
// name registers none its predecessor did.
func TestOperatorIdentifier_OutlivesItsOrganization(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	orgs, store := orgpg.New(p), operatorpg.New(p)
	g := scopedGRN("acme", operator.ServiceType, "once")
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(orgRootGRN("acme"), "acme")))
	registerOperator(t, p, g)
	execSQL(t, p, `DELETE FROM orgs WHERE grn = $1`, orgRootGRN("acme").String())
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(orgRootGRN("acme"), "acme")))

	o, err := operator.New(orgRootGRN("acme"), "once", scopedGRN("acme", "user", "ada"), operator.DetailsPatch{})
	require.NoError(t, err)
	_, err = store.Register(ctx, o)
	assert.ErrorIs(t, err, operator.ErrOperatorAlreadyRegistered)
}
