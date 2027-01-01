package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/orgevent"
	orgeventpg "github.com/garamsh/garam-server/platform/internal/orgevent/postgres"
	connection "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam/lib/grn"
)

// modelEvent is a gateway event e of the Bot declared as id, at at.
func modelEvent(e, id string, at time.Time, requests int64) connection.UsageEvent {
	return connection.UsageEvent{ID: e, Source: "/sluice/node-a", Type: connection.UsageTypeLLMUsage, Time: at,
		Data: connection.UsageData{DeclarationID: id, Route: "anthropic", Model: "claude-sonnet",
			Requests: requests, InputTokens: 10 * requests, OutputTokens: 5 * requests}}
}

// TestBotModelUsage_KeepsAnEventOnceForABotPlacedOnTheRecord holds
// REP-14 at the store: an event is kept once by the record, its source
// and its id, only where it names a Bot declaration placed on the
// record, and sums by bot, route and model for the month; a limit is an
// event of the organization (garam#3103).
func TestBotModelUsage_KeepsAnEventOnceForABotPlacedOnTheRecord(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := botpg.New(p, keySpace(t, p))
	records := declarationRecords(t, p, 2)
	g, other := records[0], records[1]
	_, _, err := s.Declare(ctx, g, "live", object(t, "reviewer"))
	require.NoError(t, err)
	_, _, err = s.Declare(ctx, other, "theirs", object(t, "mira"))
	require.NoError(t, err)
	at := time.Now().UTC().Truncate(time.Minute)
	limit := modelEvent("e-3", "live", at, 0)
	limit.Type, limit.Data.Limit = connection.UsageTypeLLMLimit, connection.LimitRequestsPerMinute
	limit.Data.Requests, limit.Data.InputTokens, limit.Data.OutputTokens = 0, 0, 0

	require.NoError(t, s.KeepUsage(ctx, g, []connection.UsageEvent{
		modelEvent("e-1", "live", at, 3), modelEvent("e-1", "live", at, 3), modelEvent("e-4", "theirs", at, 9),
	}))
	require.NoError(t, s.KeepUsage(ctx, g, []connection.UsageEvent{modelEvent("e-1", "live", at, 3),
		modelEvent("e-2", "live", at, 2), limit}))

	var orgText string
	require.NoError(t, p.QueryRow(ctx, `SELECT org_grn FROM instances WHERE grn = $1`, g.String()).Scan(&orgText))
	org, err := grn.Parse(orgText)
	require.NoError(t, err)
	month, err := s.ModelUsage(ctx, org)
	require.NoError(t, err)
	require.Len(t, month.Models, 1, "another record's declaration is ignored")
	m := month.Models[0]
	assert.Equal(t, "live", m.Bot.Identifier)
	assert.Equal(t, []int64{5, 50, 25, 1}, []int64{m.Requests, m.InputTokens, m.OutputTokens, m.Limits},
		"e-1 counts once, e-2 beside it, e-3 a limit")
	assert.Equal(t, at, m.LastLimitAt)

	events, err := orgeventpg.New(p, keySpace(t, p)).Events(ctx, org, listfilter.Filter{})
	require.NoError(t, err)
	var limits []orgevent.Event
	for _, e := range events {
		if e.Kind == orgevent.BotModelLimit {
			limits = append(limits, e)
		}
	}
	require.Len(t, limits, 1)
	assert.Equal(t, "reviewer", limits[0].WhoName)
	assert.Equal(t, "anthropic claude-sonnet requestsPerMinute", limits[0].Detail)
	assert.Equal(t, m.Bot, limits[0].Who)
}
