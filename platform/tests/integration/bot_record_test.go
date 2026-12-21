package integration_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/identity"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

func createPerson(t *testing.T, s *userpg.Store, subject string) grn.GRN {
	t.Helper()
	g := grn.New(grn.RootOwner, user.ServiceType, subject)
	require.NoError(t, s.Create(context.Background(), user.New(g, subject)))
	return g
}

func declarePersonal(t *testing.T, s botrecord.Store, owner grn.GRN, name string) botrecord.PersonalBot {
	t.Helper()
	b, err := botrecord.DeclarePersonal(context.Background(), s, owner, name)
	require.NoError(t, err)
	return b
}

// TestBotRecord_APersonsBotsAreTheirsAlone holds the personal record of
// ADR-0362 decision 1 at the store: a person's bot is read back with
// its owner, another person reads, switches and deletes none of it, a
// person holds botrecord.MaxPersonalBots, and a person who is deleted
// takes their bots with them.
func TestBotRecord_APersonsBotsAreTheirsAlone(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	users := userpg.New(p)
	s := botrecordpg.New(p)
	ada, ben := createPerson(t, users, "ada"), createPerson(t, users, "ben")

	b := declarePersonal(t, s, ada, "Reviewer")
	assert.Equal(t, ada, b.Owner)
	got, err := s.GetPersonal(ctx, b.GRN)
	require.NoError(t, err)
	assert.Equal(t, ada, got.Owner)
	assert.Equal(t, "Reviewer", got.Name)
	assert.Nil(t, got.SwitchedOffAt)

	listed, err := s.ListPersonal(ctx, ben)
	require.NoError(t, err)
	assert.Empty(t, listed, "another person lists none of it")
	_, err = s.SwitchPersonal(ctx, ben, b.GRN, true)
	assert.ErrorIs(t, err, botrecord.ErrBotNotFound, "another person switches none of it")
	assert.ErrorIs(t, s.DeletePersonal(ctx, ben, b.GRN), botrecord.ErrBotNotFound, "nor deletes it")

	off, err := s.SwitchPersonal(ctx, ada, b.GRN, true)
	require.NoError(t, err)
	require.NotNil(t, off.SwitchedOffAt)
	again, err := s.SwitchPersonal(ctx, ada, b.GRN, true)
	require.NoError(t, err)
	assert.Equal(t, off.SwitchedOffAt.UTC(), again.SwitchedOffAt.UTC(), "a repeat keeps when it was first switched off")
	switched, err := s.SwitchedOff(ctx, b.GRN)
	require.NoError(t, err)
	assert.True(t, switched)
	on, err := s.SwitchPersonal(ctx, ada, b.GRN, false)
	require.NoError(t, err)
	assert.Nil(t, on.SwitchedOffAt)
	switched, err = s.SwitchedOff(ctx, b.GRN)
	require.NoError(t, err)
	assert.False(t, switched)

	for i := 1; i < botrecord.MaxPersonalBots; i++ {
		declarePersonal(t, s, ada, "bot "+strconv.Itoa(i))
	}
	_, err = botrecord.DeclarePersonal(ctx, s, ada, "one more")
	assert.ErrorIs(t, err, botrecord.ErrTooManyBots)
	declarePersonal(t, s, ben, "Ben's")

	require.NoError(t, s.DeletePersonal(ctx, ada, b.GRN))
	_, err = s.GetPersonal(ctx, b.GRN)
	assert.ErrorIs(t, err, botrecord.ErrBotNotFound)

	require.NoError(t, users.Delete(ctx, ada))
	assert.Equal(t, 0, countRows(t, p, "SELECT count(*) FROM personal_bots WHERE owner_grn = $1", ada.String()),
		"a deleted person's bots go with them")
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM personal_bots WHERE owner_grn = $1", ben.String()))
	_, err = botrecord.DeclarePersonal(ctx, s, ada, "after")
	assert.ErrorIs(t, err, botrecord.ErrBotNotFound, "a deleted person declares none")
}

// TestBotRecord_AnOrganizationsBotSwitchIsKeptUntilUndone holds the
// one-bot switch of ADR-0362 decision 9 at the store: a repeat keeps
// when it was first switched off, switching on clears it, and the
// organization's deletion takes its switches with it.
func TestBotRecord_AnOrganizationsBotSwitchIsKeptUntilUndone(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	createOrgs(t, p, "acme")
	s := botrecordpg.New(p)
	reviewer := scopedGRN("acme", botrecord.ServiceType, "reviewer")

	sw, err := s.SwitchOf(ctx, reviewer)
	require.NoError(t, err)
	assert.Nil(t, sw.SwitchedOffAt)
	first, err := s.SetSwitch(ctx, reviewer, true)
	require.NoError(t, err)
	require.NotNil(t, first.SwitchedOffAt)
	again, err := s.SetSwitch(ctx, reviewer, true)
	require.NoError(t, err)
	assert.Equal(t, first.SwitchedOffAt.UTC(), again.SwitchedOffAt.UTC())
	off, err := s.SwitchedOff(ctx, reviewer)
	require.NoError(t, err)
	assert.True(t, off)

	on, err := s.SetSwitch(ctx, reviewer, false)
	require.NoError(t, err)
	assert.Nil(t, on.SwitchedOffAt)
	off, err = s.SwitchedOff(ctx, reviewer)
	require.NoError(t, err)
	assert.False(t, off)

	_, err = s.SetSwitch(ctx, reviewer, true)
	require.NoError(t, err)
	require.NoError(t, orgpg.New(p).DeleteOrg(ctx, orgRootGRN("acme")))
	assert.Equal(t, 0, countRows(t, p, "SELECT count(*) FROM bot_switch_offs"), "a deleted organization's switches go with it")
}

// TestBotRecord_TheIssuerRefusesWhatTheRecordsRefuse holds the
// exchange's refusals of the S4 row on garam's own stores: a declared
// bot is its organization's and a personal one its person's, a bot
// switched off of either kind is refused, and a deleted person's bot
// is no bot's.
func TestBotRecord_TheIssuerRefusesWhatTheRecordsRefuse(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	createOrgs(t, p, "acme")
	users := userpg.New(p)
	s := botrecordpg.New(p)
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	key, err := signer.ParseKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	require.NoError(t, err)
	issuer, err := identity.NewIssuer(issuerURL, key, authnpg.NewSessionStore(p), nil,
		identity.WithBotOwners(registrationpg.New(p), orgpg.New(p), s))
	require.NoError(t, err)

	declared := scopedGRN("acme", botrecord.ServiceType, "reviewer")
	ada := createPerson(t, users, "ada")
	personal := declarePersonal(t, s, ada, "Reviewer").GRN

	owner, err := issuer.OwnerOf(ctx, declared)
	require.NoError(t, err)
	assert.Equal(t, orgRootGRN("acme"), owner, "a declared bot's owner is its organization")
	owner, err = issuer.OwnerOf(ctx, personal)
	require.NoError(t, err)
	assert.Equal(t, ada, owner, "a personal bot's owner is its person")

	_, err = s.SetSwitch(ctx, declared, true)
	require.NoError(t, err)
	_, err = issuer.OwnerOf(ctx, declared)
	assert.ErrorIs(t, err, identity.ErrBotSwitchedOff)
	_, err = s.SwitchPersonal(ctx, ada, personal, true)
	require.NoError(t, err)
	_, err = issuer.OwnerOf(ctx, personal)
	assert.ErrorIs(t, err, identity.ErrBotSwitchedOff)

	_, err = s.SwitchPersonal(ctx, ada, personal, false)
	require.NoError(t, err)
	_, err = issuer.OwnerOf(ctx, personal)
	require.NoError(t, err, "switched back on, it is answered again")
	require.NoError(t, users.Delete(ctx, ada))
	_, err = issuer.OwnerOf(ctx, personal)
	assert.ErrorIs(t, err, identity.ErrNotDelegable, "a deleted person's bot is no bot's")
}
