package identity_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const keyThumbprint = "0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4I"

var (
	acme       = grn.Org("acme")
	orgBot     = grn.New("acme", "bot", "decl-1")
	personsBot = grn.New(grn.RootOwner, "bot", "pc-1")
	instance   = grn.New("acme", "instance", "one")
	beta       = grn.Org("beta")
	// regBot is a member's desktop bot ada registered with acme, and
	// endedBot one whose registration ended.
	regBot   = grn.New("acme", "bot", "reg-1")
	endedBot = grn.New("acme", "bot", "reg-2")
	ben      = grn.New(grn.RootOwner, "user", "ben")
	carol    = grn.New(grn.RootOwner, "user", "carol")
)

// registrations holds acme's registered bots by GRN.
type registrations map[grn.GRN]*registration.Bot

func (r registrations) Get(_ context.Context, bot grn.GRN) (*registration.Bot, error) {
	if row, ok := r[bot]; ok {
		return row, nil
	}
	return nil, registration.ErrBotNotFound
}

// members holds each organization's members.
type members map[grn.GRN][]grn.GRN

func (m members) GetMember(_ context.Context, organization, user grn.GRN) (*org.Membership, error) {
	for _, member := range m[organization] {
		if member == user {
			return &org.Membership{Organization: organization, User: user}, nil
		}
	}
	return nil, org.ErrMemberNotFound
}

func (members) Erasing(context.Context, grn.GRN) (bool, error) { return false, nil }

// erasedMembers is members of organizations that are being erased.
type erasedMembers struct{ members }

func (erasedMembers) Erasing(context.Context, grn.GRN) (bool, error) { return true, nil }

// suspendedMembers is members with the users given suspended.
type suspendedMembers struct {
	members
	suspended map[grn.GRN]bool
}

func (m suspendedMembers) GetMember(ctx context.Context, organization, user grn.GRN) (*org.Membership, error) {
	got, err := m.members.GetMember(ctx, organization, user)
	if err == nil && m.suspended[user] {
		at := noon
		got.SuspendedAt = &at
	}
	return got, err
}

// placedBots is the instance each declared bot is placed on.
type placedBots map[grn.GRN]grn.GRN

func (p placedBots) BotPlace(_ context.Context, bot grn.GRN) (grn.GRN, error) {
	place, ok := p[bot]
	if !ok {
		return grn.GRN{}, errorx.New(errorx.KindNotFound, "no such bot")
	}
	return place, nil
}

// quietPlaces is the runs of places that never named one.
type quietPlaces struct{ botrun.Runs }

func (quietPlaces) Names(context.Context, botrun.Place) (bool, error) { return false, nil }

// withBots has the issuer read a person's bots from the records given
// and orgBot as declared on instance.
func withBots(r identity.Registrations, m identity.Members, b identity.BotRecords) identity.Option {
	owners, placed := identity.WithBotOwners(r, m, b), identity.WithPlacedBots(placedBots{orgBot: instance})
	return func(i *identity.Issuer) {
		owners(i)
		placed(i)
		identity.WithRuns(quietPlaces{})(i)
	}
}

// botOwnersWith is [botOwners] with off switched off and suspended
// suspended.
func botOwnersWith(off []grn.GRN, suspended ...grn.GRN) identity.Option {
	records := adasRecords()
	records.off = map[grn.GRN]bool{}
	for _, bot := range off {
		records.off[bot] = true
	}
	held := map[grn.GRN]bool{}
	for _, user := range suspended {
		held[user] = true
	}
	return withBots(registrations{
		regBot: {GRN: regBot, Organization: acme, Owner: ada, State: registration.StateActive},
	}, suspendedMembers{members: members{acme: {ada, ben}}, suspended: held}, records)
}

// botRecords holds personal bots by GRN and the bots switched off.
type botRecords struct {
	personal map[grn.GRN]grn.GRN
	off      map[grn.GRN]bool
}

func (b botRecords) GetPersonal(_ context.Context, bot grn.GRN) (botrecord.PersonalBot, error) {
	owner, ok := b.personal[bot]
	if !ok {
		return botrecord.PersonalBot{}, botrecord.ErrBotNotFound
	}
	return botrecord.PersonalBot{GRN: bot, Owner: owner}, nil
}

func (b botRecords) SwitchedOff(_ context.Context, _, bot grn.GRN) (bool, error) {
	return b.off[bot], nil
}

// adasRecords is personsBot as ada's personal bot, with nothing off.
func adasRecords() botRecords {
	return botRecords{personal: map[grn.GRN]grn.GRN{personsBot: ada}}
}

// botOwners is acme with ada and ben as members, regBot registered by
// ada and active, and endedBot registered by ada and ended.
func botOwners() identity.Option {
	return withBots(registrations{
		regBot:   {GRN: regBot, Organization: acme, Owner: ada, State: registration.StateActive},
		endedBot: {GRN: endedBot, Organization: acme, Owner: ada, State: registration.StateEnded},
	}, members{acme: {ada, ben}}, adasRecords())
}

// ownedIssuer is an issuer that reads bot owners from [botOwners].
func ownedIssuer(t *testing.T) *identity.Issuer {
	t.Helper()
	issuer, err := identity.NewIssuer(issuerName, newKey(t), liveSessions(), func() time.Time { return noon },
		botOwners())
	require.NoError(t, err)
	return issuer
}

// delegation is a person's from their desktop's session and an
// organization's from its cluster.
func delegation(owner, bot grn.GRN) identity.Delegation {
	session := "sid-cli"
	if owner.ServiceType == grn.ServiceTypeOrg {
		session = ""
	}
	return identity.Delegation{
		SessionID: session,
		Owner:     owner, Bot: bot, Audience: identity.AudienceCodehub,
		Scope: []string{"codehub:repo.read"}, ClientID: instance.String(),
		KeyThumbprint: keyThumbprint, Lifetime: signer.MaxDelegationLifetime,
	}
}

// body decodes a compact token's claims.
func body(t *testing.T, token string) map[string]any {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[1])
	require.NoError(t, err)
	out := map[string]any{}
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

func TestIssueDelegation_AServiceReadingTheIssuerSeesTheOwnerAsSub(t *testing.T) {
	at := &clock{at: noon}
	key := newKey(t)
	identifier, ctx := served(t, func(issuer string) *identity.Issuer {
		built, err := identity.NewIssuer(issuer, key, liveSessions(), at.now, botOwners())
		require.NoError(t, err)
		return built
	})
	issuer, err := identity.NewIssuer(identifier, key, liveSessions(), at.now, botOwners())
	require.NoError(t, err)
	issued, err := issuer.IssueDelegation(context.Background(), delegation(acme, orgBot))
	require.NoError(t, err)
	assert.Equal(t, 600, issued.ExpiresIn)

	token, err := verifyByDiscovery(ctx, t, identifier, identity.AudienceCodehub, issued.Token, noon.Add(time.Second))
	require.NoError(t, err)
	assert.Equal(t, acme.String(), token.Subject)
	claims := body(t, issued.Token)
	assert.Equal(t, map[string]any{"iss": identifier, "sub": orgBot.String(), "sub_profile": "ai_agent"},
		claims["act"])
	assert.Equal(t, "acme", claims["org"], "org is the organization the bot is under")
	assert.Equal(t, instance.String(), claims["client_id"])
	assert.Equal(t, "codehub:repo.read", claims["scope"])
	assert.Equal(t, map[string]any{"jkt": keyThumbprint}, claims["cnf"])
	assert.NotEmpty(t, claims["jti"])
}

func TestIssueDelegation_APersonsBotUnderTheRootOwnerNamesNoOrg(t *testing.T) {
	issuer := ownedIssuer(t)
	d := delegation(ada, personsBot)
	d.SessionID = "sid-cli"
	issued, err := issuer.IssueDelegation(context.Background(), d)
	require.NoError(t, err)
	claims := body(t, issued.Token)
	assert.Equal(t, ada.String(), claims["sub"])
	assert.Equal(t, "sid-cli", claims["sid"])
	assert.NotContains(t, claims, "org")
}

func TestIssueDelegation_TheOwnerIsTheBots(t *testing.T) {
	issuer := ownedIssuer(t)
	for name, d := range map[string]identity.Delegation{
		"a declared bot by its organization":      delegation(acme, orgBot),
		"a registered bot by the member who did":  delegation(ada, regBot),
		"a personal bot under root by its person": delegation(ada, personsBot),
	} {
		_, err := issuer.IssueDelegation(context.Background(), d)
		require.NoError(t, err, "control: %s is issued", name)
	}

	for name, d := range map[string]identity.Delegation{
		"a declared bot by another organization":    delegation(beta, orgBot),
		"a declared bot by a member":                delegation(ada, orgBot),
		"a registered bot by another member":        delegation(ben, regBot),
		"a registered bot by a non-member":          delegation(carol, regBot),
		"a registered bot by its organization":      delegation(acme, regBot),
		"a registered bot whose registration ended": delegation(ada, endedBot),
		"a personal bot by an organization":         delegation(acme, personsBot),
		"a personal bot by another person":          delegation(ben, personsBot),
		"a cluster as owner":                        delegation(instance, orgBot),
		"a bot as owner":                            delegation(personsBot, orgBot),
		"an instance as actor":                      delegation(acme, instance),
		"a person as actor":                         delegation(ada, ada),
		"no bot":                                    delegation(ada, grn.GRN{}),
		"a malformed owner":                         delegation(grn.New("ACME", "user", "ada"), personsBot),
		"an owner with a locator": delegation(grn.GRN{Organization: "root", Service: "iam",
			ServiceType: "user", Identifier: "ada", Locator: "x"}, personsBot),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := issuer.IssueDelegation(context.Background(), d)
			require.ErrorIs(t, err, identity.ErrNotDelegable)
			assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "%v", err)
		})
	}
}

func TestIssueDelegation_ARegistrantWhoLeftTheOrganizationIsRefused(t *testing.T) {
	issuer, err := identity.NewIssuer(issuerName, newKey(t), liveSessions(), func() time.Time { return noon },
		withBots(registrations{
			regBot: {GRN: regBot, Organization: acme, Owner: carol, State: registration.StateActive},
		}, members{acme: {ada}}, adasRecords()))
	require.NoError(t, err)
	_, err = issuer.IssueDelegation(context.Background(), delegation(carol, regBot))
	require.ErrorIs(t, err, identity.ErrNotDelegable, "the record names carol, who is no member")
}

// A bot of an organization being erased gets no new token, and a bot of
// no organization is not asked about one.
func TestIssueDelegation_ABotOfAnOrganizationBeingErasedIsRefused(t *testing.T) {
	issuer, err := identity.NewIssuer(issuerName, newKey(t), liveSessions(), func() time.Time { return noon },
		withBots(registrations{
			regBot: {GRN: regBot, Organization: acme, Owner: ada, State: registration.StateActive},
		}, erasedMembers{members{acme: {ada}}}, adasRecords()))
	require.NoError(t, err)
	for name, d := range map[string]identity.Delegation{
		"a declared bot":   delegation(acme, orgBot),
		"a registered bot": delegation(ada, regBot),
	} {
		_, err := issuer.IssueDelegation(context.Background(), d)
		assert.ErrorIs(t, err, pgxerr.ErrOrgDeleting, name)
	}
	_, err = issuer.IssueDelegation(context.Background(), delegation(ada, personsBot))
	assert.NoError(t, err, "control: ada's own bot")
}

func TestIssueDelegation_AnIssuerThatReadsNoOwnersIssuesNoBot(t *testing.T) {
	issuer, _, _ := fixture(t)
	for _, d := range []identity.Delegation{delegation(acme, orgBot), delegation(ada, personsBot)} {
		_, err := issuer.IssueDelegation(context.Background(), d)
		assert.True(t, errorx.IsKind(err, errorx.KindFailedPrecondition), "%v", err)
	}
	_, err := ownedIssuer(t).IssueDelegation(context.Background(), delegation(ada, personsBot))
	assert.NoError(t, err, "control: an issuer reading owners issues ada's bot")
}

// TestIssueDelegation_ABotSwitchedOffIsRefusedWhoeverOwnsIt holds
// ADR-0362 decision 9 at the issuer: a switched-off bot of each kind is
// refused, and switched on it is issued.
func TestIssueDelegation_ABotSwitchedOffIsRefusedWhoeverOwnsIt(t *testing.T) {
	records := adasRecords()
	records.off = map[grn.GRN]bool{}
	issuer, err := identity.NewIssuer(issuerName, newKey(t), liveSessions(), func() time.Time { return noon },
		withBots(registrations{
			regBot: {GRN: regBot, Organization: acme, Owner: ada, State: registration.StateActive},
		}, members{acme: {ada}}, records))
	require.NoError(t, err)
	for name, d := range map[string]identity.Delegation{
		"a declared bot":   delegation(acme, orgBot),
		"a registered bot": delegation(ada, regBot),
		"a personal bot":   delegation(ada, personsBot),
	} {
		_, err := issuer.IssueDelegation(context.Background(), d)
		require.NoError(t, err, "control: %s switched on", name)
		records.off[d.Bot] = true
		_, err = issuer.IssueDelegation(context.Background(), d)
		assert.ErrorIs(t, err, identity.ErrBotSwitchedOff, name)
		delete(records.off, d.Bot)
	}
}

func TestIssueDelegation_IssuesForTheAudienceTheCallerDecides(t *testing.T) {
	issuer := ownedIssuer(t)
	d := delegation(ada, personsBot)
	d.Audience = "https://tracker.example"
	_, err := issuer.IssueDelegation(context.Background(), d)
	assert.NoError(t, err, "a deployment's audience is the caller's to decide")
	d.Audience = ""
	_, err = issuer.IssueDelegation(context.Background(), d)
	assert.Error(t, err, "a token for no audience is refused")
}

func TestIssueDelegation_RefusesWhatTheSignerRefuses(t *testing.T) {
	issuer := ownedIssuer(t)
	_, err := issuer.IssueDelegation(context.Background(), delegation(ada, personsBot))
	require.NoError(t, err, "control: a whole delegation is issued")

	nested := func(depth int) *signer.Actor {
		var chain *signer.Actor
		for range depth {
			chain = &signer.Actor{Issuer: issuerName, Subject: personsBot.String(), Actor: chain}
		}
		return chain
	}
	for name, mutate := range map[string]func(*identity.Delegation){
		"past 600 seconds":           func(d *identity.Delegation) { d.Lifetime = signer.MaxDelegationLifetime + time.Second },
		"no key to bind":             func(d *identity.Delegation) { d.KeyThumbprint = "" },
		"a key with trailing bits":   func(d *identity.Delegation) { d.KeyThumbprint = keyThumbprint[:42] + "J" },
		"no scope":                   func(d *identity.Delegation) { d.Scope = nil },
		"a scope token with a space": func(d *identity.Delegation) { d.Scope = []string{"codehub:repo.read x"} },
		"act five deep":              func(d *identity.Delegation) { d.PriorActor = nested(signer.MaxActorDepth) },
		"a nested actor with no iss": func(d *identity.Delegation) { d.PriorActor = &signer.Actor{Subject: "x"} },
		"a nested actor with no sub": func(d *identity.Delegation) { d.PriorActor = &signer.Actor{Issuer: "x"} },
	} {
		t.Run(name, func(t *testing.T) {
			d := delegation(ada, personsBot)
			mutate(&d)
			_, err := issuer.IssueDelegation(context.Background(), d)
			require.Error(t, err)
			assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "%v", err)
		})
	}
	d := delegation(ada, personsBot)
	d.PriorActor = nested(signer.MaxActorDepth - 1)
	_, err = issuer.IssueDelegation(context.Background(), d)
	assert.NoError(t, err, "control: four deep is issued")
}

// TestOwner_IsReadFromTheRecordsOfItsPath holds ADR-0362 decision 1 as
// the exchanges read it: a registered bot's owner is the member who
// registered it, a declared bot's its organization at the instance it
// is placed on, and each other case is refused.
func TestOwner_IsReadFromTheRecordsOfItsPath(t *testing.T) {
	issuer, err := identity.NewIssuer(issuerName, newKey(t), liveSessions(), func() time.Time { return noon },
		withBots(registrations{
			regBot:   {GRN: regBot, Organization: acme, Owner: ada, State: registration.StateActive},
			endedBot: {GRN: endedBot, Organization: acme, Owner: ada, State: registration.StateEnded},
			leftBot:  {GRN: leftBot, Organization: acme, Owner: carol, State: registration.StateActive},
			movedBot: {GRN: movedBot, Organization: beta, Owner: ada, State: registration.StateActive},
		}, members{acme: {ada, ben}}, adasRecords()))
	require.NoError(t, err)
	ctx := context.Background()

	owner, err := issuer.RegisteredOwner(ctx, regBot)
	require.NoError(t, err)
	assert.Equal(t, ada, owner, "the registrant, still a member")
	owner, err = issuer.DeclaredOwner(ctx, instance, orgBot)
	require.NoError(t, err)
	assert.Equal(t, acme, owner, "a declared bot is its organization's")
	owner, err = issuer.RegisteredOwner(ctx, personsBot)
	require.NoError(t, err)
	assert.Equal(t, ada, owner, "a personal bot is the person its record names")

	for name, bot := range map[string]grn.GRN{
		"a registrant who left":         leftBot,
		"a registration that ended":     endedBot,
		"another organization's record": movedBot,
		"a personal bot with no record": grn.New(grn.RootOwner, "bot", "pb-gone"),
		"a declared bot":                orgBot,
		"no bot":                        instance,
	} {
		_, err := issuer.RegisteredOwner(ctx, bot)
		assert.ErrorIs(t, err, identity.ErrNotDelegable, name)
	}

	for name, asked := range map[string]struct{ device, bot grn.GRN }{
		"a registered bot":                {instance, regBot},
		"a personal bot":                  {instance, personsBot},
		"a bot placed on another cluster": {grn.New("acme", "instance", "two"), orgBot},
		"a bot no declaration places":     {instance, grn.New("acme", "bot", "decl-2")},
		"no bot":                          {instance, instance},
	} {
		_, err := issuer.DeclaredOwner(ctx, asked.device, asked.bot)
		assert.ErrorIs(t, err, identity.ErrNotDelegable, name)
	}

	bare, _, _ := fixture(t)
	_, err = bare.DeclaredOwner(ctx, instance, orgBot)
	assert.True(t, errorx.IsKind(err, errorx.KindFailedPrecondition), "an issuer reading no owners: %v", err)
}

var (
	// leftBot is registered by carol, who is no member of acme, and
	// movedBot is a record of beta under acme's name.
	leftBot  = grn.New("acme", "bot", "reg-3")
	movedBot = grn.New("acme", "bot", "reg-4")
)

func TestIntrospect_ABoundTokenIsActiveOnlyBesideAProofOfItsKey(t *testing.T) {
	issuer := ownedIssuer(t)
	d := delegation(ada, personsBot)
	d.SessionID = "sid-cli"
	bound, err := issuer.IssueDelegation(context.Background(), d)
	require.NoError(t, err)
	claims, active, err := issuer.Introspect(context.Background(), identity.AudienceCodehub, bound.Token, keyThumbprint)
	require.NoError(t, err)
	require.True(t, active, "control: the bound key's proof makes it active")
	assert.Equal(t, ada.String(), claims.Subject)

	for name, proof := range map[string]string{"no proof": "", "a proof of another key": otherThumbprint} {
		_, active, err := issuer.Introspect(context.Background(), identity.AudienceCodehub, bound.Token, proof)
		require.NoError(t, err)
		assert.False(t, active, name)
	}

	bearer, err := issuer.Exchange(context.Background(), exchange("cli-access", identity.AudienceCodehub))
	require.NoError(t, err)
	_, active, err = issuer.Introspect(context.Background(), identity.AudienceCodehub, bearer.Token, "")
	require.NoError(t, err)
	require.True(t, active, "control: a bearer token without a proof is active")
	_, active, err = issuer.Introspect(context.Background(), identity.AudienceCodehub, bearer.Token, keyThumbprint)
	require.NoError(t, err)
	assert.False(t, active, "a bearer token is not taken as bound")
}

const otherThumbprint = "NzbLsXh8uDCcd-6MNwXF4W_7noWXFZAfHkxZsRGC9Xs"

// TestIssueDelegation_ASuspendedOwnerIsRefusedAndResumedIsIssued holds
// ADR-0366 at the issuer: the member who registered a bot is not its
// owner while suspended, and is again once resumed.
func TestIssueDelegation_ASuspendedOwnerIsRefusedAndResumedIsIssued(t *testing.T) {
	for name, tc := range map[string]struct {
		opt  identity.Option
		want error
	}{
		"suspended": {botOwnersWith(nil, ada), identity.ErrNotDelegable},
		"resumed":   {botOwnersWith(nil), nil},
		"another":   {botOwnersWith(nil, ben), nil},
	} {
		issuer, err := identity.NewIssuer(issuerName, newKey(t), liveSessions(), func() time.Time { return noon }, tc.opt)
		require.NoError(t, err)
		_, err = issuer.IssueDelegation(context.Background(), delegation(ada, regBot))
		if tc.want == nil {
			assert.NoError(t, err, name)
		} else {
			assert.ErrorIs(t, err, tc.want, name)
		}
		_, err = issuer.RegisteredOwner(context.Background(), regBot)
		assert.Equal(t, tc.want == nil, err == nil, name)
	}
}
