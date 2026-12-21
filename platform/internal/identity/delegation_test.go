package identity_test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/identity"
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
)

func delegation(owner, bot grn.GRN) identity.Delegation {
	return identity.Delegation{
		Owner: owner, Bot: bot, Audience: identity.AudienceCodehub,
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
		built, err := identity.NewIssuer(issuer, key, liveSessions(), at.now)
		require.NoError(t, err)
		return built
	})
	issuer, err := identity.NewIssuer(identifier, key, liveSessions(), at.now)
	require.NoError(t, err)
	issued, err := issuer.IssueDelegation(delegation(acme, orgBot))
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
	issuer, _, _ := fixture(t)
	d := delegation(ada, personsBot)
	d.SessionID = "sid-cli"
	issued, err := issuer.IssueDelegation(d)
	require.NoError(t, err)
	claims := body(t, issued.Token)
	assert.Equal(t, ada.String(), claims["sub"])
	assert.Equal(t, "sid-cli", claims["sid"])
	assert.NotContains(t, claims, "org")
}

func TestIssueDelegation_TheOwnerIsTheOneTheBotsScopeAdmits(t *testing.T) {
	issuer, _, _ := fixture(t)
	_, err := issuer.IssueDelegation(delegation(acme, orgBot))
	require.NoError(t, err, "control: an organization's bot is delegated by that organization")
	_, err = issuer.IssueDelegation(delegation(ada, personsBot))
	require.NoError(t, err, "control: a personal bot is delegated by a person")

	beta := grn.Org("beta")
	for name, d := range map[string]identity.Delegation{
		"another organization owning an organization's bot": delegation(beta, orgBot),
		"a person owning an organization's bot":             delegation(ada, orgBot),
		"an organization owning a personal bot":             delegation(acme, personsBot),
		"a cluster as owner":                                delegation(instance, orgBot),
		"a bot as owner":                                    delegation(personsBot, orgBot),
		"an instance as actor":                              delegation(acme, instance),
		"a person as actor":                                 delegation(ada, ada),
		"no bot":                                            delegation(ada, grn.GRN{}),
		"a malformed owner":                                 delegation(grn.New("ACME", "user", "ada"), personsBot),
		"an owner with a locator": delegation(grn.GRN{Organization: "root", Service: "iam",
			ServiceType: "user", Identifier: "ada", Locator: "x"}, personsBot),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := issuer.IssueDelegation(d)
			require.ErrorIs(t, err, identity.ErrNotDelegable)
			assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "%v", err)
		})
	}
}

func TestIssueDelegation_RefusesAnAudienceOutsideTheList(t *testing.T) {
	issuer, _, _ := fixture(t)
	d := delegation(ada, personsBot)
	d.Audience = "elsewhere"
	_, err := issuer.IssueDelegation(d)
	require.ErrorIs(t, err, identity.ErrInvalidTarget)
	d.Audience = identity.AudiencePolicy
	_, err = issuer.IssueDelegation(d)
	assert.NoError(t, err, "control: an audience on the list is issued")
}

func TestIssueDelegation_RefusesWhatTheSignerRefuses(t *testing.T) {
	issuer, _, _ := fixture(t)
	_, err := issuer.IssueDelegation(delegation(ada, personsBot))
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
			_, err := issuer.IssueDelegation(d)
			require.Error(t, err)
			assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "%v", err)
		})
	}
	d := delegation(ada, personsBot)
	d.PriorActor = nested(signer.MaxActorDepth - 1)
	_, err = issuer.IssueDelegation(d)
	assert.NoError(t, err, "control: four deep is issued")
}
