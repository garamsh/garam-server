package integration_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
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
		h := addressHash(t, address)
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

// TestAcceptInvitation_AdmitsOnlyTheAccountVerifiedForTheAddress: an
// account whose verified sign-in address is another is refused, adds
// no member and leaves the invitation unspent; the account verified
// for the address, however it was cased, accepts it.
func TestAcceptInvitation_AdmitsOnlyTheAccountVerifiedForTheAddress(t *testing.T) {
	p, orgs, owner, newUser := mailSetup(t)
	ctx := context.Background()
	ada, eve := newUser("ada"), newUser("eve")
	adaHash, eveHash := addressHash(t, "ada@example.com"), addressHash(t, "eve@example.com")
	require.NoError(t, addWay(ctx, p, ada, googleSignIn(t, "1"), &authn.VerifiedAddress{Hash: adaHash}))
	require.NoError(t, addWay(ctx, p, eve, googleSignIn(t, "2"), &authn.VerifiedAddress{Hash: eveHash}))

	token := mailedInvitation(t, orgs, owner, "Ada@EXAMPLE.com")
	_, err := orgs.AcceptInvitation(ctx, token, eve)
	require.ErrorIs(t, err, org.ErrInvitationOtherAccount)
	inv, err := orgs.GetInvitation(ctx, token)
	require.NoError(t, err)
	assert.False(t, inv.Accepted())
	_, err = orgs.GetMember(ctx, grn.Org("acme"), eve)
	require.ErrorIs(t, err, org.ErrMemberNotFound)

	_, err = orgs.AcceptInvitation(ctx, token, ada)
	require.NoError(t, err)
}

// TestAcceptInvitation_TakesAMailedInvitationFromAnAccountWithNoVerifiedAddress:
// an account whose provider verified no address, or whose address was
// forgotten at a later sign-in, accepts as it would a link.
func TestAcceptInvitation_TakesAMailedInvitationFromAnAccountWithNoVerifiedAddress(t *testing.T) {
	p, orgs, owner, newUser := mailSetup(t)
	ctx := context.Background()
	google := googleSignIn(t, "1")
	pat := newUser("pat")
	elsewhere := addressHash(t, "pat@elsewhere.example")
	require.NoError(t, addWay(ctx, p, pat, google, &authn.VerifiedAddress{Hash: elsewhere}))
	_, err := orgs.AcceptInvitation(ctx, mailedInvitation(t, orgs, owner, "pat@example.com"), pat)
	require.ErrorIs(t, err, org.ErrInvitationOtherAccount, "control: a verified address is checked")

	require.NoError(t, authnpg.NewSignInStore(p).RecordAddress(ctx, google, nil))
	_, err = orgs.AcceptInvitation(ctx, mailedInvitation(t, orgs, owner, "pat@example.com"), pat)
	require.NoError(t, err)
}

// TestAcceptInvitation_MatchesNoAddressOfApples: an address Apple gave is
// nobody's mailbox to invite, so it refuses no invitation as the control
// does.
func TestAcceptInvitation_MatchesNoAddressOfApples(t *testing.T) {
	p, orgs, owner, newUser := mailSetup(t)
	ctx := context.Background()
	pat, relayed := newUser("pat"), addressHash(t, "x1@privaterelay.appleid.com")
	google := googleSignIn(t, "1")
	require.NoError(t, addWay(ctx, p, pat, google, &authn.VerifiedAddress{Hash: relayed}))
	token := mailedInvitation(t, orgs, owner, "pat@example.com")
	_, err := orgs.AcceptInvitation(ctx, token, pat)
	require.ErrorIs(t, err, org.ErrInvitationOtherAccount, "control")

	require.NoError(t, authnpg.NewSignInStore(p).RecordAddress(ctx, google, &authn.VerifiedAddress{Hash: relayed, Relayed: true}))
	_, err = orgs.AcceptInvitation(ctx, token, pat)
	require.NoError(t, err)
}

// TestAcceptInvitation_OneOfTwoAccountsAcceptingAtOnceJoins: the claim
// admits one of two concurrent accepts by the same mailed link.
func TestAcceptInvitation_OneOfTwoAccountsAcceptingAtOnceJoins(t *testing.T) {
	_, orgs, owner, newUser := mailSetup(t)
	ctx := context.Background()
	token := mailedInvitation(t, orgs, owner, "team@example.com")
	accounts := []grn.GRN{newUser("one"), newUser("two")}

	errs := make([]error, len(accounts))
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, g := range accounts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = orgs.AcceptInvitation(ctx, token, g)
		}()
	}
	close(start)
	wg.Wait()

	joined := 0
	for i, err := range errs {
		if err == nil {
			joined++
			continue
		}
		require.ErrorIs(t, err, org.ErrInvitationAccepted, "account %d", i)
	}
	assert.Equal(t, 1, joined)
	members := 0
	for _, g := range accounts {
		if _, err := orgs.GetMember(ctx, grn.Org("acme"), g); err == nil {
			members++
		}
	}
	assert.Equal(t, 1, members)
}

// TestTakeSend_BoundsEachOrganizationApart: concurrent sends past the
// bound count no more than it, and another organization's sends are
// counted apart.
func TestTakeSend_BoundsEachOrganizationApart(t *testing.T) {
	p, orgs, _, _ := mailSetup(t)
	ctx := context.Background()
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(grn.Org("other"), "Other")))
	sends := mailpg.New(p)

	var taken atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := sends.TakeSend(ctx, grn.Org("acme"), 5, time.Hour)
			assert.NoError(t, err)
			if ok {
				taken.Add(1)
			}
		}()
	}
	wg.Wait()
	assert.Equal(t, int32(5), taken.Load())

	ok, err := sends.TakeSend(ctx, grn.Org("other"), 5, time.Hour)
	require.NoError(t, err)
	assert.True(t, ok, "another organization is counted apart")
}

// TestSuppressions_KeepTheFirstCause reads back what the store keeps.
func TestSuppressions_KeepTheFirstCause(t *testing.T) {
	p := pool(t)
	ctx := context.Background()
	store := mailpg.New(p)
	h := addressHash(t, "gone@example.com")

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

func addressHash(t *testing.T, s string) mail.Hash {
	t.Helper()
	a, err := mail.ParseAddress(s)
	require.NoError(t, err)
	return mail.HashOf(a)
}
