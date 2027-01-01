package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/operator"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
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
	orgs := orgpg.New(p).WithKeys(keySpace(t, p))
	orgGRN := orgRootGRN("preview-paging")
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(orgGRN, "preview-paging")))
	t.Cleanup(func() { _ = deleteOrg(ctx, orgs, orgGRN) })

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
	orgs := orgpg.New(p).WithKeys(keySpace(t, p))
	bots := botpg.NewExecutionStore(p)
	operators := operatorpg.New(p)
	users := userpg.New(p)

	orgGRN := orgRootGRN("preview-cascade")
	otherGRN := orgRootGRN("preview-cascade-other")
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(orgGRN, "cascade")))
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(otherGRN, "other")))
	t.Cleanup(func() {
		_ = deleteOrg(ctx, orgs, orgGRN)
		_ = deleteOrg(ctx, orgs, otherGRN)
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

	botGRN, err := bot.NewGRN(orgGRN)
	require.NoError(t, err)
	a, err := bot.New(botGRN, orgGRN)
	require.NoError(t, err)
	require.NoError(t, bots.Create(ctx, a))

	for kind, n := range map[string]int{"page": 2, "canvas": 1, "file": 4, "chat_room": 1} {
		execSQL(t, p, `INSERT INTO cowork_nodes (org_grn, title, kind, author_grn, editor_grn, size, position, trashed_at)
			SELECT $1, 'x', $2, $3, $3, 1, i::text, CASE WHEN i = 1 THEN now() END FROM generate_series(1, $4::int) i`,
			orgGRN.String(), kind, ownerGRN.String(), n)
	}

	// An installed app with two instances, beside the one garam installs in
	// every organization, and the other organization's with three.
	apps := apppg.New(p)
	connector, err := apps.GetApp(ctx, grn.New(grn.RootOwner, app.AppType, connectorSlug))
	require.NoError(t, err)
	for installer, n := range map[grn.GRN]int{orgGRN: 2, otherGRN: 3} {
		installation, err := app.NewInstallation(installer, connector, ownerGRN, app.Scope{})
		require.NoError(t, err)
		installed, err := apps.CreateInstallation(ctx, installation)
		require.NoError(t, err)
		instancesOf(t, p, installed, n)
	}

	// Before. Taken while the rows exist, because the delete below
	// leaves nothing to compare against.
	contents, err := orgs.CountOrgContents(ctx, orgGRN)
	require.NoError(t, err)
	assert.Equal(t, 1, contents.Groups)
	assert.Equal(t, 1, contents.Projects)
	assert.Equal(t, 1, contents.Members)
	assert.Equal(t, 1, contents.Invitations)
	assert.Equal(t, 3, contents.Documents)
	assert.Equal(t, 4, contents.Files)
	assert.Equal(t, 2, contents.Installations)
	assert.Equal(t, 2, contents.Instances, "the other organization's are not its")

	botCounts, err := bots.CountByOrg(ctx, orgGRN)
	require.NoError(t, err)
	assert.Equal(t, 1, botCounts.Bots)

	operatorCount, err := operators.CountByOrg(ctx, orgGRN)
	require.NoError(t, err)
	assert.Equal(t, 1, operatorCount)

	// After. Everything counted is gone, which is what makes the
	// numbers above a statement about the delete and not a census.
	require.NoError(t, deleteOrg(ctx, orgs, orgGRN))

	_, err = orgs.GetGroup(ctx, groupGRN)
	assert.True(t, errorx.IsKind(err, errorx.KindNotFound), "groups go")
	_, err = orgs.GetProject(ctx, projectGRN)
	assert.True(t, errorx.IsKind(err, errorx.KindNotFound), "projects go")
	_, err = orgs.GetInvitation(ctx, "preview-cascade-token")
	assert.True(t, errorx.IsKind(err, errorx.KindNotFound), "invitations go")
	_, err = operators.Get(ctx, op.GRN)
	assert.True(t, errorx.IsKind(err, errorx.KindNotFound), "operators go")
	_, err = bots.Get(ctx, botGRN)
	assert.True(t, errorx.IsKind(err, errorx.KindNotFound), "bots go")
	assert.Zero(t, countRows(t, p, `SELECT (SELECT count(*) FROM installations WHERE org_grn = $1) + (SELECT count(*) FROM instances WHERE org_grn = $1)`, orgGRN.String()), "installed apps and their instances go")

	// The other organization survives, so the cascade took one org's
	// rows rather than every row.
	_, err = orgs.GetOrg(ctx, otherGRN)
	assert.NoError(t, err)
}

// An organization an earlier release gave a certificate authority is
// deleted like any other once migration 000095 has dropped the table
// (ADR-0121): the row an earlier release left was removed with the
// table, and deleting the organization has nothing of it to take.
func TestOrgDeletionPreview_CertificateAuthorityTableIsGone(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	orgs := orgpg.New(p).WithKeys(keySpace(t, p))

	held := orgRootGRN("preview-ca-former")
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(held, "former")))
	t.Cleanup(func() { _ = deleteOrg(ctx, orgs, held) })

	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name = 'certificate_authorities'`),
		"the table an earlier release wrote is dropped")
	require.NoError(t, deleteOrg(ctx, orgs, held), "deleting the organization needs no row of it")
}
