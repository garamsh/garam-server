package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// clusterFake holds the default instances and the registered operator.
type clusterFake struct {
	app.CredentialStore
	registered grn.GRN
	defaults   []*app.Instance
	other      grn.GRN
	issued     []grn.GRN
}

func (f *clusterFake) DefaultClusterOperator(context.Context) (grn.GRN, error) {
	if f.registered == (grn.GRN{}) {
		return grn.GRN{}, app.ErrNotDefaultClusterOperator
	}
	return f.registered, nil
}
func (*clusterFake) SetDefaultClusterOperator(context.Context, grn.GRN) error { return nil }
func (f *clusterFake) ListDefaultInstances(_ context.Context, cursor string, limit int) ([]*app.Instance, error) {
	var out []*app.Instance
	for _, i := range f.defaults {
		if i.GRN.String() > cursor && len(out) < limit {
			out = append(out, i)
		}
	}
	return out, nil
}
func (f *clusterFake) GetInstance(_ context.Context, g grn.GRN) (*app.Instance, error) {
	for _, i := range f.defaults {
		if i.GRN == g {
			return i, nil
		}
	}
	return nil, app.ErrInstanceNotFound
}
func (f *clusterFake) IsDefaultInstance(_ context.Context, g grn.GRN) (bool, error) {
	return g != f.other, nil
}
func (f *clusterFake) IssueRegistrationToken(_ context.Context, g grn.GRN, _ string, ttl time.Duration) (time.Time, error) {
	f.issued = append(f.issued, g)
	return time.Now().Add(ttl), nil
}

// TestDefaultCluster_PagesForTheRegisteredOperatorAndNoOther holds the
// service's own rules: pages follow the cursor and name the next one
// only while more remain, the limit is bounded, and a caller that is
// not the registered operator reads nothing and obtains no token.
func TestDefaultCluster_PagesForTheRegisteredOperatorAndNoOther(t *testing.T) {
	ctx := context.Background()
	op := grn.New("platform", "operator", "serve")
	f := &clusterFake{registered: op, other: grn.New("acme", app.InstanceType, "00000000000000ff")}
	for _, id := range []string{"0000000000000001", "0000000000000002", "0000000000000003"} {
		g := grn.New("acme", app.InstanceType, id)
		f.defaults = append(f.defaults, &app.Instance{GRN: g, Organization: grn.Org("acme")})
	}
	svc := app.NewDefaultCluster(f, f)

	page, next, err := svc.Instances(ctx, op, "", 2)
	require.NoError(t, err)
	assert.Len(t, page, 2)
	assert.Equal(t, page[1].GRN.String(), next)
	page, next, err = svc.Instances(ctx, op, next, 2)
	require.NoError(t, err)
	assert.Len(t, page, 1)
	assert.Empty(t, next, "the last page names none")
	page, next, err = svc.Instances(ctx, op, "", 3)
	require.NoError(t, err)
	assert.Len(t, page, 3)
	assert.Empty(t, next, "a page that holds the rest names none")
	for _, bad := range []int{0, app.MaxDefaultInstancePage + 1} {
		_, _, err = svc.Instances(ctx, op, "", bad)
		assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "limit %d", bad)
	}

	i, token, _, err := svc.Registration(ctx, op, f.defaults[0].GRN)
	require.NoError(t, err)
	assert.Equal(t, f.defaults[0].GRN, i.GRN)
	assert.NotEmpty(t, token)
	_, _, _, err = svc.Registration(ctx, op, f.other)
	assert.ErrorIs(t, err, app.ErrNotDefaultInstance)

	stranger := grn.New("acme", "operator", "own")
	_, _, err = svc.Instances(ctx, stranger, "", 10)
	assert.ErrorIs(t, err, app.ErrNotDefaultClusterOperator)
	_, _, _, err = svc.Registration(ctx, stranger, f.defaults[0].GRN)
	assert.ErrorIs(t, err, app.ErrNotDefaultClusterOperator)
	_, _, _, err = svc.Registration(ctx, stranger, f.other)
	assert.ErrorIs(t, err, app.ErrNotDefaultInstance, "the instance is resolved before the caller is refused")
	assert.Len(t, f.issued, 1, "only the registered operator's request issued a token")
	_, _, err = app.NewDefaultCluster(&clusterFake{}, f).Instances(ctx, op, "", 10)
	assert.ErrorIs(t, err, app.ErrNotDefaultClusterOperator, "none registered")
}
