package integration_test

import (
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botswitch"
	botswitchpg "github.com/garamsh/garam-server/platform/internal/botswitch/postgres"
)

// Two choices for one bot do not interleave, since each is several
// writes to the policy service.
func TestBotWorkGivers_OneChoiceAtATime(t *testing.T) {
	w := newSwitchWorld(t, "choosing")
	var second error
	require.NoError(t, w.switches.Choosing(t.Context(), w.bot, func() error {
		second = w.switches.Choosing(t.Context(), w.bot, func() error { return nil })
		return nil
	}))
	assert.ErrorIs(t, second, botswitch.ErrChoosing)
	assert.NoError(t, w.switches.Choosing(t.Context(), w.bot, func() error { return nil }), "the control")
}

// The guardrail kept for a bot turns no switch and holds nothing back.
func TestBotWorkGivers_KeepingTheGuardrailIsNoSwitch(t *testing.T) {
	w := newSwitchWorld(t, "keeping")
	require.NoError(t, w.switches.KeepGuardrail(t.Context(), w.org, w.bot, "grn:keeping/iam/policy/p-1"))
	kept, err := w.switches.Guardrail(t.Context(), w.org, w.bot)
	require.NoError(t, err)
	assert.Equal(t, "grn:keeping/iam/policy/p-1", kept)
	assert.Equal(t, botswitch.HeldNone, w.held())
	read := w.read(w.admin)
	assert.True(t, read.StartsItself)
	assert.Nil(t, read.ChangedBy)
	assert.Nil(t, read.ChangedAt)
}

// A choice keeps one connection while it uses others, so choices never
// keep all of the pool's.
func TestBotWorkGivers_ChoicesLeaveTheirOwnConnections(t *testing.T) {
	w := newSwitchWorld(t, "choosingpool")
	small := botswitchpg.New(connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.MaxConns = 2 }))
	var other error
	require.NoError(t, small.Choosing(t.Context(), w.bot, func() error {
		other = small.Choosing(t.Context(), w.admin, func() error { return nil })
		_, err := small.Guardrail(t.Context(), w.org, w.bot)
		return err
	}))
	assert.ErrorIs(t, other, botswitch.ErrChoosing)
	assert.NoError(t, small.Choosing(t.Context(), w.admin, func() error { return nil }), "the control")
}
