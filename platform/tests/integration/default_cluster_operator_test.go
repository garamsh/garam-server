package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/errorx"
)

// TestDefaultClusterOperator_ReadsTheRecordedOperatorAndPagesTheDefaultInstances
// holds ADR-0246 decision 3 at the store: no operator is registered
// until one is recorded, a record replaces the earlier one, an operator
// that does not exist cannot be recorded, the list is in GRN order
// after a cursor and holds the default instances alone, and the
// operator's record goes with the operator.
func TestDefaultClusterOperator_ReadsTheRecordedOperatorAndPagesTheDefaultInstances(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := apppg.New(p)
	for _, name := range []string{"acme", "globex", "initech"} {
		require.NoError(t, orgpg.New(p).WithDefaultCluster(true).CreateOrg(ctx, org.NewOrganization(orgRootGRN(name), name)))
	}
	// hooli is written with the default cluster off, so it holds none.
	connectorInstallation(t, p, "hooli")

	_, err := s.DefaultClusterOperator(ctx)
	assert.ErrorIs(t, err, app.ErrNotDefaultClusterOperator, "none is registered")

	missing := scopedGRN("acme", operator.ServiceType, "absent")
	err = s.SetDefaultClusterOperator(ctx, missing)
	assert.True(t, errorx.IsKind(err, errorx.KindNotFound), "an operator that does not exist: %v", err)

	first, second := scopedGRN("acme", operator.ServiceType, "first"), scopedGRN("acme", operator.ServiceType, "second")
	for _, g := range []string{first.String(), second.String()} {
		_, err = p.Exec(ctx, `INSERT INTO operators (grn, org_grn, registered_by, created_at, name)
			VALUES ($1, $2, $3, now(), 'op')`, g, orgRootGRN("acme").String(), scopedGRN("acme", "user", "ada").String())
		require.NoError(t, err)
	}
	require.NoError(t, s.SetDefaultClusterOperator(ctx, first))
	require.NoError(t, s.SetDefaultClusterOperator(ctx, second))
	got, err := s.DefaultClusterOperator(ctx)
	require.NoError(t, err)
	assert.Equal(t, second, got, "the later record replaces the earlier")

	all, err := s.ListDefaultInstances(ctx, "", 100)
	require.NoError(t, err)
	require.Len(t, all, 3, "one default instance of each organization written with it on, and no connector instance")
	for i, inst := range all {
		is, err := s.IsDefaultInstance(ctx, inst.GRN)
		require.NoError(t, err)
		assert.True(t, is)
		if i > 0 {
			assert.Less(t, all[i-1].GRN.String(), inst.GRN.String(), "in GRN order")
		}
	}
	page, err := s.ListDefaultInstances(ctx, all[0].GRN.String(), 1)
	require.NoError(t, err)
	require.Len(t, page, 1)
	assert.Equal(t, all[1].GRN, page[0].GRN, "after the cursor")

	own := instancesOf(t, p, connectorInstallation(t, p, "pied-piper"), 1)[0]
	is, err := s.IsDefaultInstance(ctx, own)
	require.NoError(t, err)
	assert.False(t, is, "an instance of an organization's own installation")

	_, err = p.Exec(ctx, `DELETE FROM operators WHERE grn = $1`, second.String())
	require.NoError(t, err)
	_, err = s.DefaultClusterOperator(ctx)
	assert.ErrorIs(t, err, app.ErrNotDefaultClusterOperator, "the record goes with the operator")
}
