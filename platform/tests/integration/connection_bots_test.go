package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/connection"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// botsHave answers, by connection, what the bot's list says of each.
func botsHave(t *testing.T, s *connectionStack, bot grn.GRN) map[string]connection.Value {
	t.Helper()
	had, err := s.service.BotConnections(context.Background(), s.acme, bot)
	require.NoError(t, err)
	out := map[string]connection.Value{}
	for _, c := range had {
		out[c.Name] = c.Value
	}
	return out
}

// TestConnection_ABotHasWhatItsListAllowsAndItWasGiven holds ADR-0477
// decision 4: a value is set only for a bot the list has, goes with the
// bot's place on the list, and does not come back with it.
func TestConnection_ABotHasWhatItsListAllowsAndItWasGiven(t *testing.T) {
	ctx := context.Background()
	s := newConnectionStack(t)
	bots := botpg.NewExecutionStore(s.pool)
	bot, other := seedBot(t, bots, s.acme), seedBot(t, bots, s.acme)
	s.connect(t, "tracker", "tracker")
	set := func(b grn.GRN, value connection.Value) error {
		_, err := s.service.SetBotConnection(ctx, s.acme, "tracker", b, value, s.ada)
		return err
	}
	list := func(listed ...grn.GRN) {
		_, err := s.service.SetAllowList(ctx, s.acme, "tracker", connection.AllowList{Bots: listed}, s.ada)
		require.NoError(t, err)
	}

	assert.ErrorIs(t, set(bot, connection.ValueAllow), connection.ErrNotOnList)
	assert.Empty(t, botsHave(t, s, bot), "a list without the bot offers it nothing")
	list(bot, other)
	assert.Equal(t, map[string]connection.Value{"tracker": ""}, botsHave(t, s, bot), "offered and not given")
	assert.ErrorIs(t, set(bot, connection.ValueAsk), connection.ErrNoValue, "a gateway's connection cannot be asked")
	require.NoError(t, set(bot, connection.ValueAllow))
	require.NoError(t, set(other, connection.ValueAllow))
	given, err := s.service.GivenBots(ctx, s.acme)
	require.NoError(t, err)
	assert.Len(t, given["tracker"], 2)

	list(other)
	list(bot, other)
	assert.Equal(t, map[string]connection.Value{"tracker": ""}, botsHave(t, s, bot),
		"a bot put back on the list is given nothing")
	assert.Equal(t, map[string]connection.Value{"tracker": connection.ValueAllow}, botsHave(t, s, other))

	require.NoError(t, s.service.RemoveBotConnection(ctx, s.acme, "tracker", other))
	require.NoError(t, s.service.RemoveBotConnection(ctx, s.acme, "tracker", other), "twice is answered the same")
	_, err = s.service.AccessTokenFor(ctx, s.acme, "tracker", other)
	assert.ErrorIs(t, err, connection.ErrNotAllowed, "a connection taken from a bot hands it no token")
	assert.ErrorIs(t, s.service.RemoveBotConnection(ctx, s.acme, "absent", other), connection.ErrNotFound)
	_, err = s.service.BotConnections(ctx, s.acme, seedBot(t, bots, s.globex))
	assert.ErrorIs(t, err, connection.ErrNoBot, "another organization's bot is no bot of this one")
}

// TestConnection_ABotHasAServiceOneWayAtMost holds ADR-0477 decision 1:
// two entries of one service are not both given to a bot.
func TestConnection_ABotHasAServiceOneWayAtMost(t *testing.T) {
	ctx := context.Background()
	s := newCalledStack(t)
	for i, p := range s.cfg.Providers.List {
		switch p.ID {
		case "tracker":
			s.cfg.Providers.List[i].SameServiceAs = []string{"called"}
		case "called":
			s.cfg.Providers.List[i].SameServiceAs = []string{"tracker"}
		}
	}
	s.service = connection.NewService(connectionpg.New(s.pool), s.cfg)
	bot := seedBot(t, botpg.NewExecutionStore(s.pool), s.acme)
	for _, name := range []string{"called", "tracker"} {
		s.connect(t, name, name)
		_, err := s.service.SetAllowList(ctx, s.acme, name, connection.AllowList{All: true}, s.ada)
		require.NoError(t, err)
	}

	got, err := s.service.SetBotConnection(ctx, s.acme, "called", bot, connection.ValueAsk, s.ada)
	require.NoError(t, err, "a service garam calls can be asked")
	assert.Equal(t, connection.ValueAsk, got.Value)
	_, err = s.service.SetBotConnection(ctx, s.acme, "tracker", bot, connection.ValueAllow, s.ada)
	assert.ErrorIs(t, err, connection.ErrSameService)
	had, err := s.service.BotConnections(ctx, s.acme, bot)
	require.NoError(t, err)
	require.Len(t, had, 2)
	assert.True(t, s.service.SameService(had[1], had), "the other way says why it cannot be given")

	require.NoError(t, s.service.RemoveBotConnection(ctx, s.acme, "called", bot))
	_, err = s.service.SetBotConnection(ctx, s.acme, "tracker", bot, connection.ValueAllow, s.ada)
	assert.NoError(t, err)
}

// TestConnection_AnActiveMemberAnswersForAClustersBot holds ADR-0477
// decision 5: an active member is named, and is no longer named once
// suspended or gone.
func TestConnection_AnActiveMemberAnswersForAClustersBot(t *testing.T) {
	ctx := context.Background()
	s := newConnectionStack(t)
	bot := seedBot(t, botpg.NewExecutionStore(s.pool), s.acme)
	orgs := orgpg.New(s.pool)
	member := func(name string) grn.GRN {
		who := grnOf("user", name)
		require.NoError(t, userpg.New(s.pool).Create(ctx, user.New(who, "The name of "+name)))
		require.NoError(t, orgs.AddMember(ctx, org.NewMembership(s.acme, who, org.RoleMember)))
		return who
	}
	bea, cal := member("answers-bea"), member("answers-cal")
	answerer := func() connection.Answerer {
		a, err := s.service.Answerer(ctx, s.acme, bot)
		require.NoError(t, err)
		return a
	}

	assert.Equal(t, connection.Answerer{Settable: true}, answerer(), "nobody answers for a new bot")
	_, err := s.service.NameAnswerer(ctx, s.acme, bot, grnOf("user", "answers-nobody"))
	assert.ErrorIs(t, err, connection.ErrAnswerer)
	named, err := s.service.NameAnswerer(ctx, s.acme, bot, bea)
	require.NoError(t, err)
	assert.Equal(t, "The name of answers-bea", named.Name)
	assert.Equal(t, named, answerer())

	_, err = s.pool.Exec(ctx, `UPDATE org_members SET suspended_at = now() WHERE org_grn = $1 AND user_grn = $2`,
		s.acme.String(), bea.String())
	require.NoError(t, err)
	assert.True(t, answerer().Person.IsZero(), "a suspended member answers for no bot")
	_, err = s.service.NameAnswerer(ctx, s.acme, bot, bea)
	assert.ErrorIs(t, err, connection.ErrAnswerer)

	_, err = s.service.NameAnswerer(ctx, s.acme, bot, cal)
	require.NoError(t, err)
	require.NoError(t, orgs.RemoveMember(ctx, s.acme, cal, org.RoleMember))
	assert.True(t, answerer().Person.IsZero(), "nor does one who left")
}
