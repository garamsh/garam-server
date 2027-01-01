package api_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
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
	// named takes the change each creation was part of, where set.
	named chan string
}

func (p purging) Create(_ context.Context, w policyrelay.Write, _ string, _ policyrelay.Body) error {
	if p.named != nil {
		p.named <- w.Change
	}
	return nil
}
func (purging) Activate(context.Context, policyrelay.Write) error { return nil }

func (p purging) Purge(_ context.Context, what policyrelay.Purge) ([]string, error) {
	p.purged <- what
	return nil, nil
}

func TestTellSeatRoles_ARoleOfABotThatLeftMeanwhileIsDeleted(t *testing.T) {
	acme := orgGRNOf("acme")
	role := seat.Role{
		Policy: "p-1", Organization: acme, Bot: grn.New("acme", "bot", "reg-1"), Resource: acme, Role: org.RoleMember, By: userGRNOf("admin-sub"),
	}
	seats, relay := leavingBot{role: role, told: make(chan bool, 1)}, purging{
		purged: make(chan policyrelay.Purge, 1), named: make(chan string, 1),
	}
	srv := new(api.Server).WithSeats(seats).WithPolicyRelay(relay).
		WithChanges(func(context.Context, string, string, string) error { return nil },
			numbering{stands: map[string]string{acme.String(): "7"}, draws: "9"})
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
	assert.Equal(t, "7", <-relay.named, "the role names the change that stands and draws none")
	assert.Equal(t, policyrelay.Purge{Actor: role.By, Org: acme, Entities: []grn.GRN{role.Bot}, Within: role.Policy}, purged)
}

// leftSeat is a seat whose bot has left it, keeping what is put on its
// list.
type leftSeat struct {
	seat.Store
	bot grn.GRN
	had *[]seat.Right
}

func (l leftSeat) Rights(context.Context, grn.GRN, grn.GRN) ([]seat.Right, grn.GRN, error) {
	if *l.had != nil {
		return nil, grn.GRN{}, nil
	}
	return nil, l.bot, nil
}

func (l leftSeat) ReadLeft(_ context.Context, _, _, _ grn.GRN, had []seat.Right) error {
	*l.had = had
	return nil
}

// naming is a policy service naming the policies it is given.
type naming struct {
	policyrelay.Service
	named []policyrelay.Named
}

func (n naming) Naming(context.Context, grn.GRN, grn.GRN, ...grn.GRN) ([]policyrelay.Named, bool, error) {
	return n.named, false, nil
}

func TestListBotSeatRights_LeavesABotsOwnLinksOffTheList(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	bot := grn.New(slug, "bot", "b1")
	had := new([]seat.Right)
	f.server.WithSeats(leftSeat{bot: bot, had: had}).WithPolicyRelay(naming{named: []policyrelay.Named{
		{Policy: policyrelay.Policy{Name: "bot worker link", ManagedBy: policyrelay.ManagedByBots}},
		{Policy: policyrelay.Policy{Name: "by hand"}},
	}})
	f.decisions.EXPECT().Evaluate(mock.Anything, mock.Anything).
		Return(policydecision.Decision{Allowed: true}, nil)

	rec := f.do(t, "GET", "/orgs/"+slug+"/seats/reviewer/rights", "", owner)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []seat.Right{{Kind: seat.RightPolicy, Resource: "by hand"}}, *had)
}
