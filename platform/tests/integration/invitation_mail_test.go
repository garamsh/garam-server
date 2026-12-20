package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/mail"
	mailpg "github.com/garamsh/garam-server/platform/internal/mail/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// mailedInvitation stores an invitation to acme mailed to address.
func mailedInvitation(t *testing.T, orgs *orgpg.Store, owner grn.GRN, address string) string {
	t.Helper()
	token, err := org.NewInvitationToken()
	require.NoError(t, err)
	inv := org.NewInvitation(token, grn.Org("acme"), org.RoleMember, owner, time.Now().UTC().Add(time.Hour))
	if address != "" {
		h := mail.HashOf(address)
		inv.Email = &h
	}
	require.NoError(t, orgs.CreateInvitation(context.Background(), inv))
	return token
}

func mailSetup(t *testing.T) (*pgxpool.Pool, *orgpg.Store, grn.GRN, func(string) grn.GRN) {
	t.Helper()
	p := pool(t)
	ctx := context.Background()
	users := userpg.New(p)
	orgs := orgpg.New(p)
	newUser := func(id string) grn.GRN {
		g := grn.New(grn.RootOwner, user.ServiceType, id)
		require.NoError(t, users.Create(ctx, user.New(g, id)))
		return g
	}
	owner := newUser("owner")
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(grn.Org("acme"), "Acme")))
	return p, orgs, owner, newUser
}

// bindings counts the addresses bound to g.
func bindings(t *testing.T, p *pgxpool.Pool, g grn.GRN) int {
	t.Helper()
	return countRows(t, p, `SELECT count(*) FROM email_bindings WHERE user_grn = $1`, g.String())
}

// TestAcceptInvitation_BindsAMailedAddressToItsAccount: the first
// account to accept by an address holds it; a later invitation to it
// refuses another account, stays unspent, and admits the holder.
func TestAcceptInvitation_BindsAMailedAddressToItsAccount(t *testing.T) {
	p, orgs, owner, newUser := mailSetup(t)
	ctx := context.Background()
	ada, eve := newUser("ada"), newUser("eve")

	_, err := orgs.AcceptInvitation(ctx, mailedInvitation(t, orgs, owner, "Ada@example.com"), ada)
	require.NoError(t, err)
	assert.Equal(t, 1, bindings(t, p, ada))
	require.NoError(t, orgs.RemoveMember(ctx, grn.Org("acme"), ada, org.RoleMember))

	again := mailedInvitation(t, orgs, owner, "ada@EXAMPLE.com")
	_, err = orgs.AcceptInvitation(ctx, again, eve)
	require.ErrorIs(t, err, org.ErrInvitationOtherAccount)
	inv, err := orgs.GetInvitation(ctx, again)
	require.NoError(t, err)
	assert.False(t, inv.Accepted())
	_, err = orgs.GetMember(ctx, grn.Org("acme"), eve)
	require.ErrorIs(t, err, org.ErrMemberNotFound)

	_, err = orgs.AcceptInvitation(ctx, again, ada)
	require.NoError(t, err)
}

// TestClaimInvitation_RefusesAnAddressAnAccountHolds: registering by a
// mailed invitation makes a new account, which an address bound
// already never belongs to; an unbound address is the control, and
// completing its claim binds it to the new account.
func TestClaimInvitation_RefusesAnAddressAnAccountHolds(t *testing.T) {
	p, orgs, owner, newUser := mailSetup(t)
	ctx := context.Background()
	ada := newUser("ada")
	_, err := orgs.AcceptInvitation(ctx, mailedInvitation(t, orgs, owner, "ada@example.com"), ada)
	require.NoError(t, err)

	bound := mailedInvitation(t, orgs, owner, "ada@example.com")
	_, err = orgs.ClaimInvitation(ctx, bound)
	require.ErrorIs(t, err, org.ErrInvitationOtherAccount)
	inv, err := orgs.GetInvitation(ctx, bound)
	require.NoError(t, err)
	assert.False(t, inv.Accepted())

	free := mailedInvitation(t, orgs, owner, "new@example.com")
	claimed, err := orgs.ClaimInvitation(ctx, free)
	require.NoError(t, err)
	fresh := newUser("fresh")
	require.NoError(t, orgs.CompleteInvitationClaim(ctx, claimed, fresh))
	assert.Equal(t, 1, bindings(t, p, fresh))
}

// TestSuppressions_KeepTheFirstCause reads back what the store keeps.
func TestSuppressions_KeepTheFirstCause(t *testing.T) {
	p := pool(t)
	ctx := context.Background()
	store := mailpg.New(p)
	h := mail.HashOf("gone@example.com")

	ok, err := store.Suppressed(ctx, h)
	require.NoError(t, err)
	assert.False(t, ok)

	require.NoError(t, store.Suppress(ctx, h, mail.CauseBounce))
	require.NoError(t, store.Suppress(ctx, h, mail.CauseComplaint))
	ok, err = store.Suppressed(ctx, h)
	require.NoError(t, err)
	assert.True(t, ok)
	var cause string
	require.NoError(t, p.QueryRow(ctx, `SELECT reason FROM mail_suppressions WHERE address_hash = $1`, h[:]).Scan(&cause))
	assert.Equal(t, "bounce", cause)
}
