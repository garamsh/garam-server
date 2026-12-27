package bot_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam/lib/grn"
)

// aBotWithAgent is a Bot whose spec.agent is agent.
func aBotWithAgent(agent string) []byte {
	return []byte(`{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot","metadata":{"namespace":"team-a","name":"reviewer"},` +
		`"spec":{"persona":{"role":"Reviewer"},"agent":` + agent + `}}`)
}

// agentAuth is the spec.agent.auth raw names, and whether it names one.
func agentAuth(t *testing.T, raw []byte) (string, bool) {
	t.Helper()
	var parsed struct {
		Spec struct {
			Agent map[string]any `json:"agent"`
		} `json:"spec"`
	}
	require.NoError(t, json.Unmarshal(raw, &parsed))
	auth, named := parsed.Spec.Agent["auth"].(string)
	return auth, named
}

// TestWithDefaultAgentAuth_GivesAnOrganizationsNewBotAnAPIKey holds
// garam-bot ADR 0097 decision 4: an organization's new Bot that names no
// auth reaches its model by a key, and the declaration it makes, still
// one interface 1 admits, says so. A subscription named is kept, and a
// person's bot and any other kind are left as they are.
func TestWithDefaultAgentAuth_GivesAnOrganizationsNewBotAnAPIKey(t *testing.T) {
	org := grn.New("acme", "instance", "place-1")

	raw, err := bot.WithDefaultAgentAuth(org, aBotWithAgent(`{"harness":"claude-code","model":"claude-sonnet-4-5"}`))
	require.NoError(t, err)
	auth, named := agentAuth(t, raw)
	assert.True(t, named)
	assert.Equal(t, bot.AgentAuthAPIKey, auth)
	store := &heldDeclarations{held: map[string]bot.Declaration{}}
	d, created, err := bot.Declare(t.Context(), store, nil, org, "reviewer", raw, bot.Reach{})
	require.NoError(t, err, "the declaration is one interface 1 admits")
	assert.True(t, created)
	auth, _ = agentAuth(t, d.Object.JSON())
	assert.Equal(t, "apiKey", auth, "the new organization bot's declaration carries auth: apiKey")

	raw, err = bot.WithDefaultAgentAuth(org, aBotWithAgent(`{"harness":"claude-code","auth":""}`))
	require.NoError(t, err)
	auth, _ = agentAuth(t, raw)
	assert.Equal(t, "apiKey", auth, "an empty auth is none")

	subscription := aBotWithAgent(`{"harness":"claude-code","auth":"subscription"}`)
	raw, err = bot.WithDefaultAgentAuth(org, subscription)
	require.NoError(t, err)
	assert.Equal(t, subscription, raw, "a subscription is chosen by naming it")

	personal := aBotWithAgent(`{"harness":"claude-code"}`)
	raw, err = bot.WithDefaultAgentAuth(grn.New("user-0f3c", "instance", "place-1"), personal)
	require.NoError(t, err)
	assert.Equal(t, personal, raw, "a person's bot is no organization's")

	class := []byte(`{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Workspace","metadata":{"namespace":"team-a","name":"c"},"spec":{}}`)
	raw, err = bot.WithDefaultAgentAuth(org, class)
	require.NoError(t, err)
	assert.Equal(t, class, raw)
}

func TestDeclare_RefusesASubscriptionForAClustersBot(t *testing.T) {
	subscription := aBotWithAgent(`{"harness":"claude-code","auth":"subscription"}`)
	store := &heldDeclarations{held: map[string]bot.Declaration{}}

	_, _, err := bot.Declare(t.Context(), store, nil, grn.New("acme", "instance", "place-1"), "reviewer", subscription, bot.Reach{})
	require.ErrorIs(t, err, bot.ErrClusterSubscription)
	assert.Empty(t, store.held)

	_, _, err = bot.Declare(t.Context(), store, nil, grn.New("user-0f3c", "instance", "place-1"), "reviewer", subscription, bot.Reach{})
	require.NoError(t, err, "a person's bot is no cluster's")
}

// TestIsNewDeclaration_TellsAMadeDeclarationFromItsNextGeneration
// holds that a drawn identifier and one g holds none under are new, and
// one it holds is not.
func TestIsNewDeclaration_TellsAMadeDeclarationFromItsNextGeneration(t *testing.T) {
	g := grn.New("acme", "instance", "place-1")
	store := &heldDeclarations{held: map[string]bot.Declaration{}}
	_, _, err := bot.Declare(t.Context(), store, nil, g, "reviewer", aBotWithAgent(`{"harness":"claude-code"}`), bot.Reach{})
	require.NoError(t, err)

	for id, want := range map[string]bool{"": true, "another": true, "reviewer": false} {
		got, err := bot.IsNewDeclaration(t.Context(), store, g, id)
		require.NoError(t, err)
		assert.Equal(t, want, got, "id %q", id)
	}
}
