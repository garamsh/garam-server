package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration000146_DropsTheRunTimeCountAndKeepsTheStops applies 000146
// (root ADR-0326, garam#2997) over an organization with a month's count,
// a limit of its own and a notice of each kind. The count, the limit,
// the metered flag and the notices of the run time and of the plan's
// cap go; the egress-limit and disk-full notices stay, and a new one
// needs no month's count. The way down brings the tables and the flag
// back empty and keeps the stops.
func TestMigration000146_DropsTheRunTimeCountAndKeepsTheStops(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000146_drop_bot_run_time")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(145))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)

	const (
		org    = "grn:root/iam/org/mig146"
		period = "2026-12-01"
	)
	execSQL(t, p, "INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'mig146', now(), now())", org)
	execSQL(t, p, "INSERT INTO bot_usage (org_grn, period, hours) VALUES ($1, $2, 7)", org, period)
	execSQL(t, p, "INSERT INTO bot_usage_limits (org_grn, hours) VALUES ($1, 50)", org)
	for _, n := range []struct{ kind, bot string }{
		{"warning", ""}, {"limit", ""}, {"stopped", ""},
		{"egress-limit", "rev"}, {"concurrent-bot-cap", "rev"}, {"disk-full", "rev"},
	} {
		execSQL(t, p, `INSERT INTO bot_usage_notices (org_grn, period, kind, bot_id, noticed_at)
			VALUES ($1, $2, $3, $4, now())`, org, period, n.kind, n.bot)
	}

	require.NoError(t, m.Migrate(146))

	tables := `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name IN ('bot_usage', 'bot_usage_limits')`
	metered := `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'instances' AND column_name = 'metered'`
	assert.Zero(t, countRows(t, p, tables), "the month's count and the limits go")
	assert.Zero(t, countRows(t, p, metered), "no instance is metered")
	kinds := func() []string {
		rows, err := p.Query(ctx, "SELECT kind FROM bot_usage_notices WHERE org_grn = $1 ORDER BY kind", org)
		require.NoError(t, err)
		defer rows.Close()
		var got []string
		for rows.Next() {
			var k string
			require.NoError(t, rows.Scan(&k))
			got = append(got, k)
		}
		require.NoError(t, rows.Err())
		return got
	}
	assert.Equal(t, []string{"disk-full", "egress-limit"}, kinds(), "the stops stay")
	execSQL(t, p, `INSERT INTO bot_usage_notices (org_grn, period, kind, bot_id, noticed_at)
		VALUES ($1, '2027-01-01', 'egress-limit', 'rev', now())`, org)
	for name, q := range map[string]string{
		"a run-time notice": `INSERT INTO bot_usage_notices (org_grn, period, kind, bot_id, noticed_at)
			VALUES ($1, '2027-01-01', 'stopped', 'rev', now())`,
		"a notice naming no bot": `INSERT INTO bot_usage_notices (org_grn, period, kind, bot_id, noticed_at)
			VALUES ($1, '2027-01-01', 'disk-full', '', now())`,
	} {
		_, err := p.Exec(ctx, q, org)
		assert.Error(t, err, name)
	}
	execSQL(t, p, "DELETE FROM bot_usage_notices WHERE period = '2027-01-01'")

	require.NoError(t, m.Migrate(145), "000146 rolls back")
	assert.Equal(t, 2, countRows(t, p, tables), "the tables come back")
	assert.Equal(t, 1, countRows(t, p, metered), "the flag comes back")
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM bot_usage_limits"), "no limit comes back")
	assert.Equal(t, []string{"disk-full", "egress-limit"}, kinds(), "the stops stay on the way down")
}
