package api_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam/lib/grn"
)

// leavingBot is a role that waits for the policy service, of a bot that
// leaves its seat while the service is told.
type leavingBot struct {
	seat.Store
	role seat.Role
	told chan bool
}

func (b leavingBot) RolesDue(context.Context, grn.GRN) ([]seat.Role, error) {
	return []seat.Role{b.role}, nil
}

func (b leavingBot) RoleTold(ctx context.Context, _ seat.Role, given bool, take func(context.Context) error) error {
	b.told <- given
	return take(ctx)
}

// purging is a policy service that stores what it is given and says what
// it was told to delete.
type purging struct {
	policyrelay.Service
	purged chan policyrelay.Purge
}

func (purging) Create(context.Context, policyrelay.Write, string, policyrelay.Body) error { return nil }
func (purging) Activate(context.Context, policyrelay.Write) error                         { return nil }

func (p purging) Purge(_ context.Context, what policyrelay.Purge) ([]string, error) {
	p.purged <- what
	return nil, nil
}

func TestTellSeatRoles_ARoleOfABotThatLeftMeanwhileIsDeleted(t *testing.T) {
	acme := orgGRNOf("acme")
	role := seat.Role{
		Policy: "p-1", Organization: acme, Bot: grn.New("acme", "bot", "reg-1"), Resource: acme, Role: org.RoleMember, By: userGRNOf("admin-sub"),
	}
	seats, relay := leavingBot{role: role, told: make(chan bool, 1)}, purging{purged: make(chan policyrelay.Purge, 1)}
	srv := new(api.Server).WithSeats(seats).WithPolicyRelay(relay)
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	go srv.TellSeatRoles(ctx, time.Millisecond)

	var purged policyrelay.Purge
	select {
	case purged = <-relay.purged:
	case <-ctx.Done():
	}
	require.NoError(t, ctx.Err())
	assert.True(t, <-seats.told, "the policy service took it")
	assert.Equal(t, policyrelay.Purge{Actor: role.By, Org: acme, Entities: []grn.GRN{role.Bot}, Within: role.Policy}, purged)
}
