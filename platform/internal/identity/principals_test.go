package identity_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	introspectURL = "https://machine.garam.test/oauth/introspect"
	tokenURL      = "https://machine.garam.test/oauth/token"
	jtiA          = "Zk9yLWEtdGVzdC0xMjgtYml0cw"
	jtiB          = "Zk9yLWItdGVzdC0xMjgtYml0cw"
	jtiC          = "Zk9yLWMtdGVzdC0xMjgtYml0cw"
	jtiD          = "Zk9yLWQtdGVzdC0xMjgtYml0cw"
)

const (
	billingSlug = "billing"
	codehubSlug = "codehub"
)

var (
	billingID = grn.New("acme", "installation", billingSlug)
	codehubID = grn.New("acme", "installation", codehubSlug)
)

func rsaKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	private, err := rsa.GenerateKey(rand.Reader, operator.MinKeyBits)
	require.NoError(t, err)
	return private
}

func publicKeyOf(t *testing.T, private *rsa.PrivateKey) operator.Key {
	t.Helper()
	kid, err := operator.Thumbprint(&private.PublicKey)
	require.NoError(t, err)
	return operator.Key{KID: kid, Algorithm: operator.KeyAlgorithm, Public: &private.PublicKey}
}

// keysFile is the service keys file naming each public key as the
// service's.
func keysFile(t *testing.T, sets map[string][]*rsa.PrivateKey) []byte {
	t.Helper()
	file := map[string]jose.JSONWebKeySet{}
	for service, privates := range sets {
		var set jose.JSONWebKeySet
		for _, private := range privates {
			set.Keys = append(set.Keys, jose.JSONWebKey{Key: &private.PublicKey, Algorithm: "RS256", Use: "sig"})
		}
		file[service] = set
	}
	raw, err := json.Marshal(file)
	require.NoError(t, err)
	return raw
}

// assertion signs the client assertion RFC 10070 §4 gives a service
// principal: typ client-authentication+jwt, aud the issuer identifier.
func assertion(t *testing.T, private *rsa.PrivateKey, principal grn.GRN, jti string) string {
	t.Helper()
	return assertionAs(t, private, principal, operator.TypeClientAuth, issuerName, jti)
}

// assertionAs signs a client assertion as principal under header typ,
// naming aud as its audience.
func assertionAs(t *testing.T, private *rsa.PrivateKey, principal grn.GRN, typ, aud, jti string) string {
	t.Helper()
	kid, err := operator.Thumbprint(&private.PublicKey)
	require.NoError(t, err)
	signing, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: private},
		(&jose.SignerOptions{}).WithType(jose.ContentType(typ)).WithHeader("kid", kid))
	require.NoError(t, err)
	client := principal.String()
	payload, err := json.Marshal(map[string]any{
		"iss": client, "sub": client, "aud": aud,
		"iat": noon.Unix(), "exp": noon.Add(time.Minute).Unix(), "jti": jti,
	})
	require.NoError(t, err)
	object, err := signing.Sign(payload)
	require.NoError(t, err)
	compact, err := object.CompactSerialize()
	require.NoError(t, err)
	return compact
}

// admitter records what it was asked to admit and answers err. An
// audience outside listed, and an introspection where introspects is
// false, are refused as the store refuses them.
type admitter struct {
	admitted    []grn.GRN
	err         error
	listed      []string
	introspects bool
}

func (a *admitter) AdmitInstallation(_ context.Context, installation grn.GRN, audience string, _ operator.VerifiedAssertion) error {
	if !slices.Contains(a.listed, audience) {
		return identity.ErrAudienceNotListed
	}
	a.admitted = append(a.admitted, installation)
	return a.err
}

func (a *admitter) AdmitIntrospector(_ context.Context, installation grn.GRN, _ operator.VerifiedAssertion) error {
	if !a.introspects {
		return identity.ErrIntrospectionNotHeld
	}
	a.admitted = append(a.admitted, installation)
	return a.err
}

// listing is an admitter of installations whose app lists the policy
// service and introspects.
func listing() *admitter {
	return &admitter{listed: []string{identity.AudiencePolicy}, introspects: true}
}

// authenticate presents assertion on route as client.
func authenticate(p *identity.Principals, route identity.Route, source, client, assertion string) (identity.Principal, error) {
	if route == identity.RouteIntrospect {
		return p.AuthenticateIntrospector(context.Background(), source, client, assertion)
	}
	if _, err := p.AdmitExchange(context.Background(), source, client); err != nil {
		return identity.Principal{}, err
	}
	return p.AuthenticateInstallation(context.Background(), client, identity.AudiencePolicy, assertion)
}

func principalsOf(keys identity.ServiceKeys, a identity.Admitter) *identity.Principals {
	return principalsFrom(identity.FixedKeys(keys), a)
}

func principalsFrom(keys identity.KeySource, a identity.Admitter) *identity.Principals {
	return identity.NewPrincipals(identity.PrincipalsConfig{
		Keys: keys, Issuer: issuerName,
		Admitter: a, Now: func() time.Time { return noon },
	})
}

func TestPrincipals_AuthenticateAnIntrospectorByItsAppsKeyOnce(t *testing.T) {
	private := rsaKey(t)
	store := listing()
	principals := principalsOf(identity.ServiceKeys{codehubSlug: {publicKeyOf(t, private)}}, store)

	got, err := authenticate(principals, identity.RouteIntrospect, "10.0.0.1",
		codehubID.String(), assertion(t, private, codehubID, jtiA))
	require.NoError(t, err)
	assert.Equal(t, identity.Principal{GRN: codehubID, Service: codehubSlug}, got)
	assert.Equal(t, []grn.GRN{codehubID}, store.admitted)

	store.introspects = false
	_, err = authenticate(principals, identity.RouteIntrospect, "10.0.0.1",
		codehubID.String(), assertion(t, private, codehubID, jtiB))
	assert.ErrorIs(t, err, identity.ErrIntrospectionNotHeld)
}

// TestPrincipals_RefuseTheRouteURLAsAudience holds that an
// installation's assertion naming the URL of the route it is presented
// at, under typ JWT, is refused where no token endpoint is configured,
// on each route, and is not admitted. The issuer form signed by the
// same key is the control.
func TestPrincipals_RefuseTheRouteURLAsAudience(t *testing.T) {
	private := rsaKey(t)
	store := listing()
	principals := principalsOf(identity.ServiceKeys{billingSlug: {publicKeyOf(t, private)}}, store)
	ask := func(route identity.Route, assertion string) error {
		_, err := authenticate(principals, route, "10.0.0.1", billingID.String(), assertion)
		return err
	}

	require.NoError(t, ask(identity.RouteExchange, assertion(t, private, billingID, jtiA)),
		"the control: the issuer form on the exchange route")
	require.NoError(t, ask(identity.RouteIntrospect, assertion(t, private, billingID, jtiB)),
		"the control: the issuer form on the introspection route")
	admitted := len(store.admitted)

	assert.ErrorIs(t, ask(identity.RouteExchange, assertionAs(t, private, billingID, operator.TypeJWT, tokenURL, jtiC)),
		operator.ErrClientInvalid, "the token URL on the exchange route")
	assert.ErrorIs(t, ask(identity.RouteIntrospect, assertionAs(t, private, billingID, operator.TypeJWT, introspectURL, jtiD)),
		operator.ErrClientInvalid, "the introspection URL on the introspection route")
	assert.Len(t, store.admitted, admitted, "a refused assertion is not admitted")
}

func TestPrincipals_AnswerWhatTheStoreRefuses(t *testing.T) {
	private := rsaKey(t)
	store := &admitter{err: operator.ErrClientInvalid, listed: []string{identity.AudiencePolicy}}
	principals := principalsOf(identity.ServiceKeys{billingSlug: {publicKeyOf(t, private)}}, store)

	_, err := authenticate(principals, identity.RouteExchange, "10.0.0.1",
		billingID.String(), assertion(t, private, billingID, jtiA))
	assert.ErrorIs(t, err, operator.ErrClientInvalid, "a replay, a revoked installation or an untimely assertion")
	assert.Equal(t, []grn.GRN{billingID}, store.admitted)
}

func TestPrincipals_BoundEachSourceOnEachRoute(t *testing.T) {
	private := rsaKey(t)
	principals := principalsOf(identity.ServiceKeys{billingSlug: {publicKeyOf(t, private)}}, listing())
	ask := func(route identity.Route, source string) error {
		_, err := authenticate(principals, route, source, billingID.String(), assertion(t, private, billingID, jtiA))
		return err
	}

	for range operator.ExchangesPerSource {
		require.NoError(t, ask(identity.RouteIntrospect, "10.0.0.1"))
	}
	var exceeded *operator.Exceeded
	assert.ErrorAs(t, ask(identity.RouteIntrospect, "10.0.0.1"), &exceeded, "past the bound the source is refused")
	assert.NoError(t, ask(identity.RouteIntrospect, "10.0.0.2"), "another source is not held back")
	assert.NoError(t, ask(identity.RouteExchange, "10.0.0.1"), "nor is the same source on the other route")
}

// TestPrincipals_ReadTheKeysFileOnEveryAuthentication holds ADR-0129
// item 2: replacing the file takes effect on the next exchange, with
// no restart; a file that is gone or no longer parses refuses every
// principal as unavailable, not as a bad client.
func TestPrincipals_ReadTheKeysFileOnEveryAuthentication(t *testing.T) {
	removed, added := rsaKey(t), rsaKey(t)
	path := filepath.Join(t.TempDir(), "keys.json")
	write := func(raw []byte) { require.NoError(t, os.WriteFile(path, raw, 0o600)) }
	principals := principalsFrom(identity.KeysFile(path), listing())
	ask := func(private *rsa.PrivateKey, jti string) error {
		_, err := authenticate(principals, identity.RouteExchange, "10.0.0.1",
			billingID.String(), assertion(t, private, billingID, jti))
		return err
	}

	write(keysFile(t, map[string][]*rsa.PrivateKey{billingSlug: {removed}}))
	require.NoError(t, ask(removed, jtiA))
	assert.ErrorIs(t, ask(added, jtiA), operator.ErrClientInvalid, "a key not yet in the file")

	write(keysFile(t, map[string][]*rsa.PrivateKey{billingSlug: {added}}))
	assert.ErrorIs(t, ask(removed, jtiB), operator.ErrClientInvalid, "the removed key is refused at once")
	assert.NoError(t, ask(added, jtiB), "the added key is admitted at once")

	for name, raw := range map[string][]byte{"not parsing": []byte("x"), "a name that is not a slug": keysFile(t, map[string][]*rsa.PrivateKey{"Not A Slug": {added}})} {
		write(raw)
		err := ask(added, jtiA)
		assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err), name)
		assert.NotErrorIs(t, err, operator.ErrClientInvalid, name)
	}
	require.NoError(t, os.Remove(path))
	err := ask(added, jtiA)
	assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err), "a file that is gone")
	assert.NotErrorIs(t, err, operator.ErrClientInvalid)
}

func TestParseServiceKeys(t *testing.T) {
	a, b, c := rsaKey(t), rsaKey(t), rsaKey(t)

	keys, err := identity.ParseServiceKeys(keysFile(t, map[string][]*rsa.PrivateKey{billingSlug: {a, b}}))
	require.NoError(t, err)
	assert.Equal(t, []operator.Key{publicKeyOf(t, a), publicKeyOf(t, b)}, keys[billingSlug],
		"the kid is the key's thumbprint, at most two keys")

	both, err := identity.ParseServiceKeys(keysFile(t, map[string][]*rsa.PrivateKey{
		billingSlug: {a}, codehubSlug: {b},
	}))
	require.NoError(t, err)
	assert.Equal(t, []operator.Key{publicKeyOf(t, b)}, both[codehubSlug], "codehub holds its own key set")
	assert.Equal(t, []operator.Key{publicKeyOf(t, a)}, both[billingSlug])

	apps, err := identity.ParseServiceKeys(keysFile(t, map[string][]*rsa.PrivateKey{"deployer": {c}}))
	require.NoError(t, err)
	assert.Equal(t, []operator.Key{publicKeyOf(t, c)}, apps["deployer"], "a platform app's set, by its slug")

	for name, raw := range map[string][]byte{
		"not JSON":                    []byte("x"),
		"a name that is not a slug":   keysFile(t, map[string][]*rsa.PrivateKey{"Not A Slug": {a}}),
		"three keys of one service":   keysFile(t, map[string][]*rsa.PrivateKey{billingSlug: {a, b, c}}),
		"three keys of codehub":       keysFile(t, map[string][]*rsa.PrivateKey{codehubSlug: {a, b, c}}),
		"a private key":               []byte(`{"billing":{"keys":[` + privateJWK(t, a) + `]}}`),
		"a key that is not RSA":       []byte(`{"billing":{"keys":[{"kty":"oct","k":"AAAA"}]}}`),
		"a set that is not an object": []byte(`{"billing":[]}`),
	} {
		_, err := identity.ParseServiceKeys(raw)
		assert.Error(t, err, name)
	}
}

func privateJWK(t *testing.T, private *rsa.PrivateKey) string {
	t.Helper()
	raw, err := json.Marshal(jose.JSONWebKey{Key: private, Algorithm: "RS256", Use: "sig"})
	require.NoError(t, err)
	return string(raw)
}

// deployerInstallation is acme's installation of the platform app
// deployer, whose keys the file holds under its slug.
var deployerInstallation = grn.New("acme", "installation", "deployer")

// TestPrincipals_AuthenticateAnInstallationByItsAppsKey holds ADR-0192
// decision 5's app key: an assertion signed by a key the file holds
// under the app's slug, `iss` and `sub` the installation, proves the
// installation, for an audience its app lists.
func TestPrincipals_AuthenticateAnInstallationByItsAppsKey(t *testing.T) {
	private := rsaKey(t)
	store := &admitter{listed: []string{identity.AudiencePolicy}}
	principals := principalsOf(identity.ServiceKeys{"deployer": {publicKeyOf(t, private)}}, store)

	got, err := principals.AuthenticateInstallation(context.Background(),
		deployerInstallation.String(), identity.AudiencePolicy, assertion(t, private, deployerInstallation, jtiA))

	require.NoError(t, err)
	assert.Equal(t, identity.Principal{GRN: deployerInstallation, Service: "deployer"}, got)
	assert.Equal(t, []grn.GRN{deployerInstallation}, store.admitted)

	_, err = principals.AuthenticateInstallation(context.Background(),
		deployerInstallation.String(), identity.AudienceCodehub, assertion(t, private, deployerInstallation, jtiB))
	assert.ErrorIs(t, err, identity.ErrAudienceNotListed, "an audience its app does not list")
}

// TestPrincipals_RefuseAnInstallationNotItsAppsKeyProves holds the
// refusals of the app key, each one invalid client: another app's key,
// an installation of an app with no keys, one of the root, an
// and an assertion naming another subject.
func TestPrincipals_RefuseAnInstallationNotItsAppsKeyProves(t *testing.T) {
	deployer, billing := rsaKey(t), rsaKey(t)
	store := &admitter{listed: []string{identity.AudiencePolicy}}
	principals := principalsOf(identity.ServiceKeys{
		"deployer":  {publicKeyOf(t, deployer)},
		billingSlug: {publicKeyOf(t, billing)},
	}, store)
	keyless := grn.New("acme", "installation", "builder")
	root := grn.New(grn.RootOwner, "installation", "deployer")

	for name, c := range map[string]struct {
		client    grn.GRN
		assertion string
	}{
		"another app's key":       {deployerInstallation, assertion(t, billing, deployerInstallation, jtiA)},
		"an app with no keys":     {keyless, assertion(t, deployer, keyless, jtiA)},
		"the root's installation": {root, assertion(t, deployer, root, jtiA)},
		"another subject":         {deployerInstallation, assertion(t, deployer, grn.New("globex", "installation", "deployer"), jtiA)},
	} {
		_, err := principals.AuthenticateInstallation(context.Background(),
			c.client.String(), identity.AudiencePolicy, c.assertion)
		assert.ErrorIs(t, err, operator.ErrClientInvalid, name)
	}
	assert.Empty(t, store.admitted, "nothing reached the store")
}

func TestIsInstallationClient(t *testing.T) {
	assert.True(t, identity.IsInstallationClient(deployerInstallation.String()))
	assert.True(t, identity.IsInstallationClient("grn:root/iam/installation/x"), "which authentication, not whether it is live")
	assert.False(t, identity.IsInstallationClient("grn:acme/iam/operator/control"))
	assert.False(t, identity.IsInstallationClient("grn:acme/iam/instance/5f60710a1b2c3d4e"))
}

// TestPrincipals_TakeTheTokenEndpointsNamesOnTheExchangeAlone holds
// ADR-0214: the exchange route takes the configured URL, the issuer's
// URL and the machine listener's issuer, and no other origin; the
// introspection route takes none of them.
func TestPrincipals_TakeTheTokenEndpointsNamesOnTheExchangeAlone(t *testing.T) {
	const listener = "https://machine.public.test:8443"
	private := rsaKey(t)
	store := listing()
	principals := identity.NewPrincipals(identity.PrincipalsConfig{
		Keys:   identity.FixedKeys(identity.ServiceKeys{billingSlug: {publicKeyOf(t, private)}}),
		Issuer: issuerName, TokenEndpoint: operator.NewTokenEndpoint(tokenURL, listener),
		Admitter: store, Now: func() time.Time { return noon },
	})
	ask := func(route identity.Route, aud, jti string) error {
		_, err := authenticate(principals, route, "10.0.0.1", billingID.String(),
			assertionAs(t, private, billingID, operator.TypeJWT, aud, jti))
		return err
	}

	for aud, jti := range map[string]string{tokenURL: jtiA, listener + "/oauth/token": jtiB, listener: jtiC} {
		assert.NoError(t, ask(identity.RouteExchange, aud, jti), aud)
		assert.ErrorIs(t, ask(identity.RouteIntrospect, aud, jtiD), operator.ErrClientInvalid, aud)
	}
	assert.ErrorIs(t, ask(identity.RouteExchange, "https://other.test/oauth/token", jtiD), operator.ErrClientInvalid)
	assert.Len(t, store.admitted, 3)
}
