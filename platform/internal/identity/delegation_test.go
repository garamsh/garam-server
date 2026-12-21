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

func TestIssueDelegation_RefusesAnOwnerThatIsNoPersonOrOrganizationAndAnActorThatIsNoBot(t *testing.T) {
	issuer, _, _ := fixture(t)
	_, err := issuer.IssueDelegation(delegation(ada, orgBot))
	require.NoError(t, err, "control: a person's delegation to a bot is issued")
	_, err = issuer.IssueDelegation(delegation(acme, orgBot))
	require.NoError(t, err, "control: an organization's delegation to a bot is issued")

	for name, d := range map[string]identity.Delegation{
		"a cluster as owner":      delegation(instance, orgBot),
		"a bot as owner":          delegation(personsBot, orgBot),
		"an instance as actor":    delegation(ada, instance),
		"a person as actor":       delegation(acme, ada),
		"no bot":                  delegation(ada, grn.GRN{}),
		"a malformed owner":       delegation(grn.New("ACME", "user", "ada"), orgBot),
		"an owner with a locator": delegation(grn.GRN{Organization: "root", Service: "iam", ServiceType: "user", Identifier: "ada", Locator: "x"}, orgBot),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := issuer.IssueDelegation(d)
			assert.ErrorIs(t, err, identity.ErrNotDelegable)
		})
	}
}

func TestIssueDelegation_RefusesWhatTheSignerRefuses(t *testing.T) {
	issuer, _, _ := fixture(t)
	d := delegation(ada, personsBot)
	d.Lifetime = signer.MaxDelegationLifetime + time.Second
	_, err := issuer.IssueDelegation(d)
	assert.Error(t, err, "past 600 seconds")
	d = delegation(ada, personsBot)
	d.KeyThumbprint = ""
	_, err = issuer.IssueDelegation(d)
	assert.Error(t, err, "no key to bind")
	_, err = issuer.IssueDelegation(delegation(ada, personsBot))
	assert.NoError(t, err, "control")
}
