package machineapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/machineapi"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam-server/platform/internal/workload"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	delegationSubject  = app.TokenPrefix + "device"
	delegationActor    = "bot.assertion.jwt"
	delegationProof    = "service.account.jwt"
	delegationAudience = "https://tracker.test"
)

var (
	delegationBot   = grn.New("acme", bot.BotServiceType, "decl-a")
	delegationOwner = grn.Org("acme")
)

// delegationForm is a well-formed cluster exchange for a bot's token
// (ADR-0362 decisions 3 and 8).
func delegationForm() url.Values {
	return url.Values{
		"grant_type":            {bot.GrantTypeTokenExchange},
		"subject_token":         {delegationSubject},
		"subject_token_type":    {bot.TokenTypeAccessToken},
		"actor_token":           {delegationActor},
		"actor_token_type":      {bot.TokenTypeBotAssertion},
		"client_assertion":      {delegationProof},
		"client_assertion_type": {workload.AssertionTypeKubernetes},
		"requested_token_type":  {bot.TokenTypeJWT},
		"audience":              {delegationAudience},
		"scope":                 {"tracker:issues:read"},
	}
}

// credentialEvents is the credential audit in memory.
type credentialEvents struct {
	mu     sync.Mutex
	events []audit.Credential
}

func (c *credentialEvents) RecordCredential(_ context.Context, e audit.Credential) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, e)
	return nil
}

func (c *credentialEvents) all() []audit.Credential {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]audit.Credential(nil), c.events...)
}

// serveDelegation serves /oauth/token with bots as the bot domain,
// recording credential events in events.
func serveDelegation(t *testing.T, bots *connectionClusters, events *credentialEvents) string {
	t.Helper()
	server := machineapi.NewServer(&botService{}, &assertionService{}, &messageService{}, unwatched(t),
		nil, nil, nil, nil, nil, stubKeyring{}).
		WithInstances(bots, bots, operator.NewTokenEndpoint(connectionTokenURL, ""), "").
		WithCredentialAudit(events)
	base, _ := serveTLS(t, server, connectedGRN)
	return base
}

// exchangeProved posts body to the token endpoint with each of proofs
// in a DPoP header.
func exchangeProved(t *testing.T, client *http.Client, base, body string, proofs ...string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, base+"/oauth/token", strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, proof := range proofs {
		req.Header.Add(dpop.Header, proof)
	}
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	got, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp, string(got)
}

// TestExchange_TheOldShapesAreRefused holds that the two exchanges the
// delegated token replaced, an opaque bot token and a bot's service
// token bound to no key, are each refused invalid_request and reach
// nothing.
func TestExchange_TheOldShapesAreRefused(t *testing.T) {
	key := dpoptest.NewKey(t)
	// Spelled apart so that no source holds the old prefix whole.
	old := "garam_" + "bt_" + strings.Repeat("ab", 32)
	for name, form := range map[string]url.Values{
		"a bot token": {
			"grant_type":         {bot.GrantTypeTokenExchange},
			"subject_token":      {delegationBot.String()},
			"subject_token_type": {"urn:garam:params:oauth:token-type:bot"},
			"actor_token":        {delegationSubject},
			"actor_token_type":   {bot.TokenTypeAccessToken},
		},
		"a service token": {
			"grant_type":           {bot.GrantTypeTokenExchange},
			"subject_token":        {old},
			"subject_token_type":   {bot.TokenTypeAccessToken},
			"requested_token_type": {bot.TokenTypeJWT},
			"audience":             {delegationAudience},
		},
	} {
		bots, events := &connectionClusters{delegated: issuedDelegation()}, &credentialEvents{}
		base := serveDelegation(t, bots, events)
		proof := key.Proof(t, http.MethodPost, connectionTokenURL, "", "")
		resp, body := exchangeProved(t, anonymous(t), base, form.Encode(), proof)
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode, name+": "+body)
		assert.Equal(t, "invalid_request", oauthError(t, body), name)
		assert.Nil(t, bots.delegation, name+": nothing is issued")
	}
}

// issuedDelegation is what the domain answers a granted exchange.
func issuedDelegation() bot.Delegated {
	return bot.Delegated{Owner: delegationOwner, Bot: delegationBot, Device: connectedGRN,
		Audience: delegationAudience, Token: "signed.delegation", ExpiresIn: signer.MaxDelegationLifetime,
		ExpiresAt: time.Now().Add(signer.MaxDelegationLifetime)}
}

// TestExchangeDelegation_AnswersADPoPJWTAndRecordsWhoForWhom is the
// success path from the wire: every part of the form reaches the bot
// domain, the answer is a DPoP token of type jwt, and the credential
// event names owner, bot, device and audience (ADR-0362 decision 4).
func TestExchangeDelegation_AnswersADPoPJWTAndRecordsWhoForWhom(t *testing.T) {
	bots, events := &connectionClusters{delegated: issuedDelegation()}, &credentialEvents{}
	base := serveDelegation(t, bots, events)

	resp, body := exchangeProved(t, anonymous(t), base, delegationForm().Encode())
	require.Equal(t, http.StatusOK, resp.StatusCode, body)
	assert.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
	var token map[string]any
	require.NoError(t, json.Unmarshal([]byte(body), &token))
	assert.Equal(t, map[string]any{
		"access_token": "signed.delegation", "token_type": "DPoP", "expires_in": float64(600),
		"issued_token_type": bot.TokenTypeJWT,
	}, token)
	require.NotNil(t, bots.delegation)
	assert.Equal(t, bot.DelegationExchange{
		SubjectToken: delegationSubject, BotAssertion: delegationActor, WorkloadProof: delegationProof,
		WorkloadProofType: workload.AssertionTypeKubernetes, Audience: delegationAudience,
		Scope: "tracker:issues:read",
	}, *bots.delegation)

	recorded := events.all()
	require.Len(t, recorded, 1)
	assert.Equal(t, delegationBot, recorded[0].Subject())
	assert.Equal(t, audit.CredentialBotDelegation, recorded[0].Kind())
	assert.Equal(t, audit.OutcomeIssued, recorded[0].Outcome())
	named, ok := recorded[0].Delegation()
	require.True(t, ok)
	assert.Equal(t, audit.Delegation{Owner: delegationOwner, Device: connectedGRN, Audience: delegationAudience}, named)
}

// TestExchangeDelegation_RecordsARefusalUnderTheBotOrElseTheDevice
// holds that a refused exchange is recorded under whatever it named:
// the bot where garam read one, the device where only that, and
// nothing where it read no device.
func TestExchangeDelegation_RecordsARefusalUnderTheBotOrElseTheDevice(t *testing.T) {
	for _, tc := range []struct {
		name     string
		answered bot.Delegated
		subject  *grn.GRN
	}{
		{"a bot read", bot.Delegated{Owner: delegationOwner, Bot: delegationBot, Device: connectedGRN,
			Audience: delegationAudience}, &delegationBot},
		{"a device alone", bot.Delegated{Owner: delegationOwner, Device: connectedGRN,
			Audience: delegationAudience}, &connectedGRN},
		{"nothing", bot.Delegated{Audience: delegationAudience}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bots := &connectionClusters{delegated: tc.answered, err: bot.ErrBotNotPlaced}
			events := &credentialEvents{}
			resp, body := exchangeProved(t, anonymous(t), serveDelegation(t, bots, events),
				delegationForm().Encode())
			assert.Equal(t, http.StatusBadRequest, resp.StatusCode, body)
			recorded := events.all()
			if tc.subject == nil {
				assert.Empty(t, recorded)
				return
			}
			require.Len(t, recorded, 1)
			assert.Equal(t, *tc.subject, recorded[0].Subject())
			assert.Equal(t, audit.OutcomeRefused, recorded[0].Outcome())
			named, ok := recorded[0].Delegation()
			require.True(t, ok)
			assert.Equal(t, connectedGRN, named.Device)
		})
	}
}

// TestExchangeDelegation_RefusesAFormOutsideTheExchange holds each form
// refusal to delegationForm as its control.
func TestExchangeDelegation_RefusesAFormOutsideTheExchange(t *testing.T) {
	bots := &connectionClusters{delegated: issuedDelegation()}
	base := serveDelegation(t, bots, &credentialEvents{})
	resp, body := exchangeProved(t, anonymous(t), base, delegationForm().Encode())
	require.Equal(t, http.StatusOK, resp.StatusCode, "the control: %s", body)
	bots.delegation = nil

	for _, tc := range []struct {
		name, field, value, code string
	}{
		{"a client_id", "client_id", connectedGRN.String(), "invalid_request"},
		{"a client secret", "client_secret", "s", "invalid_request"},
		{"a resource", "resource", "https://tracker.test", "invalid_target"},
		{"another requested token type", "requested_token_type", bot.TokenTypeAccessToken, "invalid_request"},
		{"another subject token type", "subject_token_type", "urn:garam:params:oauth:token-type:bot", "invalid_request"},
		{"no subject token", "subject_token", "", "invalid_request"},
		{"no actor token", "actor_token", "", "invalid_request"},
		{"no workload proof", "client_assertion", "", "invalid_client"},
		{"no workload proof type", "client_assertion_type", "", "invalid_client"},
		{"no audience", "audience", "", "invalid_target"},
		{"no scope", "scope", "", "invalid_scope"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			form := delegationForm()
			form.Set(tc.field, tc.value)
			resp, body := exchangeProved(t, anonymous(t), base, form.Encode())
			assert.Equal(t, http.StatusBadRequest, resp.StatusCode, body)
			assert.Equal(t, tc.code, oauthError(t, body))
			assert.NotContains(t, body, delegationSubject)
		})
	}
	assert.Nil(t, bots.delegation, "no refused form reached the bot domain")
}

// TestExchangeDelegation_TranslatesTheDomainsRefusals maps each domain
// answer to its OAuth status and code.
func TestExchangeDelegation_TranslatesTheDomainsRefusals(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"a dead subject token", bot.ErrSubjectTokenRefused, http.StatusBadRequest, "invalid_request"},
		{"an unproved workload", bot.ErrWorkloadUnproved, http.StatusBadRequest, "invalid_client"},
		{"a refused bot assertion", bot.ErrBotAssertionRefused, http.StatusBadRequest, "invalid_request"},
		{"a bot not placed", bot.ErrBotNotPlaced, http.StatusBadRequest, "invalid_request"},
		{"a refused audience", bot.ErrServiceAudienceRefused, http.StatusBadRequest, "invalid_target"},
		{"a refused scope", bot.ErrScopeRefused, http.StatusBadRequest, "invalid_scope"},
		{"an owner not the bot's", identity.ErrNotDelegable, http.StatusBadRequest, "invalid_request"},
		{"a bot switched off", identity.ErrBotSwitchedOff, http.StatusBadRequest, "invalid_request"},
		{"no issuer", bot.ErrDelegationsUnavailable, http.StatusServiceUnavailable, "temporarily_unavailable"},
		{"a store fault", errorx.Wrap(errors.New("down"), "store", errorx.KindInternal),
			http.StatusInternalServerError, "server_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bots := &connectionClusters{err: tc.err}
			resp, body := exchangeProved(t, anonymous(t), serveDelegation(t, bots, &credentialEvents{}),
				delegationForm().Encode())
			assert.Equal(t, tc.status, resp.StatusCode, body)
			assert.Equal(t, tc.code, oauthError(t, body))
		})
	}
}
