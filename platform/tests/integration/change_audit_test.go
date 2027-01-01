package integration_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/audit"
	auditpg "github.com/garamsh/garam-server/platform/internal/audit/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// TestChangeAudit_RecordsMembershipChangesInTheChange creates an
// organization, adds a member, changes the member's role and removes
// the member through the stores and the database, and holds that
// `audit_change_events` has one row per change, newest first through
// the reader, and that deleting the organization takes the rows
// without a `member_removed` for the members that went with it
// (ADR-0201).
func TestChangeAudit_RecordsMembershipChangesInTheChange(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	suffix := make([]byte, 4)
	_, err := rand.Read(suffix)
	require.NoError(t, err)
	slug := "chg" + hex.EncodeToString(suffix)
	orgG := orgRootGRN(slug)
	orgs := orgpg.New(p).WithKeys(keySpace(t, p))
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(orgG, slug)))

	member := grn.New(grn.RootOwner, user.ServiceType, "m"+hex.EncodeToString(suffix))
	require.NoError(t, userpg.New(p).Create(ctx, user.New(member, "mel")))
	require.NoError(t, orgs.AddMember(ctx, org.NewMembership(orgG, member, org.RoleMember)))
	_, err = p.Exec(ctx, `UPDATE org_members SET role = 'admin' WHERE org_grn = $1 AND user_grn = $2`,
		orgG.String(), member.String())
	require.NoError(t, err)
	_, err = p.Exec(ctx, `UPDATE org_members SET created_at = created_at WHERE org_grn = $1`, orgG.String())
	require.NoError(t, err, "an update that changes no role is not a change")
	require.NoError(t, orgs.RemoveMember(ctx, orgG, member, ""))

	events := auditpg.NewEventStore(p)
	got, err := events.ListChanges(ctx, orgG, listfilter.Filter{})
	require.NoError(t, err)
	require.Len(t, got, 4)
	assert.Equal(t, audit.ChangeMemberRemoved, got[0].Change)
	assert.Equal(t, "admin", got[0].RoleBefore)
	assert.Empty(t, got[0].RoleAfter)
	assert.Equal(t, audit.ChangeMemberRoleChanged, got[1].Change)
	assert.Equal(t, "member", got[1].RoleBefore)
	assert.Equal(t, "admin", got[1].RoleAfter)
	assert.Equal(t, audit.ChangeMemberAdded, got[2].Change)
	assert.Equal(t, member, got[2].Subject)
	assert.Equal(t, audit.ChangeOrgCreated, got[3].Change)
	assert.Equal(t, orgG, got[3].Subject)

	// Rows of one instant page by their id, so a page that ends
	// between them neither repeats nor skips one (#2957).
	_, err = p.Exec(ctx, `UPDATE audit_change_events SET recorded_at = $2 WHERE org_grn = $1`,
		orgG.String(), got[0].RecordedAt)
	require.NoError(t, err)
	walked := pagesOf(t, 1, func(f listfilter.Filter) ([]audit.RecordedChange, error) { return events.ListChanges(ctx, orgG, f) },
		func(e audit.RecordedChange) listfilter.Cursor {
			return listfilter.At(e.RecordedAt, strconv.FormatInt(e.ID, 10))
		})
	require.Len(t, walked, 4)
	for i, e := range walked {
		assert.Equal(t, got[i].ID, e.ID, "the walk keeps the newest-first order")
	}

	// A membership that goes with its organization writes no event of
	// its own, and the organization's events go with it.
	require.NoError(t, orgs.AddMember(ctx, org.NewMembership(orgG, member, org.RoleOwner)))
	require.NoError(t, deleteOrg(ctx, orgs, orgG))
	var left int
	require.NoError(t, p.QueryRow(ctx, `SELECT count(*) FROM audit_change_events WHERE org_grn = $1`,
		orgG.String()).Scan(&left))
	assert.Zero(t, left)
}
