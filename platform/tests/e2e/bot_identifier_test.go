package e2e_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	// identifierIssuer is garam's own audience in this test's servers.
	identifierIssuer = "http://garam.localhost:3001/api"
	clusterIssuer    = "https://oidc.cluster.example"
	clusterSubject   = "system:serviceaccount:garam:connector"
)

// signedJWT signs claims under kid.
func signedJWT(t *testing.T, key any, alg jose.SignatureAlgorithm, options *jose.SignerOptions, claims map[string]any) string {
	t.Helper()
	s, err := jose.NewSigner(jose.SigningKey{Algorithm: alg, Key: key}, options)
	require.NoError(t, err)
	raw, err := json.Marshal(claims)
	require.NoError(t, err)
	signed, err := s.Sign(raw)
	require.NoError(t, err)
	out, err := signed.CompactSerialize()
	require.NoError(t, err)
	return out
}

// provedConnector is a registered connector whose workload proves it.
type provedConnector struct {
	*connector
	t        *testing.T
	record   string
	tokenURL string
	workload *ecdsa.PrivateKey
}

// proveConnector registers c by registrationToken with a workload key.
func proveConnector(t *testing.T, c *connector, record, registrationToken, tokenURL string) provedConnector {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	raw, err := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
		{Key: &key.PublicKey, KeyID: "workload", Algorithm: "ES256", Use: "sig"}}})
	require.NoError(t, err)
	var jwks map[string]any
	require.NoError(t, json.Unmarshal(raw, &jwks))
	status, answer := c.registerWith(registrationToken, map[string]any{"kind": "kubernetes",
		"issuer": clusterIssuer, "subject": clusterSubject, "jwks": jwks})
	require.Equal(t, http.StatusCreated, status, "%v", answer)
	return provedConnector{connector: c, t: t, record: record, tokenURL: tokenURL, workload: key}
}

// delegated asks for bot's token at garam's own routes, bound to key.
func (c provedConnector) delegated(bot, scope string, key *ecdsa.PrivateKey) (int, map[string]any) {
	c.t.Helper()
	actor, err := c.exchange(c.record, c.tokenURL)
	require.NoError(c.t, err)
	now := time.Now()
	resp, err := c.client.PostForm(c.tokenURL, url.Values{
		"grant_type":    {"urn:ietf:params:oauth:grant-type:token-exchange"},
		"subject_token": {actor}, "subject_token_type": {"urn:ietf:params:oauth:token-type:access_token"},
		"actor_token": {signedJWT(c.t, c.key, jose.RS256, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", c.kid), map[string]any{
			"iss": c.record, "sub": bot, "aud": c.tokenURL, "jti": rand.Text(), "iat": now.Unix(), "exp": now.Add(time.Minute).Unix(),
			"cnf": map[string]any{"jwk": jose.JSONWebKey{Key: &key.PublicKey}}})},
		"actor_token_type":      {"urn:ietf:params:oauth:token-type:jwt"},
		"client_assertion_type": {"urn:garam:params:oauth:client-assertion-type:kubernetes-service-account"},
		"client_assertion": {signedJWT(c.t, c.workload, jose.ES256, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "workload"), map[string]any{
			"iss": clusterIssuer, "sub": clusterSubject, "aud": []string{c.tokenURL}, "iat": now.Unix(), "exp": now.Add(10 * time.Minute).Unix()})},
		"requested_token_type": {"urn:ietf:params:oauth:token-type:jwt"},
		"audience":             {identifierIssuer}, "scope": {scope},
	})
	require.NoError(c.t, err)
	defer func() { _ = resp.Body.Close() }()
	var answer map[string]any
	require.NoError(c.t, json.NewDecoder(resp.Body).Decode(&answer))
	return resp.StatusCode, answer
}

// askBound sends a request to garam's api with token, proved by key.
func askBound(t *testing.T, api, method, path, body, token string, key *ecdsa.PrivateKey) (int, string) {
	t.Helper()
	hash := sha256.Sum256([]byte(token))
	proof := signedJWT(t, key, jose.ES256, (&jose.SignerOptions{EmbedJWK: true}).WithType("dpop+jwt"), map[string]any{
		"htm": method, "htu": identifierIssuer + path, "iat": time.Now().Unix(), "jti": rand.Text(),
		"ath": base64.RawURLEncoding.EncodeToString(hash[:])})
	req, err := http.NewRequest(method, api+path, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Authorization", "DPoP "+token)
	req.Header.Set("DPoP", proof)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(answer)
}

func envOf(t *testing.T, env []string, name string) string {
	t.Helper()
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, name+"="); ok {
			return v
		}
	}
	t.Fatalf("%s is not set", name)
	return ""
}

// TestBotIdentifier_NamesOneBotThroughTheBuiltServers holds the built
// servers to it: a registered bot's identifier is no declaration's, a
// connector gets a token for the bots declared on it alone, also where
// a row was written past garam, and a declared bot works as it did.
func TestBotIdentifier_NamesOneBotThroughTheBuiltServers(t *testing.T) {
	bin, env, c, tokenURL, slug := startFixtureStack(t, "GARAM_IDENTITY_ISSUER="+identifierIssuer)
	api, db := envOf(t, env, "GARAM_FIXTURE_API_URL"), envOf(t, env, "GARAM_FIXTURE_DATABASE_URL")
	owner := envOf(t, env, "GARAM_FIXTURE_SESSION_TOKEN")
	client := consumerClient{t: t, base: api}
	base := "/v1/orgs/" + slug
	ask := func(want int, method, path, body string) string {
		t.Helper()
		status, answer := client.do(method, base+path, owner, body)
		require.Equal(t, want, status, answer)
		return answer
	}
	registered := field(t, ask(http.StatusCreated, "POST", "/registered-bots", `{"name":"Mine","soul":"x","isolation":"on_this_pc"}`), "grn")
	id := registered[strings.LastIndex(registered, "/")+1:]
	ask(http.StatusOK, "POST", "/registered-bots/"+id+"/approval", `{"soulVersion":1}`)
	awaitDelivery(t, db)
	person := field(t, func() string { _, me := client.do("GET", "/v1/me", owner, ""); return me }(), "grn")
	page := field(t, ask(http.StatusCreated, "POST", "/cowork/pages", `{"title":"Plan","kind":"page","body":"one"}`), "id")
	ask(http.StatusOK, "PUT", "/cowork/nodes/"+page+"/sharing", `{"listedOnly":true,"shares":[{"recipient":"`+person+`","role":"manage"},{"recipient":"`+registered+`","role":"edit"}]}`)
	ask(http.StatusCreated, "POST", "/registered-bots/"+id+"/mail", `{"body":"hello"}`)
	awaitDelivery(t, db)

	code, minted := clusterFixture(t, bin, env, "mint-token")
	require.Equal(t, 0, code, "%v", minted)
	record := minted["cluster"].(string)
	connected := proveConnector(t, c, record, minted["registrationToken"].(string), tokenURL)
	reporting, err := c.exchange(record, tokenURL)
	require.NoError(t, err)
	c.reportModelRoute(reporting)
	declare := func(id string) (int, map[string]any) {
		file := filepath.Join(t.TempDir(), "declaration.json")
		require.NoError(t, os.WriteFile(file, []byte(`{"cluster":"`+record+`","id":"`+id+`","object":{"apiVersion":"bot.garam.sh/v1alpha1",
			"kind":"Bot","metadata":{"namespace":"team-a","name":"`+id+`"},"spec":{"persona":{"role":"Reviewer"},
			"agent":{"harness":"claude-code","auth":"apiKey"}}}}`), 0o600))
		return clusterFixture(t, bin, env, "declare", file)
	}
	code, refused := declare(id)
	assert.NotEqual(t, 0, code, "%v", refused)
	code, absent := declare("reg-0000000000000000")
	assert.NotEqual(t, 0, code, "%v", absent)
	assert.Equal(t, strings.ReplaceAll(text(t, refused), id, ""), strings.ReplaceAll(text(t, absent), "reg-0000000000000000", ""),
		"the answer tells nothing of the bots there are")

	// A row under the identifier written past garam.
	pg, err := pgx.Connect(t.Context(), db)
	require.NoError(t, err)
	defer func() { _ = pg.Close(t.Context()) }()
	_, err = pg.Exec(t.Context(), `ALTER TABLE bot_declarations DISABLE TRIGGER bot_declarations_bot_identifier;
		INSERT INTO bot_declaration_ids (id) VALUES ('`+id+`');
		INSERT INTO bot_declarations (id, instance_grn, generation, kind, namespace, name, object, last_seq, tombstoned, created_at, updated_at)
		VALUES ('`+id+`', '`+record+`', 1, 'Bot', 'team-a', 'stored', '{"spec":{}}', 0, false, now(), now());
		ALTER TABLE bot_declarations ENABLE TRIGGER bot_declarations_bot_identifier`)
	require.NoError(t, err)
	awaitDelivery(t, db)
	actor, err := connected.exchange(record, tokenURL)
	require.NoError(t, err)
	status, answer := connected.exchangeBot(tokenURL, actor, registered, "")
	assert.Equal(t, http.StatusBadRequest, status, "the connector's token for it: %v", answer["error"])
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	const scope = "iam:document.read iam:document.write iam:message.send"
	status, answer = connected.delegated(registered, scope, key)
	assert.NotEqual(t, http.StatusOK, status, "a delegated token for it")
	require.NotContains(t, answer, "access_token")

	// The control: a bot declared on the instance works as it did.
	code, placed := declare("decl-control")
	require.Equal(t, 0, code, "%v", placed)
	awaitDelivery(t, db)
	declared := "grn:" + slug + "/iam/bot/decl-control"
	status, answer = connected.exchangeBot(tokenURL, actor, declared, "")
	assert.Equal(t, http.StatusOK, status, "%v", answer["error"])
	status, answer = connected.delegated(declared, scope, key)
	require.Equal(t, http.StatusOK, status, "%v", answer["error"])
	token := answer["access_token"].(string)
	status, own := askBound(t, api, "GET", base+"/registered-bots/decl-control/mail", "", token, key)
	assert.Equal(t, http.StatusOK, status, "its own mail: %s", own)
	others := map[string]struct{ method, path, body string }{
		"a page shared with another bot":  {"GET", "/cowork/pages/" + page, ""},
		"writing to it":                   {"PATCH", "/cowork/pages/" + page, `{"title":"Other","version":1}`},
		"another bot's mail":              {"GET", "/registered-bots/" + id + "/mail", ""},
		"another bot's chat":              {"GET", "/registered-bots/" + id + "/chat", ""},
		"what is shared with another bot": {"GET", "/registered-bots/" + id + "/cowork/shared", ""},
	}
	for name, r := range others {
		status, got := askBound(t, api, r.method, base+r.path, r.body, token, key)
		assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, status, "%s: %s", name, got)
	}

	// A token given before is read against the identifier at each request.
	others["its own mail"] = struct{ method, path, body string }{"GET", "/registered-bots/decl-control/mail", ""}
	_, err = pg.Exec(t.Context(), `UPDATE bot_identifiers SET kind = 'registered' WHERE grn = $1`, declared)
	require.NoError(t, err)
	for name, r := range others {
		status, got := askBound(t, api, r.method, base+r.path, r.body, token, key)
		assert.Equal(t, http.StatusUnauthorized, status, "%s: %s", name, got)
	}
}

// text is a fixture's answer as one string.
func text(t *testing.T, answer map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(answer)
	require.NoError(t, err)
	return string(raw)
}
