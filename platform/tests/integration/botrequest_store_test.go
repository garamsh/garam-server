package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/botrequest"
	botrequestpg "github.com/garamsh/garam-server/platform/internal/botrequest/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// TestBotRequestStore_AcceptingCreatesTheOrganizationsBot holds ADR-0257
// against the schema: an acceptance creates the bot of the
// organization, with its execution, in the transaction that records it;
// the person's leaving takes nothing of the bot; and a refusal, a
// withdrawal and a stranger's answer create nothing.
func TestBotRequestStore_AcceptingCreatesTheOrganizationsBot(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "botreq")
	admin := grnOf("user", "botreq-admin")
	require.NoError(t, w.users.Create(ctx, user.New(admin, "Admin")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.org, admin, org.RoleAdmin)))
	store := botrequestpg.New(w.pool)
	bots := botpg.NewExecutionStore(w.pool)

	ask, err := store.Ask(ctx, w.org, admin, w.owner, "Release helper", "You keep the release notes.")
	require.NoError(t, err)
	assert.Equal(t, botrequest.StateAsked, ask.State)
	assert.Equal(t, "Ada", ask.PersonName)
	assert.Equal(t, "Admin", ask.RequestedByName)
	assert.Equal(t, grn.GRN{}, ask.Bot)
	held, err := bots.ListByOrg(ctx, w.org, listfilter.Filter{})
	require.NoError(t, err)
	assert.Empty(t, held, "asking creates no bot")

	_, err = store.Accept(ctx, w.sender, ask.ID)
	assert.ErrorIs(t, err, botrequest.ErrRequestNotFound, "another member cannot accept it")
	_, err = store.Withdraw(ctx, grnOf("org", "other"), ask.ID)
	assert.ErrorIs(t, err, botrequest.ErrRequestNotFound, "another organization cannot withdraw it")
	_, err = store.Accept(ctx, w.owner, "not-an-id")
	assert.ErrorIs(t, err, botrequest.ErrRequestNotFound)

	done, err := store.Accept(ctx, w.owner, ask.ID)
	require.NoError(t, err)
	assert.Equal(t, botrequest.StateAccepted, done.State)
	assert.False(t, done.DecidedAt.IsZero())
	assert.Equal(t, w.org.Identifier, done.Bot.Organization, "the bot is an identity of the organization")
	assert.Equal(t, bot.ServiceType, done.Bot.ServiceType)

	subject, err := bots.Get(ctx, done.Bot)
	require.NoError(t, err)
	assert.Equal(t, w.org, subject.Organization)
	assert.Equal(t, bot.Name("Release helper"), subject.Name)
	_, err = store.Accept(ctx, w.owner, ask.ID)
	assert.ErrorIs(t, err, botrequest.ErrNotAsked, "an answer is final")
	_, err = store.Refuse(ctx, w.owner, ask.ID)
	assert.ErrorIs(t, err, botrequest.ErrNotAsked)

	require.NoError(t, w.orgs.RemoveMember(ctx, w.org, w.owner, org.RoleMember))
	again, err := bots.Get(ctx, done.Bot)
	require.NoError(t, err)
	assert.Equal(t, subject.GRN, again.GRN, "the bot stays when its creator leaves")
	listed, err := store.ListByOrg(ctx, w.org)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, done.Bot, listed[0].Bot, "and the organization still lists it")
}

func mustList(t *testing.T, s botrequest.Store, person grn.GRN) []botrequest.Request {
	t.Helper()
	l, err := s.ListByPerson(context.Background(), person)
	require.NoError(t, err)
	return l
}

func TestBotRequestStore_RefusalWithdrawalAndTheBoundsCreateNothing(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "botreq2")
	admin := grnOf("user", "botreq2-admin")
	require.NoError(t, w.users.Create(ctx, user.New(admin, "Admin")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.org, admin, org.RoleAdmin)))
	store := botrequestpg.New(w.pool)

	refused, err := store.Ask(ctx, w.org, admin, w.owner, "A", "Soul.")
	require.NoError(t, err)
	got, err := store.Refuse(ctx, w.owner, refused.ID)
	require.NoError(t, err)
	assert.Equal(t, botrequest.StateRefused, got.State)
	assert.Equal(t, grn.GRN{}, got.Bot)
	_, err = store.Accept(ctx, w.owner, refused.ID)
	assert.ErrorIs(t, err, botrequest.ErrNotAsked)

	withdrawn, err := store.Ask(ctx, w.org, admin, w.owner, "B", "Soul.")
	require.NoError(t, err)
	got, err = store.Withdraw(ctx, w.org, withdrawn.ID)
	require.NoError(t, err)
	assert.Equal(t, botrequest.StateWithdrawn, got.State)
	_, err = store.Withdraw(ctx, w.org, withdrawn.ID)
	assert.ErrorIs(t, err, botrequest.ErrNotAsked)

	held, err := botpg.NewExecutionStore(w.pool).ListByOrg(ctx, w.org, listfilter.Filter{})
	require.NoError(t, err)
	assert.Empty(t, held, "neither answer created a bot")

	_, err = store.Ask(ctx, w.org, admin, grnOf("user", "botreq2-stranger"), "C", "Soul.")
	assert.ErrorIs(t, err, botrequest.ErrMemberNotFound, "only a member is asked")

	for i := 0; i < botrequest.MaxAsked; i++ {
		_, err = store.Ask(ctx, w.org, admin, w.sender, "Helper", "Soul.")
		require.NoError(t, err)
	}
	_, err = store.Ask(ctx, w.org, admin, w.sender, "Helper", "Soul.")
	assert.ErrorIs(t, err, botrequest.ErrTooManyAsked)

	pending := mustList(t, store, w.sender)
	require.Len(t, pending, botrequest.MaxAsked)

	// Requests that lapse stop counting toward the cap and cannot be
	// answered; the organization reads them as lapsed.
	_, err = w.pool.Exec(ctx, `UPDATE bot_creation_requests SET expires_at = now() - interval '1 second' WHERE id = $1`, pending[0].ID)
	require.NoError(t, err)
	_, err = store.Accept(ctx, w.sender, pending[0].ID)
	assert.ErrorIs(t, err, botrequest.ErrNotAsked, "a lapsed request is not answered")
	_, err = store.Withdraw(ctx, w.org, pending[0].ID)
	assert.ErrorIs(t, err, botrequest.ErrNotAsked)
	lapsed := mustList(t, store, w.sender)
	require.Len(t, lapsed, botrequest.MaxAsked)
	assert.Equal(t, botrequest.StateLapsed, lapsed[0].State)
	assert.Equal(t, pending[0].ID, lapsed[0].ID)
	_, err = store.Ask(ctx, w.org, admin, w.sender, "Helper", "Soul.")
	assert.NoError(t, err, "a lapsed request frees its place under the cap")

	require.NoError(t, w.orgs.RemoveMember(ctx, w.org, w.sender, org.RoleMember))
	assert.Empty(t, mustList(t, store, w.sender), "a person who left is offered nothing of the organization")
	_, err = store.Accept(ctx, w.sender, pending[1].ID)
	assert.ErrorIs(t, err, botrequest.ErrRequestNotFound, "and accepts nothing of it")
	_, err = store.Refuse(ctx, w.sender, pending[1].ID)
	assert.ErrorIs(t, err, botrequest.ErrRequestNotFound, "and refuses nothing of it")
	orgList, err := store.ListByOrg(ctx, w.org)
	require.NoError(t, err)
	assert.NotEmpty(t, orgList, "the organization still lists what it asked")
}
