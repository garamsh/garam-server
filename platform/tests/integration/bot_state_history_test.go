package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
)

// TestBotStateHistory_RecordsEachChangeAndWhenItBegan holds the
// trigger of migration 000102: a state that changes moves its own
// since and adds an event; a report that repeats a state, and the
// other state's report, move neither (#2206).
func TestBotStateHistory_RecordsEachChangeAndWhenItBegan(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := botpg.NewExecutionStore(p)
	orgGRN := grnOf("org", "acme")
	require.NoError(t, orgpg.New(p).CreateOrg(ctx, org.NewOrganization(orgGRN, "acme")))
	g, err := bot.NewGRN(orgGRN)
	require.NoError(t, err)
	a, err := bot.New(g, orgGRN)
	require.NoError(t, err)
	require.NoError(t, s.Create(ctx, a))
	assigned, err := s.Assign(ctx, g, grnOf(bot.ServiceTypeOperator, "one"))
	require.NoError(t, err)

	created, err := s.Get(ctx, g)
	require.NoError(t, err)
	assert.WithinDuration(t, created.CreatedAt, created.ProvisioningSince, time.Microsecond)
	assert.WithinDuration(t, created.CreatedAt, created.RuntimeSince, time.Microsecond)
	events, err := s.ListEvents(ctx, g, listfilter.Filter{Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, events, "creating a bot is no change of state")

	ready, err := s.ReportProvisioningState(ctx, g, assigned.Epoch, bot.ProvisioningStateReady)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now(), ready.ProvisioningSince, time.Minute, "the change is stamped by the database")
	assert.True(t, ready.ProvisioningSince.After(created.ProvisioningSince))
	assert.WithinDuration(t, created.RuntimeSince, ready.RuntimeSince, time.Microsecond, "the other state keeps its start")

	again, err := s.ReportProvisioningState(ctx, g, assigned.Epoch, bot.ProvisioningStateReady)
	require.NoError(t, err)
	assert.True(t, ready.ProvisioningSince.Equal(again.ProvisioningSince), "a repeated report keeps the start")
	assert.True(t, again.UpdatedAt.After(ready.UpdatedAt), "and still lands")

	_, err = p.Exec(ctx, `UPDATE bots SET runtime_state = 'connected', updated_at = now() WHERE grn = $1`, g.String())
	require.NoError(t, err)
	_, err = p.Exec(ctx, `UPDATE bots SET runtime_state = 'disconnected', updated_at = now() WHERE grn = $1`, g.String())
	require.NoError(t, err)

	got, err := s.Get(ctx, g)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now(), got.RuntimeSince, time.Minute)
	assert.True(t, got.RuntimeSince.After(ready.RuntimeSince))
	assert.True(t, got.ProvisioningSince.Equal(ready.ProvisioningSince))

	events, err = s.ListEvents(ctx, g, listfilter.Filter{Limit: 10})
	require.NoError(t, err)
	require.Len(t, events, 3, "ready once, connected, disconnected: the repeat is no event")
	assert.Equal(t, bot.Event{ID: events[0].ID, At: events[0].At, Kind: bot.EventRuntime, State: "disconnected", Previous: "connected"}, events[0])
	assert.Equal(t, bot.Event{ID: events[1].ID, At: events[1].At, Kind: bot.EventRuntime, State: "connected", Previous: "unknown"}, events[1])
	assert.Equal(t, bot.Event{ID: events[2].ID, At: events[2].At, Kind: bot.EventProvisioning, State: "ready", Previous: "pending"}, events[2])

	limited, err := s.ListEvents(ctx, g, listfilter.Filter{Limit: 1})
	require.NoError(t, err)
	assert.Len(t, limited, 1)
}

// TestBotStateHistory_AWriterThatLeavesUpdatedAtAloneStillMovesTheSince
// holds that the since time is the database's own clock, not the
// writer's updated_at (migration 000103).
func TestBotStateHistory_AWriterThatLeavesUpdatedAtAloneStillMovesTheSince(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := botpg.NewExecutionStore(p)
	orgGRN := grnOf("org", "acme")
	require.NoError(t, orgpg.New(p).CreateOrg(ctx, org.NewOrganization(orgGRN, "acme")))
	g, err := bot.NewGRN(orgGRN)
	require.NoError(t, err)
	a, err := bot.New(g, orgGRN)
	require.NoError(t, err)
	require.NoError(t, s.Create(ctx, a))
	before, err := s.Get(ctx, g)
	require.NoError(t, err)

	_, err = p.Exec(ctx, `UPDATE bots SET runtime_state = 'connected' WHERE grn = $1`, g.String())
	require.NoError(t, err)

	got, err := s.Get(ctx, g)
	require.NoError(t, err)
	assert.True(t, got.UpdatedAt.Equal(before.UpdatedAt), "the writer did not move updated_at")
	assert.True(t, got.RuntimeSince.After(before.UpdatedAt), "and the since time moved to the change")
	events, err := s.ListEvents(ctx, g, listfilter.Filter{Limit: 10})
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.True(t, events[0].At.Equal(got.RuntimeSince))
}

// TestBotStateHistory_KeepsTheNewestHundredEventsOfABot holds that
// a bot that flaps does not grow the table past the most the API returns,
// and that the events of another bot are left alone (migration 000103).
func TestBotStateHistory_KeepsTheNewestHundredEventsOfABot(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := botpg.NewExecutionStore(p)
	orgGRN := grnOf("org", "acme")
	require.NoError(t, orgpg.New(p).CreateOrg(ctx, org.NewOrganization(orgGRN, "acme")))
	var grns [2]string
	for i := range grns {
		g, err := bot.NewGRN(orgGRN)
		require.NoError(t, err)
		a, err := bot.New(g, orgGRN)
		require.NoError(t, err)
		require.NoError(t, s.Create(ctx, a))
		grns[i] = g.String()
	}
	_, err := p.Exec(ctx, `UPDATE bots SET runtime_state = 'connected' WHERE grn = $1`, grns[1])
	require.NoError(t, err)

	for i := 0; i < 130; i++ {
		state := "connected"
		if i%2 == 0 {
			state = "disconnected"
		}
		_, err := p.Exec(ctx, `UPDATE bots SET runtime_state = $2 WHERE grn = $1`, grns[0], state)
		require.NoError(t, err)
	}

	var n int
	require.NoError(t, p.QueryRow(ctx, `SELECT count(*) FROM bot_events WHERE bot_grn = $1`, grns[0]).Scan(&n))
	assert.Equal(t, 100, n)
	require.NoError(t, p.QueryRow(ctx, `SELECT count(*) FROM bot_events WHERE bot_grn = $1`, grns[1]).Scan(&n))
	assert.Equal(t, 1, n, "another bot's history is untouched")
	var newest string
	require.NoError(t, p.QueryRow(ctx, `SELECT state FROM bot_events WHERE bot_grn = $1 ORDER BY at DESC, id DESC LIMIT 1`, grns[0]).Scan(&newest))
	assert.Equal(t, "connected", newest, "the newest change is kept")
}
