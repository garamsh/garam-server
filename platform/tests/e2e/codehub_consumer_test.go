package e2e_test

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/grn"
)

// The issuer the stack's policy service trusts
// (deploy/local/docker-compose.yml x-identity-issuer), which the
// processes this suite starts name too, signing with the stack's key.
const stackIssuer = "http://garam.localhost:3001/api"

// codehub is the first-party service as this test plays it: the key its
// installations assert with, and clients for garam's machine listener
// and the stack's policy service.
type codehub struct {
	t       *testing.T
	key     *rsa.PrivateKey
	kid     string
	machine string
	garam   *http.Client
	policy  *http.Client
	decides string
}

// trusting answers a client that verifies its server against the PEM
// certificates in file.
func trusting(t *testing.T, file string) *http.Client {
	t.Helper()
	pem, err := os.ReadFile(file)
	require.NoError(t, err)
	roots := x509.NewCertPool()
	require.True(t, roots.AppendCertsFromPEM(pem), "%s holds no certificate", file)
	client := &http.Client{Timeout: 10 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}}
	t.Cleanup(client.CloseIdleConnections)
	return client
}

// answer reads a response's status and body.
func answer(t *testing.T, resp *http.Response, err error) (int, string) {
	t.Helper()
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(body)
}

// authenticate adds to form the assertion that names principal, signed
// with codehub's key (ADR-0129).
func (h *codehub) authenticate(principal grn.GRN, form url.Values) url.Values {
	h.t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: h.key},
		(&jose.SignerOptions{}).WithType("client-authentication+jwt").WithHeader("kid", h.kid))
	require.NoError(h.t, err)
	var jti [16]byte
	_, err = rand.Read(jti[:])
	require.NoError(h.t, err)
	now := time.Now().Unix()
	claims, err := json.Marshal(map[string]any{"iss": principal.String(), "sub": principal.String(),
		"aud": stackIssuer, "iat": now, "exp": now + 30, "jti": base64.RawURLEncoding.EncodeToString(jti[:])})
	require.NoError(h.t, err)
	signed, err := signer.Sign(claims)
	require.NoError(h.t, err)
	assertion, err := signed.CompactSerialize()
	require.NoError(h.t, err)
	form.Set("client_id", principal.String())
	form.Set("client_assertion_type", jwtBearer)
	form.Set("client_assertion", assertion)
	return form
}

// introspect asks the machine listener about token as principal.
func (h *codehub) introspect(principal grn.GRN, token string) string {
	h.t.Helper()
	resp, err := h.garam.PostForm(h.machine+"/oauth/introspect", h.authenticate(principal, url.Values{"token": {token}}))
	status, body := answer(h.t, resp, err)
	require.Equal(h.t, http.StatusOK, status, body)
	return body
}

// send posts body to path of the policy service with codehub's token.
func (h *codehub) send(token, path string, body any) (int, []byte, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequest(http.MethodPost, h.decides+path, bytes.NewReader(raw))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(contractHeader, contractVersion)
	resp, err := h.policy.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	got, err := io.ReadAll(resp.Body)
	return resp.StatusCode, got, err
}

// entity names a GRN the way the policy service's requests do.
func entity(id string) map[string]string { return map[string]string{"type": "grn", "id": id} }

// decide asks whether subject may do action on resource, and answers
// the status and the decision.
func (h *codehub) decide(token, subject, action, resource string) (int, bool, error) {
	status, body, err := h.send(token, "/access/v1/evaluation", map[string]any{
		"subject": entity(subject), "action": map[string]string{"name": action}, "resource": entity(resource)})
	if err != nil || status != http.StatusOK {
		return status, false, err
	}
	var got struct {
		Decision *bool `json:"decision"`
	}
	if err := json.Unmarshal(body, &got); err != nil || got.Decision == nil {
		return 0, false, err
	}
	return status, *got.Decision, nil
}

// requireDecision requires an answered decision of subject on resource.
func (h *codehub) requireDecision(token, subject, action, resource string, want bool) {
	h.t.Helper()
	status, got, err := h.decide(token, subject, action, resource)
	require.NoError(h.t, err)
	require.Equal(h.t, http.StatusOK, status, "%s %s on %s", subject, action, resource)
	assert.Equal(h.t, want, got, "%s %s on %s", subject, action, resource)
}

// devicePersonToken signs a CLI session in by the device grant the
// owner approves in the browser, and answers its access token.
func devicePersonToken(t *testing.T, c consumerClient, owner string) string {
	t.Helper()
	resp, err := http.PostForm(c.base+"/v1/auth/device", url.Values{"client_id": {"garam-cli"}})
	status, body := answer(t, resp, err)
	require.Equal(t, http.StatusOK, status, body)
	var started struct {
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
		Interval   int    `json:"interval"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &started))
	status, body = c.do(http.MethodPost, "/v1/auth/device/approval", owner,
		`{"userCode":"`+started.UserCode+`","approve":true}`)
	require.Equal(t, http.StatusNoContent, status, body)
	time.Sleep(time.Duration(started.Interval) * time.Second)
	resp, err = http.PostForm(c.base+"/v1/auth/device/token", url.Values{"client_id": {"garam-cli"},
		"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "device_code": {started.DeviceCode}})
	status, body = answer(t, resp, err)
	require.Equal(t, http.StatusOK, status, body)
	return field(t, body, "access_token")
}

// exchangedFor exchanges a session token for one of audience.
func exchangedFor(t *testing.T, api, session, audience string) string {
	t.Helper()
	resp, err := http.PostForm(api+"/oauth/token", url.Values{
		"grant_type":         {"urn:ietf:params:oauth:grant-type:token-exchange"},
		"subject_token":      {session},
		"subject_token_type": {"urn:ietf:params:oauth:token-type:access_token"},
		"audience":           {audience}})
	status, body := answer(t, resp, err)
	require.Equal(t, http.StatusOK, status, body)
	return field(t, body, "access_token")
}

// TestCodehubConsumer_TakesGaramAsIssuerAndDecisionPoint is codehub's
// use of a garam deployment across the built `serve api`, `serve
// machine` and the stack's policy service: its installation takes a
// token from the machine listener, the policy service trusts it, the
// memberships the platform's feed delivers decide codehub's questions,
// and codehub introspects a person's token. Every refusal stands beside
// the same question allowed, so a service that answers nothing does not
// read as one that refuses.
func TestCodehubConsumer_TakesGaramAsIssuerAndDecisionPoint(t *testing.T) {
	garam := buildGaram(t)
	p := prepareDatabase(t, buildPrincipalFixture(t))
	startPolicyFeed(t, garam, p.DatabaseURL)

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	public := jose.JSONWebKey{Key: &key.PublicKey, Algorithm: "RS256", Use: "sig"}
	thumbprint, err := public.Thumbprint(crypto.SHA256)
	require.NoError(t, err)
	public.KeyID = base64.RawURLEncoding.EncodeToString(thumbprint)
	keys, err := json.Marshal(map[string]any{"codehub": jose.JSONWebKeySet{Keys: []jose.JSONWebKey{public}}})
	require.NoError(t, err)
	keysFile := filepath.Join(t.TempDir(), "service-keys.json")
	require.NoError(t, os.WriteFile(keysFile, keys, 0o600))

	apiAddr, apiOps, machineAddr, machineHealth := freeAddr(t), freeAddr(t), freeAddr(t), freeAddr(t)
	shared := append([]string{"GARAM_DATABASE_URL=" + p.DatabaseURL,
		"GARAM_IDENTITY_ISSUER=" + stackIssuer, "GARAM_IDENTITY_SERVICE_KEYS_FILE=" + keysFile}, apiPolicyEnv(t)...)
	serve(t, garam, "api", append([]string{
		"GARAM_HTTP_ADDR=" + apiAddr, "GARAM_METRICS_ADDR=" + apiOps,
	}, shared...), "http://"+apiOps+readyPath)
	certFile, keyFile, kekFile, rootFile := machineKeyMaterialFiles(t)
	serve(t, garam, "machine", append([]string{
		"GARAM_MACHINE_ADDR=" + machineAddr, "GARAM_MACHINE_HEALTH_ADDR=" + machineHealth, "GARAM_METRICS_ADDR=" + freeAddr(t),
		"GARAM_MACHINE_TLS_CERT_FILE=" + certFile, "GARAM_MACHINE_TLS_KEY_FILE=" + keyFile,
		"GARAM_CA_KEY_FILE=" + kekFile, "GARAM_MACHINE_SERVER_ROOT_FILE=" + rootFile,
		"GARAM_MACHINE_ISSUER=https://" + machineAddr,
		"GARAM_MACHINE_TOKEN_URL=https://" + machineAddr + "/oauth/token",
	}, shared...), "http://"+machineHealth+readyPath)

	c := consumerClient{t: t, base: "http://" + apiAddr}
	owner := p.Session.Token
	suffix := uniqueSuffix(t)
	status, body := c.do(http.MethodPost, "/v1/orgs", owner, `{"name":"codehub-`+suffix+`"}`)
	require.Equal(t, http.StatusCreated, status, body)
	orgGRN := field(t, body, "grn")
	parsed, err := grn.Parse(orgGRN)
	require.NoError(t, err)
	slug := parsed.Identifier
	status, body = c.do(http.MethodPost, "/v1/orgs/"+slug+"/invitations", owner, `{"role":"member"}`)
	require.Equal(t, http.StatusCreated, status, body)
	memberSession := c.register(field(t, body, "token"), "hub-"+suffix)
	status, body = c.do(http.MethodGet, "/v1/me", memberSession, "")
	require.Equal(t, http.StatusOK, status, body)
	member := field(t, body, "grn")
	awaitDelivery(t, p.DatabaseURL)

	h := &codehub{t: t, key: key, kid: public.KeyID, machine: "https://" + machineAddr,
		garam: trusting(t, rootFile), policy: trusting(t, os.Getenv("GARAM_TEST_POLICY_CA")),
		decides: "https://" + os.Getenv("GARAM_TEST_POLICY_ADDR")}

	// The installation's token, verified as a consumer verifies it:
	// against the keys and the issuer the running api publishes.
	installation := grn.New(slug, "installation", "codehub")
	resp, err := h.garam.PostForm(h.machine+"/oauth/token", h.authenticate(installation,
		url.Values{"grant_type": {"client_credentials"}, "audience": {"policy"}}))
	status, body = answer(t, resp, err)
	require.Equal(t, http.StatusOK, status, body)
	token := field(t, body, "access_token")

	resp, err = http.Get(c.base + "/.well-known/openid-configuration")
	status, body = answer(t, resp, err)
	require.Equal(t, http.StatusOK, status, body)
	issuer := field(t, body, "issuer")
	resp, err = http.Get(c.base + "/oauth/jwks")
	status, body = answer(t, resp, err)
	require.Equal(t, http.StatusOK, status, body)
	var published jose.JSONWebKeySet
	require.NoError(t, json.Unmarshal([]byte(body), &published))
	signed, err := jose.ParseSigned(token, []jose.SignatureAlgorithm{jose.RS256})
	require.NoError(t, err)
	payload, err := signed.Verify(&published)
	require.NoError(t, err, "the api's published keys do not verify the machine listener's token")
	var claims struct{ Iss, Sub, Aud string }
	require.NoError(t, json.Unmarshal(payload, &claims))
	assert.Equal(t, issuer, claims.Iss)
	assert.Equal(t, installation.String(), claims.Sub)
	assert.Equal(t, "policy", claims.Aud)

	// The repository codehub feeds, under the organization the
	// platform fed.
	repo := "grn:" + slug + "/codehub/repo/" + strconv.FormatInt(time.Now().UnixNano(), 10)
	status, written, err := h.send(token, "/garam/policy/v1/entity-changes", map[string]any{"changes": []any{
		map[string]any{"entity": entity(repo), "sequence": "1",
			"upsert": map[string]any{"org": entity(orgGRN), "parents": []any{entity(orgGRN)}}}}})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status, "%s", written)
	require.Contains(t, strings.ReplaceAll(string(written), " ", ""), `"written":1`)

	h.requireDecision(token, member, "codehub:repo.read", repo, true)
	h.requireDecision(token, "grn:root/iam/user/stranger-"+suffix, "codehub:repo.read", repo, false)
	h.requireDecision(token, member, "codehub:repo.write", repo, false)
	h.requireDecision(token, p.UserGRN, "codehub:repo.write", repo, true)

	status, batch, err := h.send(token, "/access/v1/evaluations", map[string]any{
		"subject": entity(member), "resource": entity(repo), "evaluations": []any{
			map[string]any{"action": map[string]string{"name": "codehub:repo.read"}, "context": map[string]string{"path": "src/a"}},
			map[string]any{"action": map[string]string{"name": "codehub:repo.write"}, "context": map[string]string{"path": "docs/b"}}}})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status, "%s", batch)
	var answered struct {
		Evaluations []struct{ Decision bool }
	}
	require.NoError(t, json.Unmarshal(batch, &answered))
	require.Len(t, answered.Evaluations, 2)
	assert.Equal(t, [2]bool{true, false}, [2]bool{answered.Evaluations[0].Decision, answered.Evaluations[1].Decision})

	// A person's token for codehub reads active to codehub, and the
	// same session's token for another audience does not.
	session := devicePersonToken(t, c, owner)
	var read struct {
		Active   bool
		Sub, Aud string
	}
	require.NoError(t, json.Unmarshal([]byte(h.introspect(installation, exchangedFor(t, c.base, session, "codehub"))), &read))
	assert.True(t, read.Active)
	assert.Equal(t, p.UserGRN, read.Sub)
	assert.Equal(t, "codehub", read.Aud)
	assert.JSONEq(t, `{"active":false}`, h.introspect(installation, exchangedFor(t, c.base, session, "policy")))

	// The member leaves: the delivery loop takes the role link away,
	// and the answer turns to a deny while the owner's stays an allow.
	status, body = c.do(http.MethodDelete, "/v1/orgs/"+slug+"/members/"+url.PathEscape(member), owner, "")
	require.Equal(t, http.StatusNoContent, status, body)
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		status, allowed, err := h.decide(token, member, "codehub:repo.read", repo)
		assert.NoError(collect, err)
		assert.Equal(collect, http.StatusOK, status)
		assert.False(collect, allowed, "the removed member still reads")
	}, 30*time.Second, 500*time.Millisecond)
	h.requireDecision(token, p.UserGRN, "codehub:repo.read", repo, true)
}
