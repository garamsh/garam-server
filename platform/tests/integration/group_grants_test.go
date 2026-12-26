package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
)

const (
	grantOwner = "grn:acme/iam/user/owen"
	grantBot   = "grn:acme/iam/bot/reg-helper"
)

// teamLinkState reads what a delivery writes for a team's grant: the
// role, or "" where the pair holds none.
func teamLinkState(t *testing.T, p *pgxpool.Pool, team, resource string) string {
	t.Helper()
	var role string
	err := p.QueryRow(context.Background(),
		`SELECT coalesce((SELECT role FROM policy_team_link_state($1)), '')`, team+" "+resource).Scan(&role)
	require.NoError(t, err)
	return role
}

func grantOf(t *testing.T, team, resource string, role org.Role) *org.GroupGrant {
	t.Helper()
	return &org.GroupGrant{
		Group: mustGRN(t, team), Resource: mustGRN(t, resource), Role: role,
		GrantedBy: mustGRN(t, outboxUser), GrantedAt: time.Now().UTC(),
	}
}

// TestGroupGrants_EachWriteMarksTheGrantAndTheStateFollows gives a team
// a role on its organization and on its project, changes it and takes
// it away, and deletes the project: each marks the grant, and what a
// delivery reads is the role the table then holds (ADR-0363).
func TestGroupGrants_EachWriteMarksTheGrantAndTheStateFollows(t *testing.T) {
	p := pool(t)
	seedWithFeedOn(t, p)
	s := orgpg.New(p)
	ctx := t.Context()
	mark := "Iam::TeamLink " + outboxTeam + " " + outboxOrg

	require.NoError(t, s.PutGroupGrant(ctx, grantOf(t, outboxTeam, outboxOrg, org.RoleAdmin)))
	assert.Equal(t, []string{mark}, markKeys(outboxMarks(t, p)))
	assert.Equal(t, "admin", teamLinkState(t, p, outboxTeam, outboxOrg))

	require.NoError(t, s.PutGroupGrant(ctx, grantOf(t, outboxTeam, outboxOrg, org.RoleMember)))
	assert.Equal(t, "member", teamLinkState(t, p, outboxTeam, outboxOrg), "a second put replaces the role")

	require.NoError(t, s.PutGroupGrant(ctx, grantOf(t, outboxTeam, outboxProject, org.RoleAdmin)))
	grants, err := s.ListGroupGrants(ctx, mustGRN(t, outboxTeam))
	require.NoError(t, err)
	require.Len(t, grants, 2)
	assert.Equal(t, "acme", grants[1].ResourceName)
	assert.Equal(t, "web", grants[0].ResourceName)

	execSQL(t, p, `DELETE FROM policy_outbox`)
	execSQL(t, p, `DELETE FROM projects WHERE grn = $1`, outboxProject)
	assert.Contains(t, markKeys(outboxMarks(t, p)), "Iam::TeamLink "+outboxTeam+" "+outboxProject,
		"deleting the project takes its grant and marks it")
	assert.Empty(t, teamLinkState(t, p, outboxTeam, outboxProject))

	require.NoError(t, s.DeleteGroupGrant(ctx, mustGRN(t, outboxTeam), mustGRN(t, outboxOrg)))
	assert.Empty(t, teamLinkState(t, p, outboxTeam, outboxOrg))
	assert.ErrorIs(t, s.DeleteGroupGrant(ctx, mustGRN(t, outboxTeam), mustGRN(t, outboxOrg)),
		org.ErrGroupGrantNotFound)
}

// TestGroupGrants_RefuseAResourceOutsideTheTeamsOrganization holds the
// store to the team's organization and its projects; the control is
// the accepted grant on the organization itself.
func TestGroupGrants_RefuseAResourceOutsideTheTeamsOrganization(t *testing.T) {
	p := pool(t)
	seedOutboxOrg(t, p)
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('grn:root/iam/org/globex', 'globex', now(), now())`)
	execSQL(t, p, `INSERT INTO projects (grn, org_grn, name, created_at, updated_at) VALUES ('grn:globex/iam/project/web', 'grn:root/iam/org/globex', 'web', now(), now())`)
	s := orgpg.New(p)
	ctx := t.Context()

	for _, resource := range []string{"grn:root/iam/org/globex", "grn:globex/iam/project/web", outboxTeam2} {
		assert.ErrorIs(t, s.PutGroupGrant(ctx, grantOf(t, outboxTeam, resource, org.RoleAdmin)),
			org.ErrGrantResource, resource)
	}
	assert.ErrorIs(t, s.PutGroupGrant(ctx, grantOf(t, "grn:acme/iam/group/none", outboxOrg, org.RoleAdmin)),
		org.ErrGrantResource, "a team that does not exist")
	require.NoError(t, s.PutGroupGrant(ctx, grantOf(t, outboxTeam, outboxOrg, org.RoleAdmin)))
}

// seedRegisteredBot adds the owner, a member of the organization, and
// their active registered bot, in the first team.
func seedRegisteredBot(t *testing.T, p *pgxpool.Pool) {
	t.Helper()
	execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, 'owen', now(), now())`, grantOwner)
	execSQL(t, p, `INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ($1, $2, 'member', now())`, outboxOrg, grantOwner)
	execSQL(t, p, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version)
		VALUES ($1, $2, $3, 'Helper', 'active', 'on_this_pc', 'Reads.', 1)`, grantBot, outboxOrg, grantOwner)
	execSQL(t, p, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, outboxTeam, grantBot)
}

// TestGroupGrants_ReachARegisteredBotOnlyBesideItsOwner holds ADR-0363
// decision 6: a person's registered bot is fed with a team only while
// its owner is in it, and the owner joining or leaving the team marks
// the bot. A bot the organization declares is the control: it is fed
// with the team whoever is in it.
func TestGroupGrants_ReachARegisteredBotOnlyBesideItsOwner(t *testing.T) {
	p := pool(t)
	seedWithFeedOn(t, p)
	seedRegisteredBot(t, p)
	execSQL(t, p, `DELETE FROM policy_outbox`)
	team := "Iam::Team " + outboxTeam

	assert.NotContains(t, readEntityState(t, p, "Iam::Bot", grantBot).parents, team,
		"the owner is not in the team")
	assert.Contains(t, readEntityState(t, p, "Iam::Bot", outboxBot).parents, team,
		"control: the organization's bot is")

	execSQL(t, p, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, outboxTeam, grantOwner)
	assert.Contains(t, markKeys(outboxMarks(t, p)), "Iam::Bot "+grantBot, "the owner joining marks the bot")
	assert.Contains(t, readEntityState(t, p, "Iam::Bot", grantBot).parents, team)

	execSQL(t, p, `DELETE FROM policy_outbox`)
	execSQL(t, p, `DELETE FROM group_members WHERE group_grn = $1 AND member_grn = $2`, outboxTeam, grantOwner)
	assert.Contains(t, markKeys(outboxMarks(t, p)), "Iam::Bot "+grantBot, "the owner leaving marks the bot")
	assert.NotContains(t, readEntityState(t, p, "Iam::Bot", grantBot).parents, team)
}

// TestMemberAccess_NamesEachSourceAndWhatHoldsABotBack reads the
// sources of a person's roles and of a registered bot's, with the
// standing each bot entry takes as its owner joins the team.
func TestMemberAccess_NamesEachSourceAndWhatHoldsABotBack(t *testing.T) {
	p := pool(t)
	seedOutboxOrg(t, p)
	seedRegisteredBot(t, p)
	execSQL(t, p, `UPDATE groups SET roles = '{member}' WHERE grn = $1`, outboxTeam)
	execSQL(t, p, `UPDATE projects SET roles = '{admin}' WHERE grn = $1`, outboxProject)
	s := orgpg.New(p)
	ctx := t.Context()
	require.NoError(t, s.PutGroupGrant(ctx, grantOf(t, outboxTeam, outboxOrg, org.RoleAdmin)))
	orgGRN := mustGRN(t, outboxOrg)

	entries, err := s.ListMemberAccess(ctx, orgGRN, mustGRN(t, outboxUser))
	require.NoError(t, err)
	type row struct {
		resource string
		role     org.Role
		source   org.AccessSource
		via      string
		standing org.AccessStanding
	}
	rows := func(entries []org.AccessEntry) []row {
		out := make([]row, len(entries))
		for i, e := range entries {
			out[i] = row{e.Resource.String(), e.Role, e.Source, e.SourceName, e.Standing}
		}
		return out
	}
	assert.Equal(t, []row{
		{outboxTeam, org.RoleMember, org.AccessFromGroup, "eng", org.AccessHeld},
		{outboxProject, org.RoleAdmin, org.AccessFromProject, "web", org.AccessHeld},
		{outboxOrg, org.RoleAdmin, org.AccessFromGroup, "eng", org.AccessHeld},
		{outboxOrg, org.RoleMember, org.AccessFromMembership, "acme", org.AccessHeld},
	}, rows(entries))

	bot := mustGRN(t, grantBot)
	entries, err = s.ListMemberAccess(ctx, orgGRN, bot)
	require.NoError(t, err)
	assert.Equal(t, []row{
		{outboxTeam, org.RoleMember, org.AccessFromGroup, "eng", org.AccessOwnerNotInTeam},
		{outboxOrg, org.RoleAdmin, org.AccessFromGroup, "eng", org.AccessOwnerNotInTeam},
	}, rows(entries))

	execSQL(t, p, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, outboxTeam, grantOwner)
	entries, err = s.ListMemberAccess(ctx, orgGRN, bot)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	assert.Equal(t, org.AccessHeld, entries[1].Standing, "beside its owner the bot holds the team's grant")
}

// TestGroupGrants_ReachARegisteredBotOnlyBesideItsOwnerInAProject holds
// the same rule for a project: its registered bot is fed with the
// project as a parent only while its owner is in it, and the owner
// joining or leaving marks the bot. The organization's bot is the
// control.
func TestGroupGrants_ReachARegisteredBotOnlyBesideItsOwnerInAProject(t *testing.T) {
	p := pool(t)
	seedWithFeedOn(t, p)
	seedRegisteredBot(t, p)
	execSQL(t, p, `INSERT INTO project_members (project_grn, member_grn) VALUES ($1, $2)`, outboxProject, grantBot)
	execSQL(t, p, `DELETE FROM policy_outbox`)
	project := "Iam::Project " + outboxProject

	assert.NotContains(t, readEntityState(t, p, "Iam::Bot", grantBot).parents, project,
		"the owner is not in the project")
	assert.Contains(t, readEntityState(t, p, "Iam::Bot", outboxBot).parents, project,
		"control: the organization's bot is")

	execSQL(t, p, `INSERT INTO project_members (project_grn, member_grn) VALUES ($1, $2)`, outboxProject, grantOwner)
	assert.Contains(t, markKeys(outboxMarks(t, p)), "Iam::Bot "+grantBot, "the owner joining marks the bot")
	assert.Contains(t, readEntityState(t, p, "Iam::Bot", grantBot).parents, project)

	execSQL(t, p, `DELETE FROM policy_outbox`)
	execSQL(t, p, `DELETE FROM project_members WHERE project_grn = $1 AND member_grn = $2`, outboxProject, grantOwner)
	assert.Contains(t, markKeys(outboxMarks(t, p)), "Iam::Bot "+grantBot, "the owner leaving marks the bot")
	assert.NotContains(t, readEntityState(t, p, "Iam::Bot", grantBot).parents, project)
}

// TestMemberAccess_HoldsABotBackFromAProjectItsOwnerIsNotIn reads a
// registered bot's project entry as ownerNotInProject until its owner
// is in the project, and the owner's own entry as held.
func TestMemberAccess_HoldsABotBackFromAProjectItsOwnerIsNotIn(t *testing.T) {
	p := pool(t)
	seedOutboxOrg(t, p)
	seedRegisteredBot(t, p)
	execSQL(t, p, `UPDATE projects SET roles = '{admin}' WHERE grn = $1`, outboxProject)
	execSQL(t, p, `INSERT INTO project_members (project_grn, member_grn) VALUES ($1, $2)`, outboxProject, grantBot)
	s := orgpg.New(p)
	ctx := t.Context()
	orgGRN := mustGRN(t, outboxOrg)
	bot := mustGRN(t, grantBot)

	entries, err := s.ListMemberAccess(ctx, orgGRN, bot)
	require.NoError(t, err)
	var project []org.AccessEntry
	for _, e := range entries {
		if e.Source == org.AccessFromProject {
			project = append(project, e)
		}
	}
	require.Len(t, project, 1)
	assert.Equal(t, org.AccessOwnerNotInProject, project[0].Standing)

	execSQL(t, p, `INSERT INTO project_members (project_grn, member_grn) VALUES ($1, $2)`, outboxProject, grantOwner)
	entries, err = s.ListMemberAccess(ctx, orgGRN, bot)
	require.NoError(t, err)
	for _, e := range entries {
		if e.Source == org.AccessFromProject {
			assert.Equal(t, org.AccessHeld, e.Standing, "beside its owner the bot holds the project's role")
		}
	}
}

// TestGroupGrants_RemovingAMemberTakesTheGrantAway gives a team a role
// and puts a person in it: the person is fed with the team as a parent,
// which is how the grant reaches them, and removing them from the team
// marks them and feeds them without it.
func TestGroupGrants_RemovingAMemberTakesTheGrantAway(t *testing.T) {
	p := pool(t)
	seedWithFeedOn(t, p)
	seedRegisteredBot(t, p)
	s := orgpg.New(p)
	ctx := t.Context()
	team := "Iam::Team " + outboxTeam
	require.NoError(t, s.PutGroupGrant(ctx, grantOf(t, outboxTeam, outboxOrg, org.RoleAdmin)))
	require.NoError(t, s.AddGroupMember(ctx, mustGRN(t, outboxTeam), mustGRN(t, grantOwner)))
	assert.Contains(t, readEntityState(t, p, "Iam::User", grantOwner).parents, team, "in the team, they hold its grant")

	execSQL(t, p, `DELETE FROM policy_outbox`)
	require.NoError(t, s.RemoveGroupMember(ctx, mustGRN(t, outboxTeam), mustGRN(t, grantOwner)))
	assert.Contains(t, markKeys(outboxMarks(t, p)), "Iam::User "+grantOwner, "removing them marks them")
	assert.NotContains(t, readEntityState(t, p, "Iam::User", grantOwner).parents, team, "out of the team, the grant is not theirs")
	assert.Equal(t, "admin", teamLinkState(t, p, outboxTeam, outboxOrg), "the team keeps its grant")
}

// TestGroupGrants_DeletingATeamTakesItsGrantsAndMarksThem deletes a
// team that holds a grant on the organization and one on its project:
// both rows go, each is marked so a delivery removes the link, and the
// state each then reads is no role.
func TestGroupGrants_DeletingATeamTakesItsGrantsAndMarksThem(t *testing.T) {
	p := pool(t)
	seedWithFeedOn(t, p)
	s := orgpg.New(p).WithKeys(keySpace(t, p))
	ctx := t.Context()
	require.NoError(t, s.PutGroupGrant(ctx, grantOf(t, outboxTeam, outboxOrg, org.RoleAdmin)))
	require.NoError(t, s.PutGroupGrant(ctx, grantOf(t, outboxTeam, outboxProject, org.RoleMember)))
	execSQL(t, p, `DELETE FROM policy_outbox`)

	require.NoError(t, s.DeleteGroup(ctx, mustGRN(t, outboxTeam)))
	marks := markKeys(outboxMarks(t, p))
	assert.Contains(t, marks, "Iam::TeamLink "+outboxTeam+" "+outboxOrg)
	assert.Contains(t, marks, "Iam::TeamLink "+outboxTeam+" "+outboxProject)
	assert.Empty(t, teamLinkState(t, p, outboxTeam, outboxOrg))
	assert.Empty(t, teamLinkState(t, p, outboxTeam, outboxProject))
	grants, err := s.ListGroupGrants(ctx, mustGRN(t, outboxTeam))
	require.NoError(t, err)
	assert.Empty(t, grants)
}

// TestMemberAccess_NamesEachRoleOfASuspendedMemberSuspended suspends a
// person who is in a team and whose registered bot is in it too: the person and the bot are fed with no team, and every
// entry each is read with is suspended, the membership's included.
// Resuming gives the team and the held standing back (ADR-0363,
// ADR-0366).
func TestMemberAccess_NamesEachRoleOfASuspendedMemberSuspended(t *testing.T) {
	p := pool(t)
	seedOutboxOrg(t, p)
	seedRegisteredBot(t, p)
	execSQL(t, p, `UPDATE groups SET roles = '{admin}' WHERE grn = $1`, outboxTeam)
	execSQL(t, p, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, outboxTeam, grantOwner)
	s := orgpg.New(p)
	ctx := t.Context()
	orgGRN := mustGRN(t, outboxOrg)
	team := "Iam::Team " + outboxTeam

	standings := func(member string) map[org.AccessStanding]int {
		entries, err := s.ListMemberAccess(ctx, orgGRN, mustGRN(t, member))
		require.NoError(t, err)
		require.NotEmpty(t, entries)
		got := map[org.AccessStanding]int{}
		for _, e := range entries {
			got[e.Standing]++
		}
		return got
	}
	assert.Zero(t, standings(grantOwner)[org.AccessSuspended])
	assert.Contains(t, readEntityState(t, p, "Iam::User", grantOwner).parents, team)
	assert.Contains(t, readEntityState(t, p, "Iam::Bot", grantBot).parents, team)

	execSQL(t, p, `UPDATE org_members SET suspended_at = now() WHERE org_grn = $1 AND user_grn = $2`, outboxOrg, grantOwner)
	for _, member := range []string{grantOwner, grantBot} {
		got := standings(member)
		assert.Len(t, got, 1, "nothing of %s is held: %v", member, got)
		assert.Positive(t, got[org.AccessSuspended], "%s", member)
	}
	assert.NotContains(t, readEntityState(t, p, "Iam::User", grantOwner).parents, team)
	assert.NotContains(t, readEntityState(t, p, "Iam::Bot", grantBot).parents, team, "the owner's suspension reaches its bot")

	execSQL(t, p, `UPDATE org_members SET suspended_at = NULL WHERE org_grn = $1 AND user_grn = $2`, outboxOrg, grantOwner)
	assert.Zero(t, standings(grantOwner)[org.AccessSuspended])
	assert.Contains(t, readEntityState(t, p, "Iam::Bot", grantBot).parents, team, "resumed, the bot is fed with the team again")
}
