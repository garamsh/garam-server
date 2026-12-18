package integration_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// machineRefusal reads body as the machine listener's OAuth error.
func machineRefusal(t *testing.T, body string) machinegen.OAuthErrorError {
	t.Helper()
	var refusal machinegen.OAuthError
	require.NoError(t, json.Unmarshal([]byte(body), &refusal), body)
	return refusal.Error
}

// TestPlatformApp_ExchangeAnswersTheIssuersTokenForPolicy runs the
// exchange over Postgres for the installation of the test app in an
// organization: the token verifies against the issuer's key and names
// the installation, the policy service and at most 300 seconds. It logs
// the exchange's response exactly as served. The key is generated here.
//
//	go test ./tests/integration -v \
//		-run TestPlatformApp_ExchangeAnswersTheIssuersTokenForPolicy
func TestPlatformApp_ExchangeAnswersTheIssuersTokenForPolicy(t *testing.T) {
	s := newIssuerStack(t)

	form := url.Values{
		"grant_type": {operator.GrantTypeClientCredentials}, "client_id": {s.testAppID.String()},
		"client_assertion":      {principalAssertion(t, s.testApp, s.testAppID, "")},
		"client_assertion_type": {operator.ClientAssertionTypeJWT},
		"audience":              {identity.AudiencePolicy},
	}
	req, err := http.NewRequest(http.MethodPost, s.machine+"/oauth/token", strings.NewReader(form.Encode()))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, dump := serve(t, req)
	t.Log("POST /oauth/token (client_id " + s.testAppID.String() + ", audience policy)\n" + dump)
	require.Equal(t, http.StatusOK, resp.StatusCode, dump)

	var granted machinegen.OAuthToken
	require.NoError(t, json.Unmarshal([]byte(bodyOf(dump)), &granted))
	claims, err := s.key.Verify(granted.AccessToken, time.Now())
	require.NoError(t, err)
	assert.Equal(t, issuerURL, claims.Issuer)
	assert.Equal(t, "grn:globex/iam/installation/"+testAppSlug, claims.Subject)
	assert.Equal(t, identity.AudiencePolicy, claims.Audience)
	assert.LessOrEqual(t, claims.Lifetime, 300*time.Second)
	assert.Empty(t, claims.SessionID, "no session stands behind an installation's token")
	assert.Equal(t, 300, granted.ExpiresIn)
}

// TestPlatformApp_ExchangeRefusesWhatIsNotTheInstallationsOwnAssertion
// holds the refusals the exchange makes over Postgres: an audience
// other than policy, a key of another app, a replay on the same
// listener and on a second one, an installation whose organization is
// deleted, and the issuer off.
func TestPlatformApp_ExchangeRefusesWhatIsNotTheInstallationsOwnAssertion(t *testing.T) {
	s := newIssuerStack(t)
	ask := func(listener string, jti, audience string) (int, string) {
		return s.exchangeAs(t, listener, s.testApp, s.testAppID, jti, audience)
	}

	for name, audience := range map[string]string{"another audience": identity.AudienceCodehub, "none": ""} {
		status, body := ask(s.machine, "", audience)
		assert.Equal(t, http.StatusBadRequest, status, name+": "+body)
		assert.Equal(t, machinegen.InvalidRequest, machineRefusal(t, body), name)
	}

	status, body := s.exchangeAs(t, s.machine, s.policy, s.testAppID, "", identity.AudiencePolicy)
	assert.Equal(t, http.StatusBadRequest, status, "a key of another app: "+body)
	assert.Equal(t, machinegen.InvalidClient, machineRefusal(t, body))

	second := s.machineListener(t, s.issuer)
	status, body = ask(s.machine, "replayed-once-0123456789", identity.AudiencePolicy)
	require.Equal(t, http.StatusOK, status, body)
	for name, listener := range map[string]string{"the same listener": s.machine, "a second one": second} {
		status, body = s.exchangeAs(t, listener, s.testApp, s.testAppID, "replayed-once-0123456789", identity.AudiencePolicy)
		assert.Equal(t, http.StatusBadRequest, status, "a replay at "+name+": "+body)
	}

	off := s.machineListener(t, nil)
	status, body = s.exchangeAs(t, off, s.testApp, s.testAppID, "", identity.AudiencePolicy)
	assert.Equal(t, http.StatusServiceUnavailable, status, "the issuer off: "+body)

	status, body = ask(s.machine, "", identity.AudiencePolicy)
	require.Equal(t, http.StatusOK, status, "the control: the installation is live before its organization goes: "+body)
	require.NoError(t, orgpg.New(s.pool).DeleteOrg(t.Context(), orgRootGRN(s.globex)))
	assert.Equal(t, 0, countRows(t, s.pool, "SELECT count(*) FROM installations WHERE grn = $1", s.testAppID.String()),
		"the organization's deletion removes its installations")
	status, body = ask(s.machine, "", identity.AudiencePolicy)
	assert.Equal(t, http.StatusBadRequest, status, "the organization is deleted: "+body)
	assert.Equal(t, machinegen.UnauthorizedClient, machineRefusal(t, body),
		"a live assertion for an organization garam no longer holds")
}

// TestPlatformApp_IntrospectionAdmitsTheAudiencesOwnInstallationOnce
// holds introspection's caller over Postgres: the installation of an
// app that introspects its own audience reads a token of it, the test app's
// installation, whose app does not, is refused, an installation of the
// root is no caller, and an assertion admitted by one listener is
// refused by a second that shares the database.
func TestPlatformApp_IntrospectionAdmitsTheAudiencesOwnInstallationOnce(t *testing.T) {
	s := newIssuerStack(t)
	resp, dump := s.exchange(t, s.approvedTokens(t).AccessToken, identity.AudiencePolicy)
	require.Equal(t, http.StatusOK, resp.StatusCode, dump)
	var granted struct {
		AccessToken string `json:"access_token"`
	}
	require.NoError(t, json.Unmarshal([]byte(bodyOf(dump)), &granted))

	status, body := s.introspect(t, granted.AccessToken)
	require.Equal(t, http.StatusOK, status, body)
	var read machinegen.Introspection
	require.NoError(t, json.Unmarshal([]byte(body), &read))
	assert.True(t, read.Active, "the policy installation reads its own audience")

	status, body = s.introspectAs(t, s.machine, s.testApp, s.testAppID, "", granted.AccessToken)
	assert.NotEqual(t, http.StatusOK, status, "the test app introspects nothing: "+body)

	root := installationOf(grn.RootOwner, identity.AudiencePolicy)
	status, body = s.introspectAs(t, s.machine, s.policy, root, "", granted.AccessToken)
	assert.Equal(t, http.StatusBadRequest, status, "an installation of the root is no caller: "+body)
	assert.Equal(t, machinegen.InvalidClient, machineRefusal(t, body))

	second := s.machineListener(t, s.issuer)
	status, body = s.introspectAs(t, s.machine, s.policy, s.policyID, "spent-once-0123456789ab", granted.AccessToken)
	require.Equal(t, http.StatusOK, status, body)
	status, body = s.introspectAs(t, second, s.policy, s.policyID, "spent-once-0123456789ab", granted.AccessToken)
	assert.Equal(t, http.StatusBadRequest, status, "a second listener refuses what the first admitted: "+body)
	assert.Equal(t, machinegen.InvalidClient, machineRefusal(t, body))
}

// TestPlatformApp_OneAssertionIsAdmittedAtOneRouteOnly holds that
// an assertion, which names the issuer and no route, is spent by the
// first route that admits it: the same jti is refused as invalid_client
// at introspection after the token endpoint admitted it, and at the
// token endpoint after introspection admitted it. A fresh jti from the
// same key is admitted, so the refusal is the spent jti and not the
// key.
func TestPlatformApp_OneAssertionIsAdmittedAtOneRouteOnly(t *testing.T) {
	s := newIssuerStack(t)
	status, body := s.exchangeAs(t, s.machine, s.codehub, s.codehubID, "", identity.AudiencePolicy)
	require.Equal(t, http.StatusOK, status, body)
	var granted struct {
		AccessToken string `json:"access_token"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &granted))

	const exchangedFirst, introspectedFirst = "token-then-introspect-0123", "introspect-then-token-0123"

	status, body = s.exchangeAs(t, s.machine, s.codehub, s.codehubID, exchangedFirst, identity.AudiencePolicy)
	require.Equal(t, http.StatusOK, status, "the token endpoint admits it first: "+body)
	status, body = s.introspectAs(t, s.machine, s.codehub, s.codehubID, exchangedFirst, granted.AccessToken)
	assert.Equal(t, http.StatusBadRequest, status, "introspection refuses what the token endpoint spent: "+body)
	assert.Equal(t, machinegen.InvalidClient, machineRefusal(t, body))

	status, body = s.introspectAs(t, s.machine, s.codehub, s.codehubID, introspectedFirst, granted.AccessToken)
	require.Equal(t, http.StatusOK, status, "introspection admits it first: "+body)
	status, body = s.exchangeAs(t, s.machine, s.codehub, s.codehubID, introspectedFirst, identity.AudiencePolicy)
	assert.Equal(t, http.StatusBadRequest, status, "the token endpoint refuses what introspection spent: "+body)
	assert.Equal(t, machinegen.InvalidClient, machineRefusal(t, body))

	status, body = s.introspectAs(t, s.machine, s.codehub, s.codehubID, "", granted.AccessToken)
	assert.Equal(t, http.StatusOK, status, "the control: a fresh jti from the same key is admitted: "+body)
}

// TestPlatformApp_CreateOrgWritesTheAutomaticInstallations holds that
// an organization made by the store carries the installations of the
// test app and of codehub, and no other: the default cluster's is
// written only where the deployment turned it on (ADR-0325 decision 1).

func TestPlatformApp_CreateOrgWritesTheAutomaticInstallations(t *testing.T) {
	p := pool(t)
	addTestApp(t, p)
	created := orgRootGRN("fresh")
	require.NoError(t, orgpg.New(p).CreateOrg(t.Context(), org.NewOrganization(created, "fresh")))

	for _, slug := range []string{testAppSlug, codehubSlug} {
		assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM installations WHERE grn = $1 AND org_grn = $2",
			installationOf("fresh", slug).String(), created.String()), slug)
	}
	assert.Equal(t, 2, countRows(t, p, "SELECT count(*) FROM installations WHERE org_grn = $1", created.String()))
}

// TestPlatformApp_ARevokedInstallationExchangesNothingUntilReissued
// holds the deployment's revocation of one organization's installation:
// its exchange is refused and the entity it feeds the policy service
// holds no operation, the other organization's is untouched, and
// re-issuing restores both. An installation of an app that is not
// automatically installed cannot be revoked.
func TestPlatformApp_ARevokedInstallationExchangesNothingUntilReissued(t *testing.T) {
	s := newIssuerStack(t)
	ctx := t.Context()
	records := apppg.New(s.pool)
	require.NoError(t, orgpg.New(s.pool).CreateOrg(ctx, org.NewOrganization(orgRootGRN("initech"), "initech")))
	held := func(id grn.GRN) int {
		return countRows(t, s.pool,
			"SELECT count(*) FROM policy_entity_state('Iam::Installation', $1), unnest(operations) AS o WHERE o = 'iam:message.send'",
			id.String())
	}
	exchange := func() (int, string) {
		return s.exchangeAs(t, s.machine, s.testApp, s.testAppID, "", identity.AudiencePolicy)
	}
	status, body := exchange()
	require.Equal(t, http.StatusOK, status, "the control: "+body)
	require.Equal(t, 1, held(s.testAppID), "the control: the test app's installation holds message.send")

	require.NoError(t, records.SetInstallationRevoked(ctx, s.testAppID, true))
	status, body = exchange()
	assert.Equal(t, http.StatusBadRequest, status, body)
	assert.Equal(t, machinegen.InvalidClient, machineRefusal(t, body))
	assert.Zero(t, held(s.testAppID))
	assert.Equal(t, 1, held(installationOf("initech", testAppSlug)), "another organization's stands")

	require.NoError(t, records.SetInstallationRevoked(ctx, s.testAppID, false))
	status, body = exchange()
	assert.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, 1, held(s.testAppID))

	assert.ErrorIs(t, records.SetInstallationRevoked(ctx, s.policyID, true), app.ErrInstallationNotFound,
		"policy's app is not automatically installed")
}
