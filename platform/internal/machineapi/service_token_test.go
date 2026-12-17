package machineapi_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
)

const (
	serviceSubject  = bot.BotTokenPrefix + "subject"
	serviceAudience = "codehub.test"
)

// serviceForm is a well-formed exchange of a bot's token for a token
// of a deployment's audience (ADR-0209).
func serviceForm() url.Values {
	return url.Values{
		"grant_type":           {bot.GrantTypeTokenExchange},
		"subject_token":        {serviceSubject},
		"subject_token_type":   {bot.TokenTypeAccessToken},
		"requested_token_type": {bot.TokenTypeJWT},
		"audience":             {serviceAudience},
	}
}

// exchangeService posts form with key's proof naming the subject token
// by ath, the nonce learnt from a first refusal.
func exchangeService(t *testing.T, base string, form url.Values, key *dpoptest.Key) (*http.Response, string) {
	t.Helper()
	client := anonymous(t)
	nonce := nonceFor(t, client, base, key)
	return exchangeProved(t, client, base, form.Encode(),
		key.Proof(t, http.MethodPost, connectionTokenURL, nonce, serviceSubject))
}

// TestExchangeServiceToken_AnswersABearerJWT is the success path from
// the wire: the subject, the audience and the proof's key reach the
// bot service, and the answer is a Bearer token of type jwt.
func TestExchangeServiceToken_AnswersABearerJWT(t *testing.T) {
	bots := &connectionClusters{}
	base := serveBotExchange(t, bots, &assertionService{})
	key := dpoptest.NewKey(t)

	resp, body := exchangeService(t, base, serviceForm(), key)
	require.Equal(t, http.StatusOK, resp.StatusCode, body)
	assert.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
	var token map[string]any
	require.NoError(t, json.Unmarshal([]byte(body), &token))
	assert.Equal(t, map[string]any{
		"access_token": "signed.service.token", "token_type": "Bearer", "expires_in": float64(3600),
		"issued_token_type": bot.TokenTypeJWT,
	}, token)
	require.NotNil(t, bots.serviceExchange)
	assert.Equal(t, serviceSubject, bots.serviceExchange.SubjectToken)
	assert.Equal(t, serviceAudience, bots.serviceExchange.Audience)
	assert.Equal(t, key.Thumbprint(t), bots.serviceExchange.KeyThumbprint)
	assert.Nil(t, bots.exchange, "no bot token exchange ran")
}

// TestExchangeServiceToken_RequiresAProofNamingTheSubjectToken holds
// ADR-0191 decision 3: a proof without the token's hash reaches
// nothing.
func TestExchangeServiceToken_RequiresAProofNamingTheSubjectToken(t *testing.T) {
	bots := &connectionClusters{}
	base := serveBotExchange(t, bots, &assertionService{})
	client, key := anonymous(t), dpoptest.NewKey(t)
	nonce := nonceFor(t, client, base, key)

	resp, body := exchangeProved(t, client, base, serviceForm().Encode(),
		key.Proof(t, http.MethodPost, connectionTokenURL, nonce, ""))
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode, body)
	assert.Equal(t, "invalid_dpop_proof", oauthError(t, body))
	resp, body = exchangeProved(t, client, base, serviceForm().Encode())
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode, body)
	assert.NotEmpty(t, resp.Header.Get(dpop.NonceHeader))
	assert.Nil(t, bots.serviceExchange)
}

// TestExchangeServiceToken_RefusesAFormOutsideTheExchange holds each
// form refusal to serviceForm as its control.
func TestExchangeServiceToken_RefusesAFormOutsideTheExchange(t *testing.T) {
	bots := &connectionClusters{}
	base := serveBotExchange(t, bots, &assertionService{})
	resp, body := exchangeService(t, base, serviceForm(), dpoptest.NewKey(t))
	require.Equal(t, http.StatusOK, resp.StatusCode, "the control: %s", body)
	bots.serviceExchange = nil

	for _, tc := range []struct {
		name, field, value, code string
	}{
		{"an actor token", "actor_token", actorValue, "invalid_request"},
		{"a client_id", "client_id", connectedGRN.String(), "invalid_request"},
		{"a resource", "resource", "https://codehub.test", "invalid_target"},
		{"a scope", "scope", "run", "invalid_scope"},
		{"another requested token type", "requested_token_type", bot.TokenTypeAccessToken, "invalid_request"},
		{"no subject token", "subject_token", "", "invalid_request"},
		{"no audience", "audience", "", "invalid_target"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			form := serviceForm()
			form.Set(tc.field, tc.value)
			resp, body := exchangeService(t, base, form, dpoptest.NewKey(t))
			assert.Equal(t, http.StatusBadRequest, resp.StatusCode, body)
			assert.Equal(t, tc.code, oauthError(t, body))
			assert.NotContains(t, body, serviceSubject)
		})
	}
	assert.Nil(t, bots.serviceExchange, "no refused form reached the bot service")
}

// TestExchangeServiceToken_TranslatesTheDomainsRefusals maps each
// domain answer to its OAuth status and code.
func TestExchangeServiceToken_TranslatesTheDomainsRefusals(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"a refused audience", bot.ErrServiceAudienceRefused, http.StatusBadRequest, "invalid_target"},
		{"a subject token not live", bot.ErrBotTokenInvalid, http.StatusBadRequest, "invalid_request"},
		{"another key's proof", bot.ErrProofKeyNotBound, http.StatusBadRequest, "invalid_dpop_proof"},
		{"a bot not placed", bot.ErrBotNotPlaced, http.StatusBadRequest, "invalid_request"},
		{"no issuer", bot.ErrServiceTokensUnavailable, http.StatusServiceUnavailable, "temporarily_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := serveBotExchange(t, &connectionClusters{err: tc.err}, &assertionService{})
			key := dpoptest.NewKey(t)
			// The nonce round trip is refused by the nonce alone,
			// before the domain is asked.
			resp, body := exchangeService(t, base, serviceForm(), key)
			assert.Equal(t, tc.status, resp.StatusCode, body)
			assert.Equal(t, tc.code, oauthError(t, body))
		})
	}
}
