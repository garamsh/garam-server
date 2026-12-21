package identity_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/grn"
)

// clock is a time the issuer reads and a test moves.
type clock struct{ at time.Time }

func (c *clock) now() time.Time { return c.at }

// served publishes issuer as a deployment does, the discovery document
// and the key set beneath the issuer identifier, over TLS, and answers
// the identifier and a context whose client trusts the server. The
// issuer is built by build, given the identifier, since the identifier
// is the server's address.
func served(t *testing.T, build func(issuer string) *identity.Issuer) (string, context.Context) {
	t.Helper()
	var issuer *identity.Issuer
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(issuer.Discovery())
	})
	mux.HandleFunc("GET /api"+identity.JWKSPath, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(issuer.JWKS())
	})
	server := httptest.NewTLSServer(mux)
	t.Cleanup(server.Close)
	identifier := server.URL + "/api"
	issuer = build(identifier)
	return identifier, oidc.ClientContext(context.Background(), server.Client())
}

// verifyByDiscovery verifies token for audience at now the way a
// service that knows only the issuer identifier does: an OIDC library
// reads the discovery document, then the key set it names.
func verifyByDiscovery(ctx context.Context, t *testing.T, identifier, audience, token string,
	now time.Time) (*oidc.IDToken, error) {
	t.Helper()
	provider, err := oidc.NewProvider(ctx, identifier)
	require.NoError(t, err, "the discovery document is one an OIDC library reads")
	return provider.Verifier(&oidc.Config{ClientID: audience, Now: func() time.Time { return now }}).
		Verify(ctx, token)
}

// liveSessions holds ada's CLI session, live for a day from noon.
func liveSessions() *sessions {
	return &sessions{byToken: map[string]*authn.Session{
		"cli-access": {User: ada, ID: "sid-cli", Kind: authn.SessionCLI, ExpiresAt: noon.Add(24 * time.Hour)},
	}}
}

func TestDiscovery_AnOIDCLibraryVerifiesATokenFromTheDiscoveryDocumentAlone(t *testing.T) {
	at := &clock{at: noon}
	key := newKey(t)
	identifier, ctx := served(t, func(issuer string) *identity.Issuer {
		built, err := identity.NewIssuer(issuer, key, liveSessions(), at.now)
		require.NoError(t, err)
		return built
	})
	issuer, err := identity.NewIssuer(identifier, key, liveSessions(), at.now)
	require.NoError(t, err)
	exchanged, err := issuer.Exchange(context.Background(), exchange("cli-access", identity.AudiencePolicy))
	require.NoError(t, err)

	token, err := verifyByDiscovery(ctx, t, identifier, identity.AudiencePolicy, exchanged.Token, noon.Add(time.Second))
	require.NoError(t, err)
	assert.Equal(t, identifier, token.Issuer)
	assert.Equal(t, ada.String(), token.Subject)
	assert.Equal(t, []string{identity.AudiencePolicy}, token.Audience)

	var document map[string]any
	require.NoError(t, json.Unmarshal(issuer.Discovery(), &document))
	for _, member := range []string{"issuer", "jwks_uri", "response_types_supported", "subject_types_supported",
		"id_token_signing_alg_values_supported", "claims_supported"} {
		assert.Contains(t, document, member)
	}
}

func TestDiscovery_ATokenOfAnotherAudienceIsRefused(t *testing.T) {
	at := &clock{at: noon}
	key := newKey(t)
	identifier, ctx := served(t, func(issuer string) *identity.Issuer {
		built, err := identity.NewIssuer(issuer, key, liveSessions(), at.now)
		require.NoError(t, err)
		return built
	})
	issuer, err := identity.NewIssuer(identifier, key, liveSessions(), at.now)
	require.NoError(t, err)
	exchanged, err := issuer.Exchange(context.Background(), exchange("cli-access", identity.AudiencePolicy))
	require.NoError(t, err)

	// The control: the same token verifies for its own audience.
	_, err = verifyByDiscovery(ctx, t, identifier, identity.AudiencePolicy, exchanged.Token, noon.Add(time.Second))
	require.NoError(t, err)
	_, err = verifyByDiscovery(ctx, t, identifier, identity.AudienceCodehub, exchanged.Token, noon.Add(time.Second))
	require.Error(t, err, "a token for policy is not one for codehub")

	_, active, err := issuer.Introspect(context.Background(), identity.AudienceCodehub, exchanged.Token, "")
	require.NoError(t, err)
	assert.False(t, active)
}

// TestRotation_BothKeysVerifyWhileTwoArePublishedAndTheOldIsRefusedAfter
// walks a replacement of the signing key in ADR-0334's order: the new
// key published beside the old before it signs, then the new key
// signing with the old published until a time, then that time passed.
func TestRotation_BothKeysVerifyWhileTwoArePublishedAndTheOldIsRefusedAfter(t *testing.T) {
	at := &clock{at: noon}
	oldKey, nextKey := newKey(t), newKey(t)
	until := noon.Add(time.Hour)
	build := func(signing *signer.Key, opts ...identity.Option) *identity.Issuer {
		built, err := identity.NewIssuer(issuerName, signing, liveSessions(), at.now, opts...)
		require.NoError(t, err)
		return built
	}

	// Step 1: the old key signs and the new one is published ahead of it.
	ahead := build(oldKey, identity.WithSecondKey(nextKey, time.Time{}))
	assert.ElementsMatch(t, []string{oldKey.ID(), nextKey.ID()}, kids(t, ahead.JWKS()))
	byOld, err := ahead.Exchange(context.Background(), exchange("cli-access", identity.AudiencePolicy))
	require.NoError(t, err)

	// Step 2: the new key signs, and the old is published until until.
	at.at = noon.Add(time.Minute)
	swapped := build(nextKey, identity.WithSecondKey(oldKey, until))
	byNew, err := swapped.Exchange(context.Background(), exchange("cli-access", identity.AudiencePolicy))
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{oldKey.ID(), nextKey.ID()}, kids(t, swapped.JWKS()))
	for name, token := range map[string]string{"old key": byOld.Token, "new key": byNew.Token} {
		_, active, err := swapped.Introspect(context.Background(), identity.AudiencePolicy, token, "")
		require.NoError(t, err)
		assert.True(t, active, "a token of the %s is accepted while both are published", name)
	}

	// A token of the old key still inside its lifetime when until
	// passes: only the key, not its expiry, can refuse it.
	late, err := oldKey.Sign(signer.Claims{Issuer: issuerName, Subject: ada.String(), Audience: identity.AudiencePolicy,
		IssuedAt: until.Add(-10 * time.Second), Lifetime: signer.MaxLifetime, JTI: "late", SessionID: "sid-cli"})
	require.NoError(t, err)
	at.at = until.Add(-time.Second)
	_, active, err := swapped.Introspect(context.Background(), identity.AudiencePolicy, late, "")
	require.NoError(t, err)
	assert.True(t, active, "the control: the old key's token is accepted before until")

	// Step 3: until has passed.
	at.at = until.Add(time.Second)
	assert.Equal(t, []string{nextKey.ID()}, kids(t, swapped.JWKS()))
	_, active, err = swapped.Introspect(context.Background(), identity.AudiencePolicy, late, "")
	require.NoError(t, err)
	assert.False(t, active, "the old key's token is refused once until has passed")
}

// TestRotation_AnOIDCLibraryFollowsTheReplacement verifies, from the
// discovery document alone, a token of each key while both are
// published, and refuses the old key's once its time has passed.
func TestRotation_AnOIDCLibraryFollowsTheReplacement(t *testing.T) {
	at := &clock{at: noon.Add(time.Minute)}
	oldKey, nextKey := newKey(t), newKey(t)
	until := noon.Add(time.Hour)
	identifier, ctx := served(t, func(issuer string) *identity.Issuer {
		built, err := identity.NewIssuer(issuer, nextKey, liveSessions(), at.now, identity.WithSecondKey(oldKey, until))
		require.NoError(t, err)
		return built
	})
	sign := func(key *signer.Key, issued time.Time) string {
		token, err := key.Sign(signer.Claims{Issuer: identifier, Subject: ada.String(),
			Audience: identity.AudiencePolicy, IssuedAt: issued, Lifetime: signer.MaxLifetime, JTI: key.ID()})
		require.NoError(t, err)
		return token
	}

	for name, key := range map[string]*signer.Key{"old key": oldKey, "new key": nextKey} {
		_, err := verifyByDiscovery(ctx, t, identifier, identity.AudiencePolicy, sign(key, at.at), at.at.Add(time.Second))
		assert.NoError(t, err, "a token of the %s verifies while both are published", name)
	}

	issued := until.Add(-10 * time.Second)
	at.at = until.Add(time.Second)
	_, err := verifyByDiscovery(ctx, t, identifier, identity.AudiencePolicy, sign(nextKey, issued), at.at)
	require.NoError(t, err, "the control: the new key's token of the same times verifies")
	_, err = verifyByDiscovery(ctx, t, identifier, identity.AudiencePolicy, sign(oldKey, issued), at.at)
	assert.Error(t, err, "the old key is out of the set, so its token is refused")
}

func TestNewIssuer_RefusesASecondKeyThatIsTheSigningKey(t *testing.T) {
	key := newKey(t)
	_, err := identity.NewIssuer(issuerName, key, liveSessions(), nil, identity.WithSecondKey(key, time.Time{}))
	require.ErrorIs(t, err, identity.ErrSameKey)
}

func TestClaims_OrgIsTheSubjectsOrganizationAndAPersonHasNone(t *testing.T) {
	at := &clock{at: noon}
	key := newKey(t)
	issuer, err := identity.NewIssuer(issuerName, key, liveSessions(), at.now)
	require.NoError(t, err)
	installation, err := grn.Parse("grn:acme/iam/installation/codehub")
	require.NoError(t, err)
	bot, err := grn.Parse("grn:acme/iam/bot/bot-1")
	require.NoError(t, err)

	forInstallation, err := issuer.IssueFor(installation, identity.AudiencePolicy)
	require.NoError(t, err)
	claims, err := key.Verify(forInstallation.Token, noon)
	require.NoError(t, err)
	assert.Equal(t, "acme", claims.Org)

	delegated, err := issuer.IssueDelegated(bot, installation, "deployment", time.Minute)
	require.NoError(t, err)
	claims, err = key.Verify(delegated, noon)
	require.NoError(t, err)
	assert.Equal(t, "acme", claims.Org)

	exchanged, err := issuer.Exchange(context.Background(), exchange("cli-access", identity.AudiencePolicy))
	require.NoError(t, err)
	claims, err = key.Verify(exchanged.Token, noon)
	require.NoError(t, err)
	assert.Empty(t, claims.Org, "a person is under the root owner and belongs to no one organization")
}

// kids answers the key ids a key set publishes.
func kids(t *testing.T, raw []byte) []string {
	t.Helper()
	var set struct {
		Keys []struct {
			KID string `json:"kid"`
		} `json:"keys"`
	}
	require.NoError(t, json.Unmarshal(raw, &set))
	out := make([]string, 0, len(set.Keys))
	for _, k := range set.Keys {
		out = append(out, k.KID)
	}
	return out
}

func TestDiscovery_ListsTheClaimsABotsTokenCarries(t *testing.T) {
	issuer, _, _ := fixture(t)
	var document struct {
		Claims []string `json:"claims_supported"`
	}
	require.NoError(t, json.Unmarshal(issuer.Discovery(), &document))
	assert.Subset(t, document.Claims, []string{"sub", "act", "client_id", "scope", "cnf", "org"})
}
