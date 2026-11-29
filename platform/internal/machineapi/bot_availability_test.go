package machineapi_test

import (
	"context"
	"net/http"
	neturl "net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/platform/internal/bot"
	"github.com/garamsh/garam/platform/internal/machineapi"
	"github.com/garamsh/garam/platform/internal/org"
)

// judgements answers one bot's availability, as the store keeps it.
type judgements struct {
	bot.AvailabilityStore
	kept bot.Availability
}

func (j judgements) BotPlace(_ context.Context, g grn.GRN) (grn.GRN, error) {
	if g != j.kept.Bot {
		return grn.GRN{}, bot.ErrBotNotFound
	}
	return j.kept.Place, nil
}

func (judgements) EvaluateAvailability(context.Context, grn.GRN, *time.Time) error { return nil }

func (j judgements) Availability(context.Context, grn.GRN) (bot.Availability, error) {
	return j.kept, nil
}

type noContacts struct{}

func (noContacts) LastContact(context.Context, grn.GRN) (*time.Time, error) { return nil, nil }

// TestServer_AnswersABotsAvailabilityToAnAgentOfItsOrganizationOnly
// holds ADR-0197 decision 6 at the machine route: an agent the policy
// permits `iam:bot.read` on its organization reads it, a policy-denied
// agent and an agent of another organization are answered 404 as a bot
// declared nowhere is, and the agent of another organization is not
// even asked of the policy.
func TestServer_AnswersABotsAvailabilityToAnAgentOfItsOrganizationOnly(t *testing.T) {
	reader := agentGRN("acme", "9f8e7d6c5b4a3021")
	foreign := agentGRN("other", "0a1b2c3d4e5f6071")
	target := bot.BotGRN("acme", "rev")
	store := judgements{kept: bot.Availability{
		Bot: target, Place: grn.New("acme", "instance", "place-1"), Version: 4,
		Since:   time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC),
		Verdict: bot.Verdict{Status: bot.AvailabilityTrue, Reason: "Available"},
	}}
	svc := bot.NewAvailabilityService(store, noContacts{}, bot.AvailabilityConfig{})
	path := "/bots/" + neturl.PathEscape(target.String()) + "/availability"

	serve := func(caller grn.GRN, decisions *decider) (string, *http.Client) {
		return serveTLS(t, machineapi.NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, stubKeyring{}).
			WithSendPolicy(decisions, holding(caller)).WithBotAvailability(svc), caller)
	}

	allowed := allowing([2]grn.GRN{reader, grn.Org("acme")})
	url, client := serve(reader, allowed)
	status, body := send(t, client, http.MethodGet, url+path, "")
	require.Equal(t, http.StatusOK, status, body)
	assert.Contains(t, body, `"reason":"Available"`)
	require.Len(t, allowed.asked, 1)
	assert.Equal(t, org.ActionBotRead, allowed.asked[0].Action)

	status, _ = send(t, client, http.MethodGet, url+"/bots/"+neturl.PathEscape(bot.BotGRN("acme", "nobody").String())+"/availability", "")
	assert.Equal(t, http.StatusNotFound, status, "a bot declared nowhere")

	url, client = serve(reader, allowing())
	status, _ = send(t, client, http.MethodGet, url+path, "")
	assert.Equal(t, http.StatusNotFound, status, "a policy-denied agent learns nothing of the bot")

	asked := allowing([2]grn.GRN{foreign, grn.Org("other")})
	url, client = serve(foreign, asked)
	status, _ = send(t, client, http.MethodGet, url+path, "")
	assert.Equal(t, http.StatusNotFound, status, "an agent of another organization")
	assert.Empty(t, asked.asked, "the policy was not asked about another organization's bot")
}
