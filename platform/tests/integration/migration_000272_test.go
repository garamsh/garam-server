package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration000272_GivesEachBotWhatItsListAllowed holds ADR-0477
// decision 4: what worked before the migration goes on working.
func TestMigration000272_GivesEachBotWhatItsListAllowed(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000272_bots")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(268))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)

	org := orgRootGRN("aged").String()
	const owner = "grn:root/iam/user/u"
	execSQL(t, p, "INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'aged', now(), now())", org)
	execSQL(t, p, "INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, 'u', now(), now())", owner)
	execSQL(t, p, "INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ($1, $2, 'owner', now())", org, owner)
	for name, all := range map[string]bool{"named": false, "everyone": true} {
		execSQL(t, p, `INSERT INTO connections (org_grn, name, provider, connected_by, status, sealed_access_token, allow_all_bots)
			VALUES ($1, $2, 'tracker', $3, 'connected', '\x00', $4)`, org, name, owner, all)
	}
	execSQL(t, p, `INSERT INTO connection_allowed_bots (org_grn, name, bot_grn) VALUES ($1, 'named', 'grn:aged/iam/bot/listed')`, org)
	for bot, ended := range map[string]bool{"live": false, "gone": true} {
		state, at := "active", "NULL"
		if ended {
			state, at = "ended", "now()"
		}
		execSQL(t, p, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version, ended_at)
			VALUES ('grn:aged/iam/bot/' || $1, $2, $3, $1, $4, 'isolated', 'x', 1, `+at+`)`, bot, org, owner, state)
	}

	require.NoError(t, m.Migrate(272))
	rows, err := p.Query(ctx, "SELECT name || ' ' || bot_grn || ' ' || value FROM connection_bots ORDER BY 1")
	require.NoError(t, err)
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	assert.Equal(t, []string{"everyone grn:aged/iam/bot/live allow", "named grn:aged/iam/bot/listed allow"}, got)

	require.NoError(t, m.Migrate(268), "000272 rolls back")
}
