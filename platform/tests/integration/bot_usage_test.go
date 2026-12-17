package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// TestBotUsage_CountsOnMeteredInstancesAndStopsAtTheLimit holds ADR-0237
// at the store: an instance that is not metered counts nothing, a
// metered one counts a bot-hour of its organization until the limit,
// the organization's own limit replaces the default, and a notice is
// kept once a month.
func TestBotUsage_CountsOnMeteredInstancesAndStopsAtTheLimit(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := botpg.New(p)
	records := declarationRecords(t, p, 2)
	metered, plain := records[0], records[1]
	_, err := p.Exec(ctx, `UPDATE instances SET metered = true WHERE grn = $1`, metered.String())
	require.NoError(t, err)

	a, err := s.Admit(ctx, plain, 2)
	require.NoError(t, err)
	assert.False(t, a.Metered, "an instance that is not on the default cluster counts nothing")

	for want := 1; want <= 2; want++ {
		a, err = s.Admit(ctx, metered, 2)
		require.NoError(t, err)
		assert.True(t, a.Metered)
		assert.True(t, a.Granted)
		assert.Equal(t, want, a.Hours)
		assert.Equal(t, 2, a.Limit)
	}
	a, err = s.Admit(ctx, metered, 2)
	require.NoError(t, err)
	assert.False(t, a.Granted, "the hour past the limit is not counted")
	assert.Equal(t, 2, a.Hours)

	org := grn.Org(metered.Organization)
	_, err = p.Exec(ctx, `INSERT INTO bot_usage_limits (org_grn, hours) VALUES ($1, 3)`, org.String())
	require.NoError(t, err)
	a, err = s.Admit(ctx, metered, 2)
	require.NoError(t, err)
	assert.True(t, a.Granted, "the organization's own limit replaces the default")
	assert.Equal(t, 3, a.Hours)
	assert.Equal(t, 3, a.Limit)

	first, err := s.Notice(ctx, org, "warning")
	require.NoError(t, err)
	again, err := s.Notice(ctx, org, "warning")
	require.NoError(t, err)
	assert.True(t, first)
	assert.False(t, again, "a notice is kept once a month")

	u, err := s.Usage(ctx, org, 2)
	require.NoError(t, err)
	assert.Equal(t, 3, u.Hours)
	assert.Equal(t, 3, u.Limit)
	require.Len(t, u.Notices, 1)
	assert.Equal(t, "warning", u.Notices[0].Kind)
}

// TestBotUsage_RevokesTheMeteredTokensOfOneOrganizationOnly holds that a
// stop deletes the bot tokens of the organization's metered instances
// and leaves its other instances'.
func TestBotUsage_RevokesTheMeteredTokensOfOneOrganizationOnly(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := botpg.New(p)
	acme := connectedActors(t, p, 2)
	_, err := p.Exec(ctx, `UPDATE instances SET metered = true WHERE grn = $1`, acme[0].g.String())
	require.NoError(t, err)
	_, _, err = s.Declare(ctx, acme[0].g, "rev", object(t, "reviewer"))
	require.NoError(t, err)
	_, _, err = s.Declare(ctx, acme[1].g, "rev2", object(t, "reviewer"))
	require.NoError(t, err)
	require.NoError(t, acme[0].mint(ctx, s, "rev", "garam_bt_metered"))
	require.NoError(t, acme[1].mint(ctx, s, "rev2", "garam_bt_plain"))
	require.Len(t, botTokenHashes(t, p), 2)

	require.NoError(t, s.RevokeMeteredBotTokens(ctx, grn.Org(acme[0].g.Organization)))
	assert.Len(t, botTokenHashes(t, p), 1, "the metered instance's token is gone, the plain one's stays")
}
