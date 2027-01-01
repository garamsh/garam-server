package api_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/grn"
)

var issuerRoutes = []struct{ method, path string }{
	{http.MethodGet, "/.well-known/openid-configuration"},
	{http.MethodGet, "/oauth/jwks"},
	{http.MethodPost, "/oauth/token"},
}

// TestIssuer_IsOffWithoutAnIssuer: with no issuer configured none of
// the three operations answers anything but the 404 an unrouted path
// gets.
func TestIssuer_IsOffWithoutAnIssuer(t *testing.T) {
	f := newFixture(t)
	for _, route := range issuerRoutes {
		rec := f.do(t, route.method, route.path, "")
		assert.Equal(t, http.StatusNotFound, rec.Code, route.path)
		assert.Equal(t, "404 page not found\n", rec.Body.String(), route.path)
	}
}

// liveSessions answers one live CLI session, token "cli-access", bound
// to the key of the thumbprint given.
type liveSessions struct{ key string }

func (s liveSessions) Get(_ context.Context, token string) (*authn.Session, error) {
	if token != "cli-access" {
		return nil, authn.ErrSessionNotFound
	}
	return &authn.Session{User: grn.New(grn.RootOwner, "user", "ada"), ID: "sid", Name: "desktop", Kind: authn.SessionCLI,
		Key: s.key, ExpiresAt: time.Now().Add(time.Hour)}, nil
}

func (liveSessions) GetByID(context.Context, string) (*authn.Session, error) {
	return nil, authn.ErrSessionNotFound
}

func issuerHandler(t *testing.T) http.Handler {
	t.Helper()
	return issuerHandlerOver(t, liveSessions{})
}

func issuerHandlerOver(t *testing.T, sessions liveSessions, opts ...identity.Option) http.Handler {
	t.Helper()
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	key, err := signer.ParseKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	require.NoError(t, err)
	issuer, err := identity.NewIssuer("https://garam.test/api", key, sessions, nil, opts...)
	require.NoError(t, err)
	srv := api.NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, api.Config{}).WithIdentity(issuer)
	return apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{ErrorHandlerFunc: api.BindingError})
}

func exchangeForm(extra url.Values) string {
	form := url.Values{
		"grant_type":         {identity.GrantTypeTokenExchange},
		"subject_token":      {"cli-access"},
		"subject_token_type": {identity.TokenTypeAccessToken},
		"audience":           {"policy"},
	}
	for name, values := range extra {
		form[name] = values
	}
	return form.Encode()
}

func post(h http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestExchangeSessionToken_AnswersTheTokenResponse(t *testing.T) {
	rec := post(issuerHandler(t), exchangeForm(nil))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))

	var got apigen.TokenExchangeResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.NotEmpty(t, got.AccessToken)
	assert.Equal(t, "Bearer", got.TokenType)
	assert.EqualValues(t, identity.TokenTypeAccessToken, got.IssuedTokenType)
	assert.Equal(t, 300, got.ExpiresIn)
}

// adasBot is the records of a registered bot of ada's, which is on.
type adasBot struct{ identity.BotRecords }

func (adasBot) Get(_ context.Context, bot grn.GRN) (*registration.Bot, error) {
	return &registration.Bot{GRN: bot, Organization: grn.Org(bot.Organization), Owner: grn.New(grn.RootOwner, "user", "ada"), State: registration.StateActive}, nil
}

func (adasBot) Erasing(context.Context, grn.GRN) (bool, error) { return false, nil }

func (adasBot) GetMember(_ context.Context, in, user grn.GRN) (*org.Membership, error) {
	return org.NewMembership(in, user, org.RoleMember), nil
}

func (adasBot) SwitchedOff(context.Context, grn.GRN, grn.GRN) (bool, error) { return false, nil }

// TestExchangeSessionToken_ATokenBoundToAKeyIsOfTheDPoPType holds
// RFC 9449 section 5: a bot's token carries cnf.jkt, so its answer
// names the scheme it is presented under.
func TestExchangeSessionToken_ATokenBoundToAKeyIsOfTheDPoPType(t *testing.T) {
	desktop, bound := dpoptest.NewKey(t), dpoptest.NewKey(t)
	h := issuerHandlerOver(t, liveSessions{key: desktop.Thumbprint(t)},
		identity.WithDPoP(dpop.NewVerifier(dpoptest.NewStore(nil), nil)),
		identity.WithBotOwners(adasBot{}, adasBot{}, adasBot{}), identity.WithRuns(quietPlaces{}))
	header := desktop.Header(t)
	header["typ"] = identity.AssertionType
	now := time.Now()
	assertion := desktop.Sign(t, header, map[string]any{
		"sub": registration.NewBotGRN(grn.New(grn.RootOwner, "org", "acme"), "reviewer").String(), "aud": "https://garam.test/api" + identity.TokenPath, "jti": "one",
		"iat": now.Unix(), "exp": now.Add(time.Minute).Unix(), "cnf": map[string]any{"jwk": bound.PublicJWK(t)},
	})

	rec := post(h, exchangeForm(url.Values{"audience": {"codehub"}, "scope": {"codehub:repo.read"},
		"actor_token": {assertion}, "actor_token_type": {identity.TokenTypeJWT}}))

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var got apigen.TokenExchangeResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Equal(t, "DPoP", got.TokenType)
	assert.EqualValues(t, identity.TokenTypeAccessToken, got.IssuedTokenType)
}

func TestExchangeSessionToken_RefusesWithTheCodeEachDefectEarns(t *testing.T) {
	h := issuerHandler(t)
	for name, c := range map[string]struct {
		body string
		code apigen.OAuthErrorError
	}{
		"another grant":  {exchangeForm(url.Values{"grant_type": {"password"}}), apigen.UnsupportedGrantType},
		"a scope":        {exchangeForm(url.Values{"scope": {"x"}}), apigen.InvalidRequest},
		"a resource":     {exchangeForm(url.Values{"resource": {"x"}}), apigen.InvalidRequest},
		"an actor token": {exchangeForm(url.Values{"actor_token": {"x"}}), apigen.InvalidRequest},
		"an actor token without its type": {exchangeForm(url.Values{"actor_token": {"x"}, "scope": {"codehub:repo.read"}}),
			apigen.InvalidRequest},
		"a resource beside an actor token": {exchangeForm(url.Values{"actor_token": {"x"},
			"actor_token_type": {identity.TokenTypeJWT}, "scope": {"codehub:repo.read"}, "resource": {"x"}}),
			apigen.InvalidRequest},
		"a repeated audience": {exchangeForm(nil) + "&audience=codehub", apigen.InvalidRequest},
		"a subject token type": {exchangeForm(url.Values{
			"subject_token_type": {"urn:ietf:params:oauth:token-type:refresh_token"}}), apigen.InvalidRequest},
		"an unknown audience": {exchangeForm(url.Values{"audience": {"billing"}}), apigen.InvalidTarget},
		"an unknown session":  {exchangeForm(url.Values{"subject_token": {"revoked"}}), apigen.InvalidGrant},
	} {
		assert.Equal(t, c.code, refusalOf(t, post(h, c.body)), name)
	}
}

func TestIssuer_ServesItsDocumentsAsJSON(t *testing.T) {
	h := issuerHandler(t)
	for _, path := range []string{"/.well-known/openid-configuration", "/oauth/jwks"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		assert.Equal(t, http.StatusOK, rec.Code, path)
		assert.Equal(t, "application/json", rec.Header().Get("Content-Type"), path)
		assert.True(t, json.Valid(rec.Body.Bytes()), path)
	}
}

func TestExchangeSessionToken_AnIssuerFaultAnswersAGenericServerError(t *testing.T) {
	h := issuerHandler(t)

	rec := post(h, exchangeForm(url.Values{"actor_token": {"x"}, "actor_token_type": {identity.TokenTypeJWT},
		"scope": {"codehub:repo.read"}}))

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "DPoP")
	assert.NotContains(t, rec.Body.String(), "jti")
}

// quietPlaces is the runs of places that never named one.
type quietPlaces struct{ botrun.Runs }

func (quietPlaces) Names(context.Context, botrun.Place) (bool, error) { return false, nil }

// overRuns are the runs of a session that names them, none of which
// stands.
type overRuns struct{ botrun.Runs }

func (overRuns) Standing(context.Context, string, grn.GRN, botrun.Place) (botrun.Standing, error) {
	return botrun.Standing{}, botrun.ErrOver
}

func (overRuns) Names(context.Context, botrun.Place) (bool, error) { return true, nil }

// TestExchangeSessionToken_SaysWhichRefusalOfARunItIs holds the reason
// ADR-0475 decision 3 names, by which a desktop tells a run that is over
// from an assertion that names none.
func TestExchangeSessionToken_SaysWhichRefusalOfARunItIs(t *testing.T) {
	desktop, bound := dpoptest.NewKey(t), dpoptest.NewKey(t)
	h := issuerHandlerOver(t, liveSessions{key: desktop.Thumbprint(t)},
		identity.WithDPoP(dpop.NewVerifier(dpoptest.NewStore(nil), nil)),
		identity.WithBotOwners(adasBot{}, adasBot{}, adasBot{}), identity.WithRuns(overRuns{}))
	header := desktop.Header(t)
	header["typ"] = identity.AssertionType
	now := time.Now()
	for reason, run := range map[string]map[string]any{
		"bot.no_run":   {"jti": "one"},
		"bot.run_over": {"jti": "two", "bot_run": "0192d1f0-7c3e-7a51-9d6c-1b1c2b0f7a10"},
	} {
		claims := map[string]any{
			"sub": registration.NewBotGRN(grn.New(grn.RootOwner, "org", "acme"), "reviewer").String(), "aud": "https://garam.test/api" + identity.TokenPath,
			"iat": now.Unix(), "exp": now.Add(time.Minute).Unix(), "cnf": map[string]any{"jwk": bound.PublicJWK(t)},
		}
		maps.Copy(claims, run)
		rec := post(h, exchangeForm(url.Values{"audience": {"codehub"}, "scope": {"codehub:repo.read"},
			"actor_token": {desktop.Sign(t, header, claims)}, "actor_token_type": {identity.TokenTypeJWT}}))
		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		var got apigen.OAuthError
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
		assert.Equal(t, apigen.InvalidGrant, got.Error)
		require.NotNil(t, got.Reason)
		assert.Equal(t, reason, *got.Reason)
	}
}
