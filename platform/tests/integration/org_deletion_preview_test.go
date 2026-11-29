package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/platform/internal/agent"
	agentpg "github.com/garamsh/garam/platform/internal/agent/postgres"
	"github.com/garamsh/garam/platform/internal/listfilter"
	messagepg "github.com/garamsh/garam/platform/internal/message/postgres"
	"github.com/garamsh/garam/platform/internal/operator"
	operatorpg "github.com/garamsh/garam/platform/internal/operator/postgres"
	"github.com/garamsh/garam/platform/internal/org"
	orgpg "github.com/garamsh/garam/platform/internal/org/postgres"
	"github.com/garamsh/garam/platform/internal/user"
	userpg "github.com/garamsh/garam/platform/internal/user/postgres"
)

// The counts the preview reads are of every row the organization
// holds, not of the page a list would answer with. This is the whole
// reason the counts are on the server: a caller totalling its own list
// is right only while that list is neither paged nor filtered.
//
// The control is the page beside the count. A count that silently
// became a page length still equals the page here, and the assertion
// that the two differ is what tells them apart.
func TestOrgDeletionPreview_CountsRowsNotAPage(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	orgs := orgpg.New(p)
	orgGRN := orgRootGRN("preview-paging")
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(orgGRN, "preview-paging")))
	t.Cleanup(func() { _ = orgs.DeleteOrg(ctx, orgGRN) })

	const groups = 5
	for i := range groups {
		g := grn.New(grn.RootOwner, org.ServiceTypeGroup,
			"preview-paging-g"+string(rune('a'+i)))
		require.NoError(t, orgs.CreateGroup(ctx, org.NewGroup(g, "g", orgGRN)))
	}

	// A page of two is what a caller reading the first page would
	// total, and it is not the answer.
	page, err := orgs.ListGroups(ctx, orgGRN, listfilter.Filter{Limit: 2})
	require.NoError(t, err)
	require.Len(t, page, 2)

	contents, err := orgs.CountOrgContents(ctx, orgGRN)
	require.NoError(t, err)
	assert.Equal(t, groups, contents.Groups, "the count is of rows")
	assert.NotEqual(t, len(page), contents.Groups,
		"a count equal to the page is the defect this operation exists to prevent")
}

// The preview describes the cascade rather than a list somebody wrote
// down. Every count is taken before the delete — after it there is no
// before to compare against — and then the organization is deleted and
// each counted kind is shown to be gone.
//
// The control against a count that reads zero for a broken query is
// the same numbers taken while the rows are there: a query that
// answered zero throughout would fail the first half.
func TestOrgDeletionPreview_CountsMatchWhatTheCascadeTakes(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	orgs := orgpg.New(p)
	agents := agentpg.New(p)
	operators := operatorpg.New(p)
	consents := messagepg.New(p)
	users := userpg.New(p)

	orgGRN := orgRootGRN("preview-cascade")
	otherGRN := orgRootGRN("preview-cascade-other")
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(orgGRN, "cascade")))
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(otherGRN, "other")))
	t.Cleanup(func() {
		_ = orgs.DeleteOrg(ctx, orgGRN)
		_ = orgs.DeleteOrg(ctx, otherGRN)
	})

	ownerGRN := grn.New(grn.RootOwner, user.ServiceType, "preview-owner")
	require.NoError(t, users.Create(ctx, user.New(ownerGRN, "owner")))
	require.NoError(t, orgs.AddMember(ctx, org.NewMembership(orgGRN, ownerGRN, org.RoleOwner)))

	groupGRN := grn.New(grn.RootOwner, org.ServiceTypeGroup, "preview-cascade-g")
	require.NoError(t, orgs.CreateGroup(ctx, org.NewGroup(groupGRN, "g", orgGRN)))
	projectGRN := grn.New(grn.RootOwner, org.ServiceTypeProject, "preview-cascade-p")
	require.NoError(t, orgs.CreateProject(ctx, org.NewProject(projectGRN, "p", orgGRN)))
	require.NoError(t, orgs.CreateInvitation(ctx, org.NewInvitation(
		"preview-cascade-token", orgGRN, org.RoleMember, ownerGRN, time.Now().Add(time.Hour))))

	op, err := operator.New(orgGRN, "preview-op", ownerGRN, operator.DetailsPatch{})
	require.NoError(t, err)
	_, err = operators.Register(ctx, op)
	require.NoError(t, err)

	agentGRN, err := agent.NewGRN(orgGRN)
	require.NoError(t, err)
	a, err := agent.New(agentGRN, orgGRN)
	require.NoError(t, err)
	require.NoError(t, agents.Create(ctx, a))
	_, err = consents.Grant(ctx, orgGRN, otherGRN)
	require.NoError(t, err)

	// Before. Taken while the rows exist, because the delete below
	// leaves nothing to compare against.
	contents, err := orgs.CountOrgContents(ctx, orgGRN)
	require.NoError(t, err)
	assert.Equal(t, 1, contents.Groups)
	assert.Equal(t, 1, contents.Projects)
	assert.Equal(t, 1, contents.Members)
	assert.Equal(t, 1, contents.Invitations)

	agentCounts, err := agents.CountByOrg(ctx, orgGRN)
	require.NoError(t, err)
	assert.Equal(t, 1, agentCounts.Agents)

	operatorCount, err := operators.CountByOrg(ctx, orgGRN)
	require.NoError(t, err)
	assert.Equal(t, 1, operatorCount)

	consentCount, err := consents.CountByOrg(ctx, orgGRN)
	require.NoError(t, err)
	assert.Equal(t, 1, consentCount)

	// After. Everything counted is gone, which is what makes the
	// numbers above a statement about the delete and not a census.
	require.NoError(t, orgs.DeleteOrg(ctx, orgGRN))

	_, err = orgs.GetGroup(ctx, groupGRN)
	assert.True(t, errorx.IsKind(err, errorx.KindNotFound), "groups go")
	_, err = orgs.GetProject(ctx, projectGRN)
	assert.True(t, errorx.IsKind(err, errorx.KindNotFound), "projects go")
	_, err = orgs.GetInvitation(ctx, "preview-cascade-token")
	assert.True(t, errorx.IsKind(err, errorx.KindNotFound), "invitations go")
	_, err = operators.Get(ctx, op.GRN)
	assert.True(t, errorx.IsKind(err, errorx.KindNotFound), "operators go")
	_, err = agents.Get(ctx, agentGRN)
	assert.True(t, errorx.IsKind(err, errorx.KindNotFound), "agents go")

	// The other organization survives, so the cascade took one org's
	// rows rather than every row.
	_, err = orgs.GetOrg(ctx, otherGRN)
	assert.NoError(t, err)
}

// A consent relation is a pair, so deleting one organization removes
// the relation the other organization is still a side of. The other
// organization is not the one being deleted and takes no action, and
// its count falls all the same — which is why the preview names
// consents rather than leaving them to be inferred.
func TestOrgDeletionPreview_ConsentGoesForBothSides(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	orgs := orgpg.New(p)
	consents := messagepg.New(p)

	deleted := orgRootGRN("preview-consent-deleted")
	survivor := orgRootGRN("preview-consent-survivor")
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(deleted, "deleted")))
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(survivor, "survivor")))
	t.Cleanup(func() {
		_ = orgs.DeleteOrg(ctx, deleted)
		_ = orgs.DeleteOrg(ctx, survivor)
	})

	_, err := consents.Grant(ctx, deleted, survivor)
	require.NoError(t, err)
	_, err = consents.Grant(ctx, survivor, deleted)
	require.NoError(t, err)

	// Before: both sides count the relation, from either direction.
	deletedCount, err := consents.CountByOrg(ctx, deleted)
	require.NoError(t, err)
	require.Equal(t, 1, deletedCount)
	survivorCount, err := consents.CountByOrg(ctx, survivor)
	require.NoError(t, err)
	require.Equal(t, 1, survivorCount)

	require.NoError(t, orgs.DeleteOrg(ctx, deleted))

	// After: the organization that was not deleted has lost it too.
	survivorCount, err = consents.CountByOrg(ctx, survivor)
	require.NoError(t, err)
	assert.Zero(t, survivorCount,
		"deleting one side of a consent pair takes the other side's relation")
}

// An organization an earlier release gave a certificate authority is
// deleted like any other once migration 000095 has dropped the table
// (ADR-0121): the row an earlier release left was removed with the
// table, and deleting the organization has nothing of it to take.
func TestOrgDeletionPreview_CertificateAuthorityTableIsGone(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	orgs := orgpg.New(p)

	held := orgRootGRN("preview-ca-former")
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(held, "former")))
	t.Cleanup(func() { _ = orgs.DeleteOrg(ctx, held) })

	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name = 'certificate_authorities'`),
		"the table an earlier release wrote is dropped")
	require.NoError(t, orgs.DeleteOrg(ctx, held), "deleting the organization needs no row of it")
}
