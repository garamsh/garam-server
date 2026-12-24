package integration_test

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/grn"
)

// registeredBotTeams gives w's organization a group and a project the
// registered bot b and the member w.sender join, and answers their
// GRNs.
func registeredBotTeams(t *testing.T, w registrationWorld, b grn.GRN) (group, project grn.GRN) {
	t.Helper()
	ctx := context.Background()
	group = grn.New(w.org.Identifier, org.ServiceTypeGroup, "reviewers")
	project = grn.New(w.org.Identifier, org.ServiceTypeProject, "launch")
	require.NoError(t, w.orgs.CreateGroup(ctx, org.NewGroup(group, "Reviewers", w.org, string(org.RoleAdmin))))
	require.NoError(t, w.orgs.CreateProject(ctx, org.NewProject(project, "Launch", w.org)))
	for _, m := range []grn.GRN{b, w.sender} {
		require.NoError(t, w.orgs.AddGroupMember(ctx, group, m))
		require.NoError(t, w.orgs.AddProjectMember(ctx, project, m))
	}
	return group, project
}

// TestPolicyOutbox_ARegisteredBotIsFedAsAPrincipalOfItsOrganizationFromItsRequest
// holds ADR-0309 decisions 1 and 2 against the feed, with ADR-0351: a
// registered bot has a state from its request, so the policy service
// decides its owner's questions about it, and that state is an org
// bot's, a member of its organization under the teams and projects it
// joined, so the roles they carry reach it. What it may do as a
// principal is its worker link's, which only an active registration
// holds: an approval marks the link, not the entity. A team reaches
// it, and a project, only beside its owner (ADR-0363 decision 6). A
// start of the feed marks every registration and the links of each.
func TestPolicyOutbox_ARegisteredBotIsFedAsAPrincipalOfItsOrganizationFromItsRequest(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "acme")
	startFeed(t, w.pool)
	orgID := w.org.String()

	b, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	assert.Equal(t, &entityState{
		org:     &orgID,
		parents: []string{"Iam::Org " + orgID, "Iam::OrgMembers " + orgID},
	}, readEntityState(t, w.pool, "Iam::Bot", b.GRN.String()), "a requested bot is an entity of its organization")
	marks := outboxMarks(t, w.pool)
	assert.Contains(t, marks, "Iam::Bot "+b.GRN.String(), "the request marks the bot")
	assert.Contains(t, marks, "Iam::BotLink "+b.GRN.String(), "and its links")

	before := outboxMarks(t, w.pool)
	_, err = w.store.Approve(ctx, b.GRN, b.SoulVersion)
	require.NoError(t, err)
	after := outboxMarks(t, w.pool)
	assert.Greater(t, after["Iam::BotLink "+b.GRN.String()], before["Iam::BotLink "+b.GRN.String()],
		"the approval marks the bot's links")
	assert.Equal(t, before["Iam::Bot "+b.GRN.String()], after["Iam::Bot "+b.GRN.String()],
		"and not the bot, which the approval leaves as it was")
	group, project := registeredBotTeams(t, w, b.GRN)
	assert.Equal(t, &entityState{
		org:     &orgID,
		parents: []string{"Iam::Org " + orgID, "Iam::OrgMembers " + orgID},
	}, readEntityState(t, w.pool, "Iam::Bot", b.GRN.String()),
		"a team and a project its owner is not in give the bot nothing (ADR-0363)")
	require.NoError(t, w.orgs.AddProjectMember(ctx, project, w.owner))
	assert.Equal(t, &entityState{
		org: &orgID,
		parents: []string{
			"Iam::Org " + orgID, "Iam::OrgMembers " + orgID,
			"Iam::Project " + project.String(),
		},
	}, readEntityState(t, w.pool, "Iam::Bot", b.GRN.String()), "beside its owner the project reaches it")
	require.NoError(t, w.orgs.AddGroupMember(ctx, group, w.owner))
	assert.Equal(t, &entityState{
		org: &orgID,
		parents: []string{
			"Iam::Org " + orgID, "Iam::OrgMembers " + orgID,
			"Iam::Project " + project.String(), "Iam::Team " + group.String(),
		},
	}, readEntityState(t, w.pool, "Iam::Bot", b.GRN.String()), "beside its owner the team reaches it")
	assert.NotNil(t, readEntityState(t, w.pool, "Iam::User", w.owner.String()), "the owner stays a principal of their own")

	_, err = w.pool.Exec(ctx, `DELETE FROM policy_outbox`)
	require.NoError(t, err)
	requested, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	startFeed(t, w.pool)
	marks = outboxMarks(t, w.pool)
	for _, g := range []grn.GRN{b.GRN, requested.GRN} {
		assert.Contains(t, marks, "Iam::Bot "+g.String())
		assert.Contains(t, marks, "Iam::BotLink "+g.String())
	}
}

// botLinkState reads policy_bot_link_state, the surface a delivery
// reads a bot's links through.
func botLinkState(t *testing.T, w registrationWorld, bot grn.GRN) (worker bool, owner *string) {
	t.Helper()
	require.NoError(t, w.pool.QueryRow(context.Background(),
		`SELECT worker, owner FROM policy_bot_link_state($1)`, bot.String()).Scan(&worker, &owner))
	return worker, owner
}

// TestPolicyOutbox_ARegisteredBotsLinksFollowItsRegistration holds
// ADR-0351 against the schema: the member who registered a bot holds
// the owner link from the request until they leave, ending included,
// and the bot holds the worker link only while active. A bot no table
// holds reads as neither, which removes both.
func TestPolicyOutbox_ARegisteredBotsLinksFollowItsRegistration(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "acme")
	startFeed(t, w.pool)
	owner := w.owner.String()

	b, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	worker, held := botLinkState(t, w, b.GRN)
	assert.False(t, worker, "a requested bot does no work")
	assert.Equal(t, &owner, held, "its owner holds the owner link from the request")

	_, err = w.store.Approve(ctx, b.GRN, b.SoulVersion)
	require.NoError(t, err)
	worker, held = botLinkState(t, w, b.GRN)
	assert.True(t, worker, "an active bot holds the worker link")
	assert.Equal(t, &owner, held)

	require.NoError(t, w.store.End(ctx, b.GRN))
	worker, held = botLinkState(t, w, b.GRN)
	assert.False(t, worker, "an ended bot does no work")
	assert.Equal(t, &owner, held, "and its owner still reads and ends its record")

	before := outboxMarks(t, w.pool)["Iam::BotLink "+b.GRN.String()]
	require.NoError(t, w.orgs.RemoveMember(ctx, w.org, w.owner, ""))
	assert.Greater(t, outboxMarks(t, w.pool)["Iam::BotLink "+b.GRN.String()], before, "leaving marks the links")
	worker, held = botLinkState(t, w, b.GRN)
	assert.False(t, worker)
	assert.Nil(t, held, "who left holds no owner link")
}

// TestRegistrationStore_EndingTakesTheBotsMembershipsInOneTransaction
// holds ADR-0309 decision 2: ending a registration, and a member's
// leaving, which ends their registrations, remove the bot's group and
// project memberships, so the roles they carry go with it, and the
// bot keeps no worker link (ADR-0351). A person in the same group and project keeps their place, which
// shows the delete is the bot's alone.
func TestRegistrationStore_EndingTakesTheBotsMembershipsInOneTransaction(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "acme")
	startFeed(t, w.pool)

	ended := activeRegistration(t, w, w.owner)
	group, project := registeredBotTeams(t, w, ended.GRN)
	require.ElementsMatch(t, []grn.GRN{ended.GRN, w.sender}, groupMembers(t, w, group))

	require.NoError(t, w.store.End(ctx, ended.GRN))
	assert.Equal(t, []grn.GRN{w.sender}, groupMembers(t, w, group))
	members, err := w.orgs.ListProjectMembers(ctx, project)
	require.NoError(t, err)
	assert.Equal(t, []grn.GRN{w.sender}, members)
	orgID := w.org.String()
	assert.Equal(t, &entityState{
		org:     &orgID,
		parents: []string{"Iam::Org " + orgID, "Iam::OrgMembers " + orgID},
	}, readEntityState(t, w.pool, "Iam::Bot", ended.GRN.String()), "an ended bot is under no team or project")
	assert.Contains(t, outboxMarks(t, w.pool), "Iam::Bot "+ended.GRN.String())
	worker, _ := botLinkState(t, w, ended.GRN)
	assert.False(t, worker, "and holds no worker link, so as a principal it does nothing")

	left := activeRegistration(t, w, w.owner)
	require.NoError(t, w.orgs.AddGroupMember(ctx, group, left.GRN))
	require.ElementsMatch(t, []grn.GRN{left.GRN, w.sender}, groupMembers(t, w, group))
	require.NoError(t, w.orgs.RemoveMember(ctx, w.org, w.owner, ""))
	assert.Equal(t, []grn.GRN{w.sender}, groupMembers(t, w, group), "the owner's leaving takes the bot's memberships")
	assert.Equal(t, readEntityState(t, w.pool, "Iam::Bot", ended.GRN.String()), readEntityState(t, w.pool, "Iam::Bot", left.GRN.String()),
		"and ends it as an end does (ADR-0393 decision 7)")
}

func groupMembers(t *testing.T, w registrationWorld, group grn.GRN) []grn.GRN {
	t.Helper()
	members, err := w.orgs.ListGroupMembers(context.Background(), group)
	require.NoError(t, err)
	return members
}

// TestOrgStore_AGroupOrProjectTakesARegisteredBotOnlyWhileActiveInItsOrganization
// holds ADR-0309 decision 2 at addGroupMember and addProjectMember: a
// registered bot of another organization is refused, by its GRN and,
// for a row whose GRN names this organization while it is registered
// with another, by its registration; and so is a registration that is
// requested or ended. Nothing is stored for either. An active
// bot of the organization is the control: the same calls store it.
func TestOrgStore_AGroupOrProjectTakesARegisteredBotOnlyWhileActiveInItsOrganization(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "acme")
	group := grn.New(w.org.Identifier, org.ServiceTypeGroup, "reviewers")
	project := grn.New(w.org.Identifier, org.ServiceTypeProject, "launch")
	require.NoError(t, w.orgs.CreateGroup(ctx, org.NewGroup(group, "Reviewers", w.org)))
	require.NoError(t, w.orgs.CreateProject(ctx, org.NewProject(project, "Launch", w.org)))
	add := func(member grn.GRN) (groupErr, projectErr error) {
		return w.orgs.AddGroupMember(ctx, group, member), w.orgs.AddProjectMember(ctx, project, member)
	}
	held := func(member grn.GRN) bool {
		inGroup := slices.Contains(groupMembers(t, w, group), member)
		inProject, err := w.orgs.ListProjectMembers(ctx, project)
		require.NoError(t, err)
		require.Equal(t, inGroup, slices.Contains(inProject, member), "the group and the project agree")
		return inGroup
	}

	rival := grnOf("org", "rival")
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(rival, "rival")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(rival, w.owner, org.RoleMember)))
	theirs, err := w.store.Request(ctx, rival, w.owner, offer)
	require.NoError(t, err)
	theirs, err = w.store.Approve(ctx, theirs.GRN, theirs.SoulVersion)
	require.NoError(t, err)
	require.Equal(t, registration.StateActive, theirs.State)
	groupErr, projectErr := add(theirs.GRN)
	assert.ErrorIs(t, groupErr, org.ErrMemberOfAnotherOrg)
	assert.ErrorIs(t, projectErr, org.ErrMemberOfAnotherOrg)

	forged := grn.New(w.org.Identifier, registration.ServiceType, "forged")
	_, err = w.pool.Exec(ctx, `INSERT INTO registered_bots
		(grn, org_grn, owner_grn, name, state, isolation, soul, soul_version, decided_at)
		VALUES ($1, $2, $3, 'Forged', 'active', 'isolated', 'Be brief.', 1, now())`,
		forged.String(), rival.String(), w.owner.String())
	require.NoError(t, err)
	groupErr, projectErr = add(forged)
	assert.ErrorIs(t, groupErr, org.ErrRegistrationNotActive, "registered with another organization")
	assert.ErrorIs(t, projectErr, org.ErrRegistrationNotActive)
	assert.False(t, held(forged))

	requested, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	ended := activeRegistration(t, w, w.owner)
	require.NoError(t, w.store.End(ctx, ended.GRN))
	for _, b := range []registration.Bot{requested, ended} {
		got, err := w.store.Get(ctx, b.GRN)
		require.NoError(t, err)
		require.NotEqual(t, registration.StateActive, got.State)
		groupErr, projectErr := add(b.GRN)
		assert.ErrorIs(t, groupErr, org.ErrRegistrationNotActive, "a registration %s", got.State)
		assert.ErrorIs(t, projectErr, org.ErrRegistrationNotActive, "a registration %s", got.State)
		assert.False(t, held(b.GRN))
	}

	active := activeRegistration(t, w, w.owner)
	groupErr, projectErr = add(active.GRN)
	require.NoError(t, groupErr)
	require.NoError(t, projectErr)
	assert.True(t, held(active.GRN))
	groupErr, projectErr = add(w.sender)
	require.NoError(t, groupErr, "a person is not a registration")
	require.NoError(t, projectErr)
}
