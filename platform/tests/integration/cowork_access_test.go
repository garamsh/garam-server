package integration_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// accessFeed is the store of Cowork pages over an organization the
// policy feed has been told of, with an empty outbox: what each write
// leaves in the outbox is what the service is to be told of it
// (ADR-0373).
type accessFeed struct {
	t     *testing.T
	pool  *pgxpool.Pool
	store *documentpg.Store
	org   grn.GRN
	owner string
}

func newAccessFeed(t *testing.T) *accessFeed {
	t.Helper()
	p := pool(t)
	seedWithFeedOn(t, p)
	org, err := grn.Parse(outboxOrg)
	require.NoError(t, err)
	return &accessFeed{t: t, pool: p, store: documentpg.New(p, yjsEngine(t), spaceKeys(t)), org: org, owner: outboxUser}
}

// document is the GRN of a page of the seeded organization.
func (f *accessFeed) document(id string) string {
	return grn.New(f.org.Identifier, "document", id).String()
}

// marks is what the outbox holds, emptied.
func (f *accessFeed) marks() []string {
	f.t.Helper()
	keys := markKeys(outboxMarks(f.t, f.pool))
	execSQL(f.t, f.pool, `DELETE FROM policy_outbox`)
	return keys
}

func (f *accessFeed) page(title, parent string) document.Node {
	f.t.Helper()
	n, err := f.store.CreateNode(context.Background(), f.org, f.owner, document.NodeDraft{Title: title, Kind: document.NodePage, Parent: parent})
	require.NoError(f.t, err)
	return n
}

// TestCoworkAccessFeed_EachWriteMarksTheEntitiesItReaches holds the
// marks of ADR-0373 against the schema: a page is an entity of the
// service, and a share, the listing of a page and an organization's
// default role are the accesses the platform writes there, each marked
// by what changes it.
func TestCoworkAccessFeed_EachWriteMarksTheEntitiesItReaches(t *testing.T) {
	ctx := context.Background()
	f := newAccessFeed(t)
	p := f.pool

	top := f.page("Plans", "")
	assert.Contains(t, f.marks(), "Iam::Document "+f.document(top.ID), "a page is made")
	under := f.page("Under", top.ID)
	assert.Contains(t, f.marks(), "Iam::Document "+f.document(under.ID), "a page is made under one")

	_, err := f.store.SetShares(ctx, f.org, f.owner, top.ID,
		[]document.ShareDraft{{Recipient: outboxUser2, Role: document.RoleEdit}}, nil)
	assert.Error(t, err, "the control: a recipient the organization does not hold is refused")
	assert.Empty(t, f.marks(), "and marks nothing")

	execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ('`+outboxUser2+`', 'kim', now(), now())`)
	execSQL(t, p, `INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ($1, $2, 'member', now())`, outboxOrg, outboxUser2)
	f.marks()
	_, err = f.store.SetShares(ctx, f.org, f.owner, top.ID,
		[]document.ShareDraft{{Recipient: outboxUser2, Role: document.RoleEdit}}, nil)
	require.NoError(t, err)
	share := "Iam::DocumentAccess share " + f.document(top.ID) + " " + outboxUser2
	assert.Contains(t, f.marks(), share, "a page is shared")

	listed := true
	_, err = f.store.SetShares(ctx, f.org, f.owner, top.ID,
		[]document.ShareDraft{{Recipient: outboxUser2, Role: document.RoleEdit}}, &listed)
	require.NoError(t, err)
	got := f.marks()
	assert.Contains(t, got, "Iam::DocumentAccess restrict "+f.document(top.ID), "a page is listed")
	assert.Contains(t, got, "Iam::DocumentAccess share "+f.document(top.ID)+" "+f.owner, "and its sharer is listed with manage")

	_, err = f.store.SetShares(ctx, f.org, f.owner, top.ID,
		[]document.ShareDraft{{Recipient: outboxUser2, Role: document.RoleEdit}}, &listed)
	assert.ErrorIs(t, err, document.ErrNoManager, "a list with nobody to manage the page")
	assert.Empty(t, f.marks())

	_, err = f.store.MoveNode(ctx, f.org, f.owner, under.ID, document.NodeMove{Left: []string{top.ID}})
	require.NoError(t, err)
	assert.Contains(t, f.marks(), "Iam::Document "+f.document(under.ID), "a page is moved")

	view := "view"
	_, err = orgpg.New(p).UpdateOrg(ctx, f.org, org.Patch{CoworkDefaultRole: &view})
	require.NoError(t, err)
	assert.Contains(t, f.marks(), "Iam::DocumentAccess default "+outboxOrg, "the default role is written")
}

// TestCoworkAccessFeed_AMemberWhoLeavesTakesTheirSharesAndALastManagerIsReplacedByAnOwner
// holds ADR-0373's cowork.no_manager against the schema: a page listed
// only has a person or team to manage it, and where the one who did
// leaves, the organization's oldest owner takes it, shared by the
// organization.
func TestCoworkAccessFeed_AMemberWhoLeavesTakesTheirSharesAndALastManagerIsReplacedByAnOwner(t *testing.T) {
	ctx := context.Background()
	f := newAccessFeed(t)
	p := f.pool
	execSQL(t, p, `UPDATE org_members SET role = 'owner' WHERE user_grn = $1`, outboxUser)
	execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ('`+outboxUser2+`', 'kim', now(), now())`)
	execSQL(t, p, `INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ($1, $2, 'member', now())`, outboxOrg, outboxUser2)

	page := f.page("Plans", "")
	listed := true
	_, err := f.store.SetShares(ctx, f.org, outboxUser2, page.ID,
		[]document.ShareDraft{{Recipient: outboxUser2, Role: document.RoleManage}}, &listed)
	require.NoError(t, err)
	f.marks()

	execSQL(t, p, `DELETE FROM org_members WHERE user_grn = $1`, outboxUser2)

	sharing, err := f.store.Sharing(ctx, f.org, page.ID)
	require.NoError(t, err)
	require.Len(t, sharing.Shares, 1, "the leaver's share is gone and an owner's is in its place")
	assert.Equal(t, outboxUser, sharing.Shares[0].Recipient)
	assert.Equal(t, document.RoleManage, sharing.Shares[0].Role)
	assert.Equal(t, outboxOrg, sharing.Shares[0].By, "shared by the organization")
	assert.True(t, sharing.ListedOnly, "the page stays listed only")
	assert.Contains(t, f.marks(), "Iam::DocumentAccess share "+f.document(page.ID)+" "+outboxUser)
}
