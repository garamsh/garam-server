package integration_test

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// membersWorld is an org "acme" of two owners-to-be, an administrator
// and a member, with one group and one project each of acme and of
// "other" that the member belongs to.
func membersWorld(t *testing.T) (context.Context, *orgpg.Store, map[string]grn.GRN) {
	t.Helper()
	p := pool(t)
	truncate(t, p)
	ctx := context.Background()
	users, orgs := userpg.New(p), orgpg.New(p)
	ids := map[string]grn.GRN{}
	for _, n := range []string{"owner", "admin", "member"} {
		ids[n] = grn.New(grn.RootOwner, user.ServiceType, n)
		require.NoError(t, users.Create(ctx, user.New(ids[n], n)))
	}
	for _, slug := range []string{"acme", "other"} {
		require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(grn.Org(slug), slug)))
		g := org.NewGroup(grn.New(slug, org.ServiceTypeGroup, "eng"), "eng", grn.Org(slug))
		require.NoError(t, orgs.CreateGroup(ctx, g))
		require.NoError(t, orgs.AddGroupMember(ctx, g.GRN, ids["member"]))
	}
	acme := grn.Org("acme")
	for n, r := range map[string]org.Role{"owner": org.RoleOwner, "admin": org.RoleAdmin, "member": org.RoleMember} {
		require.NoError(t, orgs.AddMember(ctx, org.NewMembership(acme, ids[n], r)))
	}
	require.NoError(t, orgs.AddMember(ctx, org.NewMembership(grn.Org("other"), ids["member"], org.RoleMember)))
	return ctx, orgs, ids
}

func TestRemoveMember_DropsItsGroupsInThatOrgOnly(t *testing.T) {
	ctx, orgs, ids := membersWorld(t)
	require.NoError(t, orgs.RemoveMember(ctx, grn.Org("acme"), ids["member"], ""))

	_, err := orgs.GetMember(ctx, grn.Org("acme"), ids["member"])
	assert.ErrorIs(t, err, org.ErrMemberNotFound)
	in, err := orgs.ListGroupMembers(ctx, grn.New("acme", org.ServiceTypeGroup, "eng"))
	require.NoError(t, err)
	assert.Empty(t, in)
	// Another org's membership and group stand.
	_, err = orgs.GetMember(ctx, grn.Org("other"), ids["member"])
	require.NoError(t, err)
	kept, err := orgs.ListGroupMembers(ctx, grn.New("other", org.ServiceTypeGroup, "eng"))
	require.NoError(t, err)
	assert.Equal(t, []grn.GRN{ids["member"]}, kept)

	assert.ErrorIs(t, orgs.RemoveMember(ctx, grn.Org("acme"), ids["member"], ""), org.ErrMemberNotFound)
}

func TestSetMemberRole_RefusesToDemoteTheLastOwner(t *testing.T) {
	ctx, orgs, ids := membersWorld(t)
	acme := grn.Org("acme")
	_, err := orgs.SetMemberRole(ctx, acme, ids["owner"], org.RoleAdmin, "")
	assert.ErrorIs(t, err, org.ErrLastOwner)
	assert.ErrorIs(t, orgs.RemoveMember(ctx, acme, ids["owner"], ""), org.ErrLastOwner)

	m, err := orgs.SetMemberRole(ctx, acme, ids["admin"], org.RoleOwner, "")
	require.NoError(t, err)
	assert.Equal(t, org.RoleOwner, m.Role)
	_, err = orgs.SetMemberRole(ctx, acme, ids["owner"], org.RoleAdmin, "")
	require.NoError(t, err)

	_, err = orgs.SetMemberRole(ctx, acme, grn.New(grn.RootOwner, user.ServiceType, "nobody"), org.RoleAdmin, "")
	assert.ErrorIs(t, err, org.ErrMemberNotFound)
}

func TestMembers_TwoOwnersLeavingTogetherLeaveOne(t *testing.T) {
	ctx, orgs, ids := membersWorld(t)
	acme := grn.Org("acme")
	_, err := orgs.SetMemberRole(ctx, acme, ids["admin"], org.RoleOwner, "")
	require.NoError(t, err)

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, n := range []string{"owner", "admin"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = orgs.RemoveMember(ctx, acme, ids[n], "")
		}()
	}
	wg.Wait()
	failed := 0
	for _, e := range errs {
		if e != nil {
			assert.ErrorIs(t, e, org.ErrLastOwner)
			failed++
		}
	}
	assert.Equal(t, 1, failed, "exactly one of two racing owners is refused")
	left, err := orgs.ListMembers(ctx, acme)
	require.NoError(t, err)
	owners := 0
	for _, m := range left {
		if m.Role == org.RoleOwner {
			owners++
		}
	}
	assert.Equal(t, 1, owners)
}

func TestTransferOwnership_SwapsRolesAtomically(t *testing.T) {
	ctx, orgs, ids := membersWorld(t)
	acme := grn.Org("acme")
	assert.ErrorIs(t, orgs.TransferOwnership(ctx, acme, ids["admin"], ids["member"]), org.ErrNotOwner)
	assert.ErrorIs(t, orgs.TransferOwnership(ctx, acme, ids["owner"], ids["owner"]), org.ErrAlreadyOwner)
	assert.ErrorIs(t, orgs.TransferOwnership(ctx, acme, ids["owner"], grn.New(grn.RootOwner, user.ServiceType, "nobody")), org.ErrMemberNotFound)

	require.NoError(t, orgs.TransferOwnership(ctx, acme, ids["owner"], ids["admin"]))
	to, err := orgs.GetMember(ctx, acme, ids["admin"])
	require.NoError(t, err)
	from, err := orgs.GetMember(ctx, acme, ids["owner"])
	require.NoError(t, err)
	assert.Equal(t, org.RoleOwner, to.Role)
	assert.Equal(t, org.RoleAdmin, from.Role)
}

// TestMembers_ARoleThatChangedUnderTheCheckIsRefused: the role the
// caller was authorized against is compared with the one the locked row
// holds, so an administrator who read "member" cannot demote or remove
// the owner a promotion has just made (ADR-0241 item 2).
func TestMembers_ARoleThatChangedUnderTheCheckIsRefused(t *testing.T) {
	ctx, orgs, ids := membersWorld(t)
	acme := grn.Org("acme")
	_, err := orgs.SetMemberRole(ctx, acme, ids["member"], org.RoleOwner, org.RoleMember)
	require.NoError(t, err)

	_, err = orgs.SetMemberRole(ctx, acme, ids["member"], org.RoleMember, org.RoleMember)
	assert.ErrorIs(t, err, org.ErrRoleChanged)
	assert.ErrorIs(t, orgs.RemoveMember(ctx, acme, ids["member"], org.RoleMember), org.ErrRoleChanged)
	got, err := orgs.GetMember(ctx, acme, ids["member"])
	require.NoError(t, err)
	assert.Equal(t, org.RoleOwner, got.Role)
}
