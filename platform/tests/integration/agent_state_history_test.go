package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/platform/internal/agent"
	agentpg "github.com/garamsh/garam/platform/internal/agent/postgres"
	"github.com/garamsh/garam/platform/internal/org"
	orgpg "github.com/garamsh/garam/platform/internal/org/postgres"
)

// TestAgentStateHistory_RecordsEachChangeAndWhenItBegan holds the
// trigger of migration 000102: a state that changes moves its own
// since and adds an event; a report that repeats a state, and the
// other state's report, move neither (#2206).
func TestAgentStateHistory_RecordsEachChangeAndWhenItBegan(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := agentpg.New(p)
	orgGRN := grnOf("org", "acme")
	require.NoError(t, orgpg.New(p).CreateOrg(ctx, org.NewOrganization(orgGRN, "acme")))
	g, err := agent.NewGRN(orgGRN)
	require.NoError(t, err)
	a, err := agent.New(g, orgGRN)
	require.NoError(t, err)
	require.NoError(t, s.Create(ctx, a))
	assigned, err := s.Assign(ctx, g, grnOf(agent.ServiceTypeOperator, "one"))
	require.NoError(t, err)

	created, err := s.Get(ctx, g)
	require.NoError(t, err)
	assert.WithinDuration(t, created.CreatedAt, created.ProvisioningSince, time.Microsecond)
	assert.WithinDuration(t, created.CreatedAt, created.RuntimeSince, time.Microsecond)
	events, err := s.ListEvents(ctx, g, 10)
	require.NoError(t, err)
	assert.Empty(t, events, "creating an agent is no change of state")

	ready, err := s.ReportProvisioningState(ctx, g, assigned.Epoch, agent.ProvisioningStateReady)
	require.NoError(t, err)
	assert.WithinDuration(t, ready.UpdatedAt, ready.ProvisioningSince, time.Microsecond)
	assert.WithinDuration(t, created.RuntimeSince, ready.RuntimeSince, time.Microsecond, "the other state keeps its start")

	again, err := s.ReportProvisioningState(ctx, g, assigned.Epoch, agent.ProvisioningStateReady)
	require.NoError(t, err)
	assert.True(t, ready.ProvisioningSince.Equal(again.ProvisioningSince), "a repeated report keeps the start")
	assert.True(t, again.UpdatedAt.After(ready.UpdatedAt), "and still lands")

	_, err = p.Exec(ctx, `UPDATE agents SET runtime_state = 'connected', updated_at = now() WHERE grn = $1`, g.String())
	require.NoError(t, err)
	_, err = p.Exec(ctx, `UPDATE agents SET runtime_state = 'disconnected', updated_at = now() WHERE grn = $1`, g.String())
	require.NoError(t, err)

	got, err := s.Get(ctx, g)
	require.NoError(t, err)
	assert.WithinDuration(t, got.UpdatedAt, got.RuntimeSince, time.Microsecond)
	assert.True(t, got.ProvisioningSince.Equal(ready.ProvisioningSince))

	events, err = s.ListEvents(ctx, g, 10)
	require.NoError(t, err)
	require.Len(t, events, 3, "ready once, connected, disconnected: the repeat is no event")
	assert.Equal(t, agent.Event{At: events[0].At, Kind: agent.EventRuntime, State: "disconnected", Previous: "connected"}, events[0])
	assert.Equal(t, agent.Event{At: events[1].At, Kind: agent.EventRuntime, State: "connected", Previous: "unknown"}, events[1])
	assert.Equal(t, agent.Event{At: events[2].At, Kind: agent.EventProvisioning, State: "ready", Previous: "pending"}, events[2])

	limited, err := s.ListEvents(ctx, g, 1)
	require.NoError(t, err)
	assert.Len(t, limited, 1)
}
