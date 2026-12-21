package integration_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/audit"
	auditpg "github.com/garamsh/garam-server/platform/internal/audit/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
)

func TestSuspendMember_KeepsTheRowAndRoleAndResumeGivesItBack(t *testing.T) {
	ctx, orgs, ids := membersWorld(t)
	acme := grn.Org("acme")

	m, err := orgs.SuspendMember(ctx, acme, ids["member"], org.RoleMember)
	require.NoError(t, err)
	require.NotNil(t, m.SuspendedAt)
	assert.Equal(t, org.RoleMember, m.Role, "the role stays beside the suspension")
	first := *m.SuspendedAt

	again, err := orgs.SuspendMember(ctx, acme, ids["member"], org.RoleMember)
	require.NoError(t, err)
	assert.True(t, first.Equal(*again.SuspendedAt), "suspending twice keeps the first time")

	in, err := orgs.ListGroupMembers(ctx, grn.New("acme", org.ServiceTypeGroup, "eng"))
	require.NoError(t, err)
	assert.Equal(t, []grn.GRN{ids["member"]}, in, "the teams stand")

	back, err := orgs.ResumeMember(ctx, acme, ids["member"], org.RoleMember)
	require.NoError(t, err)
	assert.Nil(t, back.SuspendedAt)
	assert.Equal(t, org.RoleMember, back.Role)

	_, err = orgs.SuspendMember(ctx, acme, grn.New(grn.RootOwner, "user", "nobody"), org.RoleMember)
	assert.ErrorIs(t, err, org.ErrMemberNotFound)

	got, err := auditpg.NewEventStore(connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)).ListChanges(ctx, acme, listfilter.Filter{})
	require.NoError(t, err)
	var kinds []audit.Change
	for _, e := range got {
		if e.Subject == ids["member"] {
			kinds = append(kinds, e.Change)
		}
	}
	assert.Equal(t, []audit.Change{audit.ChangeMemberResumed, audit.ChangeMemberSuspended, audit.ChangeMemberAdded},
		kinds, "suspending twice records once; each change keeps the role")
	assert.Equal(t, "member", got[0].RoleBefore)
	assert.Equal(t, "member", got[0].RoleAfter)
}

func TestSuspendMember_ASuspendedOwnerIsNotTheOneLeft(t *testing.T) {
	ctx, orgs, ids := membersWorld(t)
	acme := grn.Org("acme")

	_, err := orgs.SuspendMember(ctx, acme, ids["owner"], org.RoleOwner)
	assert.ErrorIs(t, err, org.ErrLastOwner, "the last owner is not suspended")

	_, err = orgs.SetMemberRole(ctx, acme, ids["admin"], org.RoleOwner, "")
	require.NoError(t, err)
	_, err = orgs.SuspendMember(ctx, acme, ids["admin"], org.RoleOwner)
	require.NoError(t, err)

	_, err = orgs.SetMemberRole(ctx, acme, ids["owner"], org.RoleAdmin, "")
	assert.ErrorIs(t, err, org.ErrLastOwner, "a suspended owner does not count when demoting")
	assert.ErrorIs(t, orgs.RemoveMember(ctx, acme, ids["owner"], ""), org.ErrLastOwner, "nor when removing")
	_, err = orgs.SuspendMember(ctx, acme, ids["owner"], org.RoleOwner)
	assert.ErrorIs(t, err, org.ErrLastOwner, "nor when suspending")
	_, err = orgs.SuspendMember(ctx, acme, ids["member"], org.RoleMember)
	require.NoError(t, err)
	assert.ErrorIs(t, orgs.TransferOwnership(ctx, acme, ids["owner"], ids["member"]), org.ErrLastOwner,
		"ownership goes to nobody suspended")

	_, err = orgs.ResumeMember(ctx, acme, ids["admin"], org.RoleOwner)
	require.NoError(t, err)
	_, err = orgs.SetMemberRole(ctx, acme, ids["owner"], org.RoleAdmin, "")
	require.NoError(t, err)
}

func TestListMembers_NamesWhoInvitedAMember(t *testing.T) {
	ctx, orgs, ids := membersWorld(t)
	other := grn.Org("other")
	invitee := ids["admin"]
	inv := org.NewInvitation("tok-suspension-1", other, org.RoleMember, ids["member"], time.Now().Add(time.Hour))
	require.NoError(t, orgs.CreateInvitation(ctx, inv))
	_, err := orgs.AcceptInvitation(ctx, inv.Token, invitee)
	require.NoError(t, err)

	list, err := orgs.ListMembers(ctx, other)
	require.NoError(t, err)
	by := map[grn.GRN]*grn.GRN{}
	for _, m := range list {
		by[m.User] = m.InvitedBy
	}
	require.NotNil(t, by[invitee])
	assert.Equal(t, ids["member"], *by[invitee])
	assert.Nil(t, by[ids["member"]], "a member who was not invited names nobody")
}

func roleLinkOf(t *testing.T, w registrationWorld, user grn.GRN) []string {
	t.Helper()
	rows, err := w.pool.Query(context.Background(),
		`SELECT role FROM policy_role_link_state($1)`, w.org.String()+" "+user.String())
	require.NoError(t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var r string
		require.NoError(t, rows.Scan(&r))
		out = append(out, r)
	}
	require.NoError(t, rows.Err())
	return out
}

// TestPolicyOutbox_SuspendingAMemberCutsEveryPathToAuthority holds
// ADR-0366: the member's role link, their place under the org's members
// and their teams and projects stop, and so does the authority of a
// bot they registered (reg-), whose delegation is cut; each raises its
// marks, and resuming brings them all back.
func TestPolicyOutbox_SuspendingAMemberCutsEveryPathToAuthority(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "acme")
	startFeed(t, w.pool)
	orgID := w.org.String()
	owner := w.owner.String()

	b, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	_, err = w.store.Approve(ctx, b.GRN, b.SoulVersion)
	require.NoError(t, err)
	group, project := registeredBotTeams(t, w, b.GRN)
	require.NoError(t, w.orgs.AddGroupMember(ctx, group, w.owner))
	require.NoError(t, w.orgs.AddProjectMember(ctx, project, w.owner))

	worker, held := botLinkState(t, w, b.GRN)
	require.True(t, worker)
	require.Equal(t, &owner, held)
	require.Equal(t, []string{"member"}, roleLinkOf(t, w, w.owner))
	ownerParents := readEntityState(t, w.pool, "Iam::User", owner).parents
	require.Contains(t, ownerParents, "Iam::OrgMembers "+orgID)

	before := outboxMarks(t, w.pool)
	_, err = w.orgs.SuspendMember(ctx, w.org, w.owner, org.RoleMember)
	require.NoError(t, err)

	assert.Empty(t, roleLinkOf(t, w, w.owner), "the role link goes")
	userState := readEntityState(t, w.pool, "Iam::User", owner)
	require.NotNil(t, userState)
	assert.NotContains(t, userState.parents, "Iam::OrgMembers "+orgID)
	assert.NotContains(t, userState.parents, "Iam::Team "+group.String())
	assert.NotContains(t, userState.parents, "Iam::Project "+project.String())

	worker, held = botLinkState(t, w, b.GRN)
	assert.False(t, worker, "the reg- bot of a suspended member does no work")
	assert.Nil(t, held, "and its owner link is cut with the delegation")
	botState := readEntityState(t, w.pool, "Iam::Bot", b.GRN.String())
	require.NotNil(t, botState)
	assert.NotContains(t, botState.parents, "Iam::OrgMembers "+orgID)
	assert.NotContains(t, botState.parents, "Iam::Team "+group.String())
	assert.NotContains(t, botState.parents, "Iam::Project "+project.String())

	after := outboxMarks(t, w.pool)
	for _, key := range []string{
		"Iam::RoleLink " + orgID + " " + owner, "Iam::User " + owner,
		"Iam::Bot " + b.GRN.String(), "Iam::BotLink " + b.GRN.String(),
	} {
		assert.Greater(t, after[key], before[key], "the suspension marks %s", key)
	}

	// Another member in the same teams keeps their place.
	other := readEntityState(t, w.pool, "Iam::User", w.sender.String())
	require.NotNil(t, other)
	assert.Contains(t, other.parents, "Iam::OrgMembers "+orgID)

	_, err = w.orgs.ResumeMember(ctx, w.org, w.owner, org.RoleMember)
	require.NoError(t, err)
	assert.Equal(t, []string{"member"}, roleLinkOf(t, w, w.owner))
	assert.Equal(t, ownerParents, readEntityState(t, w.pool, "Iam::User", owner).parents)
	worker, held = botLinkState(t, w, b.GRN)
	assert.True(t, worker, "resuming gives the bot its work back")
	assert.Equal(t, &owner, held)
	assert.Greater(t, outboxMarks(t, w.pool)["Iam::BotLink "+b.GRN.String()], after["Iam::BotLink "+b.GRN.String()])
}
