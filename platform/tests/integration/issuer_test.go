package integration_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/identity"
	identitypg "github.com/garamsh/garam-server/platform/internal/identity/postgres"
	"github.com/garamsh/garam-server/platform/internal/machineapi"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/grn"
)

const issuerURL = "https://garam.test/api"

// issuerStack is the device stack with garam's OIDC issuer on its
// browser listener and a machine listener beside it that authenticates
// installations, as `serve api` and `serve machine` wire them
// (ADR-0141, ADR-0192). The keys are generated here. The organization
// "globex" holds the installations of the test app and codehub every
// organization is created with, and one of an app named policy, written
// here, so that introspection of the policy audience has a caller.
type issuerStack struct {
	*deviceStack
	key       *signer.Key
	issuer    *identity.Issuer
	keys      identity.ServiceKeys
	machine   string
	policy    *rsa.PrivateKey
	testApp   *rsa.PrivateKey
	codehub   *rsa.PrivateKey
	globex    string
	policyID  grn.GRN
	testAppID grn.GRN
	codehubID grn.GRN
}

// delegatedKey is the key the case's issuer signs tokens with.
func delegatedKey(t *testing.T) *signer.Key {
	t.Helper()
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	key, err := signer.ParseKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	require.NoError(t, err)
	return key
}

func newIssuerStack(t *testing.T) *issuerStack {
	t.Helper()
	key := delegatedKey(t)
	s := &issuerStack{key: key, globex: "globex"}
	s.deviceStack = newDeviceStack(t, func(p *pgxpool.Pool, srv *api.Server) {
		var err error
		s.issuer, err = identity.NewIssuer(issuerURL, key, authnpg.NewSessionStore(p), nil)
		require.NoError(t, err)
		srv.WithIdentity(s.issuer)
	})
	addTestApp(t, s.pool)
	require.NoError(t, orgpg.New(s.pool).CreateOrg(t.Context(), org.NewOrganization(orgRootGRN(s.globex), s.globex)))
	// A platform app outlives the truncation between tests, so it is
	// taken out with this one.
	t.Cleanup(func() {
		execSQL(t, s.pool, `DELETE FROM installations WHERE app_grn = 'grn:root/iam/app/policy'`)
		execSQL(t, s.pool, `DELETE FROM apps WHERE grn = 'grn:root/iam/app/policy'`)
	})
	execSQL(t, s.pool, `INSERT INTO apps (grn, slug, org_grn, name, visibility, instances, delivery,
		issuer_audiences, introspects_own)
		VALUES ('grn:root/iam/app/policy', 'policy', NULL, 'Policy', 'public', 'none', 'pull', '{policy}', true)`)
	s.policyID = installationOf(s.globex, identity.AudiencePolicy)
	execSQL(t, s.pool, `INSERT INTO installations (grn, org_grn, app_grn, scope, created_by, created_at)
		VALUES ($1, $2, 'grn:root/iam/app/policy', 'organization', 'grn:root/iam/app/policy', now())`,
		s.policyID.String(), orgRootGRN(s.globex).String())
	s.testAppID = installationOf(s.globex, testAppSlug)
	s.codehubID = installationOf(s.globex, codehubSlug)

	s.policy, s.testApp, s.codehub = serviceKey(t), serviceKey(t), serviceKey(t)
	s.keys = identity.ServiceKeys{
		identity.AudiencePolicy: {publicKey(t, s.policy)},
		testAppSlug:             {publicKey(t, s.testApp)},
		codehubSlug:             {publicKey(t, s.codehub)},
	}
	s.machine = s.machineListener(t, s.issuer)
	return s
}

// The slugs of the two automatically installed platform apps: codehub,
// which the migrations seed, and the test app, which addTestApp writes
// with the settings an app that sends messages through the machine
// listener holds.
const (
	testAppSlug = "sample"
	codehubSlug = "codehub"
)

// addTestApp writes the platform app every test of an automatic
// installation uses, before the organizations it is installed in are
// made: installed automatically, it reaches the operations of the
// machine listener and holds the system permit of iam:message.send. A
// platform app outlives the truncation between tests, so it is taken
// out with the test.
func addTestApp(t *testing.T, p *pgxpool.Pool) {
	t.Helper()
	t.Cleanup(func() {
		execSQL(t, p, `DELETE FROM apps WHERE grn = 'grn:root/iam/app/`+testAppSlug+`'`)
	})
	execSQL(t, p, `INSERT INTO apps (grn, slug, org_grn, name, description, visibility, requested_actions,
		requests_bot_hosting, instances, delivery, machine_operations,
		issuer_audiences, automatic_install, introspects_own, fixed_policies)
		VALUES ('grn:root/iam/app/`+testAppSlug+`', $1, NULL, 'Sample', 'An app the tests install.',
		'public', '{}', false, 'none', 'pull',
		ARRAY['GET /identity', 'POST /messages', 'GET /messages/{message}'],
		ARRAY['policy'], true, false, ARRAY['iam:message.send'])`, testAppSlug)
}

// installationOf names org's installation of the platform app slug.
func installationOf(orgName, slug string) grn.GRN {
	return grn.New(orgName, app.InstallationType, slug)
}

func serviceKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	private, err := rsa.GenerateKey(rand.Reader, operator.MinKeyBits)
	require.NoError(t, err)
	return private
}

func publicKey(t *testing.T, private *rsa.PrivateKey) operator.Key {
	t.Helper()
	kid, err := operator.Thumbprint(&private.PublicKey)
	require.NoError(t, err)
	return operator.Key{KID: kid, Algorithm: operator.KeyAlgorithm, Public: &private.PublicKey}
}

// machineListener serves another machine listener over the stack's
// database, the issuer given and the stack's keys, as a second replica
// of `serve machine` does, and answers its URL. A nil issuer is the
// issuer off.
func (s *issuerStack) machineListener(t *testing.T, issuer *identity.Issuer) string {
	t.Helper()
	var handler http.Handler
	listener := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	t.Cleanup(listener.Close)
	principals := identity.NewPrincipals(identity.PrincipalsConfig{
		Keys:     identity.FixedKeys(s.keys),
		Issuer:   issuerURL,
		Admitter: identitypg.New(s.pool),
	})
	handler = machinegen.HandlerWithOptions(
		machineapi.NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).WithIdentity(issuer, principals),
		machinegen.StdHTTPServerOptions{ErrorHandlerFunc: machineapi.BindingError})
	return listener.URL
}

// serve makes one request and answers the response exactly as served:
// its status line, headers and body.
func serve(t *testing.T, req *http.Request) (*http.Response, string) {
	t.Helper()
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	dump, err := httputil.DumpResponse(resp, true)
	require.NoError(t, err)
	return resp, string(dump)
}

func (s *issuerStack) get(t *testing.T, path string) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, s.url+"/api"+path, nil)
	require.NoError(t, err)
	resp, dump := serve(t, req)
	require.Equal(t, http.StatusOK, resp.StatusCode, dump)
	return dump
}

func (s *issuerStack) exchange(t *testing.T, subject, audience string) (*http.Response, string) {
	t.Helper()
	body := url.Values{
		"grant_type":         {identity.GrantTypeTokenExchange},
		"subject_token":      {subject},
		"subject_token_type": {identity.TokenTypeAccessToken},
		"audience":           {audience},
	}.Encode()
	req, err := http.NewRequest(http.MethodPost, s.url+"/api/oauth/token", strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return serve(t, req)
}

func bodyOf(dump string) string {
	_, body, _ := strings.Cut(dump, "\r\n\r\n")
	return body
}

// principalAssertion signs the client assertion RFC 10070 §4 gives a
// installation, `aud` the issuer identifier under typ
// `client-authentication+jwt`, with the jti given or a fresh one.
func principalAssertion(t *testing.T, private *rsa.PrivateKey, principal grn.GRN, jti string) string {
	t.Helper()
	return principalAssertionAs(t, private, principal, operator.TypeClientAuth, issuerURL, jti)
}

// principalAssertionAs signs the assertion under header typ, naming aud
// as given: a string, or a list for an assertion naming two audiences.
func principalAssertionAs(t *testing.T, private *rsa.PrivateKey, principal grn.GRN, typ string, aud any, jti string) string {
	t.Helper()
	kid, err := operator.Thumbprint(&private.PublicKey)
	require.NoError(t, err)
	signing, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: private},
		(&jose.SignerOptions{}).WithType(jose.ContentType(typ)).WithHeader("kid", kid))
	require.NoError(t, err)
	if jti == "" {
		raw := make([]byte, 32)
		_, err = rand.Read(raw)
		require.NoError(t, err)
		jti = base64.RawURLEncoding.EncodeToString(raw)
	}
	client := principal.String()
	payload, err := json.Marshal(map[string]any{
		"iss": client, "sub": client, "aud": aud,
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(), "jti": jti,
	})
	require.NoError(t, err)
	object, err := signing.Sign(payload)
	require.NoError(t, err)
	compact, err := object.CompactSerialize()
	require.NoError(t, err)
	return compact
}

// post sends a form to the machine listener at url and answers the
// status and body.
func post(t *testing.T, url string, form url.Values) (int, string) {
	t.Helper()
	resp, err := http.PostForm(url, form)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(raw)
}

// introspectAs asks the machine listener at listener about token as
// principal, signing with private under the jti given or a fresh one.
func (s *issuerStack) introspectAs(t *testing.T, listener string, private *rsa.PrivateKey, principal grn.GRN, jti, token string) (int, string) {
	t.Helper()
	return post(t, listener+"/oauth/introspect", url.Values{
		"token": {token}, "client_id": {principal.String()},
		"client_assertion":      {principalAssertion(t, private, principal, jti)},
		"client_assertion_type": {operator.ClientAssertionTypeJWT},
	})
}

// introspect asks as the installation of policy, which is the audience
// the tokens of the issuer's exchange are for.
func (s *issuerStack) introspect(t *testing.T, token string) (int, string) {
	t.Helper()
	return s.introspectAs(t, s.machine, s.policy, s.policyID, "", token)
}

// exchangeAs asks the machine listener at listener for a token as
// principal, naming audience.
func (s *issuerStack) exchangeAs(t *testing.T, listener string, private *rsa.PrivateKey, principal grn.GRN, jti, audience string) (int, string) {
	t.Helper()
	form := url.Values{
		"grant_type": {operator.GrantTypeClientCredentials}, "client_id": {principal.String()},
		"client_assertion":      {principalAssertion(t, private, principal, jti)},
		"client_assertion_type": {operator.ClientAssertionTypeJWT},
	}
	if audience != "" {
		form.Set("audience", audience)
	}
	return post(t, listener+"/oauth/token", form)
}

// TestIssuer_ExchangesASessionAndAnswersForItWhileItsRowLives runs the
// issuer end to end over Postgres: a CLI session from the device grant
// is exchanged, the token verifies against the served key set, the
// machine listener introspects it as active, and once the session row
// is gone the exchange is refused and introspection answers inactive.
// It logs the discovery document, the key set and the exchange's
// response exactly as served.
func TestIssuer_ExchangesASessionAndAnswersForItWhileItsRowLives(t *testing.T) {
	s := newIssuerStack(t)

	t.Log("GET /api/.well-known/openid-configuration\n" + s.get(t, "/.well-known/openid-configuration"))
	t.Log("GET /api/oauth/jwks\n" + s.get(t, "/oauth/jwks"))

	tokens := s.approvedTokens(t)
	resp, dump := s.exchange(t, tokens.AccessToken, "policy")
	t.Log("POST /api/oauth/token\n" + dump)
	require.Equal(t, http.StatusOK, resp.StatusCode, dump)

	var granted apigen.TokenExchangeResponse
	require.NoError(t, json.Unmarshal([]byte(bodyOf(dump)), &granted))
	claims, err := s.key.Verify(granted.AccessToken, time.Now())
	require.NoError(t, err)
	assert.Equal(t, issuerURL, claims.Issuer)
	assert.Equal(t, s.adaGRN.String(), claims.Subject)
	assert.Equal(t, "policy", claims.Audience)
	assert.Equal(t, 300*time.Second, claims.Lifetime)
	assert.Equal(t, 1, countRows(t, s.pool, "SELECT count(*) FROM sessions WHERE id::text = $1", claims.SessionID),
		"sid is the session's row")

	status, body := s.introspect(t, granted.AccessToken)
	require.Equal(t, http.StatusOK, status, body)
	var active machinegen.Introspection
	require.NoError(t, json.Unmarshal([]byte(body), &active))
	assert.True(t, active.Active)
	assert.Equal(t, claims.SessionID, *active.Sid)

	// A refresh token, and an access token read as the wrong audience,
	// buy nothing.
	resp, dump = s.exchange(t, tokens.RefreshToken, "policy")
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode, "a refresh token is no subject token: %s", dump)
	resp, dump = s.exchange(t, tokens.AccessToken, "unknown")
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode, "an unknown audience: %s", dump)

	_, err = s.pool.Exec(t.Context(), "DELETE FROM sessions WHERE kind = 'cli'")
	require.NoError(t, err)

	resp, dump = s.exchange(t, tokens.AccessToken, "policy")
	require.Equal(t, http.StatusBadRequest, resp.StatusCode, dump)
	assert.Equal(t, apigen.InvalidGrant, oauthError(t, bodyOf(dump)).Error, "a revoked session")

	status, body = s.introspect(t, granted.AccessToken)
	require.Equal(t, http.StatusOK, status, body)
	assert.JSONEq(t, `{"active":false}`, body, "the row is gone, the token still unexpired")
}
