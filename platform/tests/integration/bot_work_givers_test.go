package integration_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botswitch"
	botswitchpg "github.com/garamsh/garam-server/platform/internal/botswitch/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
)

// Two choices for one bot do not interleave, since each is several
// writes to the policy service.
func TestBotWorkGivers_OneChoiceAtATime(t *testing.T) {
	w := newSwitchWorld(t, "choosing")
	var second error
	require.NoError(t, w.switches.Choosing(t.Context(), w.bot, func(context.Context) error {
		second = w.switches.Choosing(t.Context(), w.bot, func(context.Context) error { return nil })
		return nil
	}))
	assert.ErrorIs(t, second, botswitch.ErrChoosing)
	assert.NoError(t, w.switches.Choosing(t.Context(), w.bot, func(context.Context) error { return nil }), "the control")
}

// A choice is made within less than the database lets the transaction
// that holds it wait.
func TestBotWorkGivers_AChoiceHasATimeUnderTheDatabases(t *testing.T) {
	w := newSwitchWorld(t, "choosingtime")
	assert.Less(t, botswitch.ChoosingTakes, cli.IdleInTransactionTimeout)
	require.NoError(t, w.switches.Choosing(t.Context(), w.bot, func(ctx context.Context) error {
		by, set := ctx.Deadline()
		assert.True(t, set)
		assert.LessOrEqual(t, time.Until(by), botswitch.ChoosingTakes)
		return nil
	}))
}

// A choice keeps one connection while it uses others, so choices never
// keep all of the pool's.
func TestBotWorkGivers_ChoicesLeaveTheirOwnConnections(t *testing.T) {
	w := newSwitchWorld(t, "choosingpool")
	small := botswitchpg.New(connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.MaxConns = 2 }))
	var other error
	require.NoError(t, small.Choosing(t.Context(), w.bot, func(context.Context) error {
		other = small.Choosing(t.Context(), w.admin, func(context.Context) error { return nil })
		_, err := small.Running(t.Context(), w.org, w.bot)
		return err
	}))
	assert.ErrorIs(t, other, botswitch.ErrChoosing)
	assert.NoError(t, small.Choosing(t.Context(), w.admin, func(context.Context) error { return nil }), "the control")
}
