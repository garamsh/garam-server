package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration000191_TakesTheIdentifiersThereAre holds what the upgrade
// takes: an operator identifier in each column it reads, one row apiece.
func TestMigration000191_TakesTheIdentifiersThereAre(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000191")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(190))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)

	sources := map[string][]string{
		"audit_account_events":            {"subject_grn"},
		"audit_change_events":             {"subject_grn"},
		"audit_credential_events":         {"subject_grn", "owner_grn"},
		"audit_send_events":               {"sender_grn", "recipient_grn"},
		"bot_access_tokens":               {"assignee_grn", "audience_grn"},
		"bot_activations":                 {"audience_grn"},
		"bot_assignments":                 {"assignee_grn"},
		"bot_enrollment_approvals":        {"assignee_grn", "expected_assignee_grn", "audience_grn"},
		"bot_managed_creations":           {"controller_grn", "audience_grn"},
		"machine_authentication_evidence": {"caller_grn"},
		"messages":                        {"recipient_grn", "sender_grn"},
		"operation_authorities":           {"actor_grn", "assignee_grn", "audience_grn", "destination_grn", "target_grn"},
		"operator_assertions":             {"operator_grn"},
		"org_messages":                    {"sender_grn", "recipient_grn"},
		"policy_outbox":                   {"entity_id"},
	}
	var named []string
	for table, columns := range sources {
		alone(t, p, table)
		for _, column := range columns {
			g := "grn:mig191/iam/operator/" + table + "-" + column
			execSQL(t, p, `INSERT INTO `+table+` (`+column+`) VALUES ($1)`, g)
			named = append(named, g)
		}
	}

	// Every operator row has a GRN, so its two columns go in one.
	alone(t, p, "operators")
	here, managing := "grn:mig191/iam/operator/here", "grn:mig191/iam/operator/managing"
	execSQL(t, p, `INSERT INTO operators (grn, manager_grn) VALUES ($1, $2)`, here, managing)
	named = append(named, here, managing)

	require.NoError(t, m.Migrate(191))

	rows, err := p.Query(ctx, `SELECT grn FROM operator_identifiers`)
	require.NoError(t, err)
	taken, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	assert.ElementsMatch(t, named, taken)
}

// alone takes table's constraints and triggers off, in a schema of the
// test's own, so that a row can be written with one column and nothing it
// would otherwise need beside it.
func alone(t *testing.T, p *pgxpool.Pool, table string) {
	t.Helper()
	execSQL(t, p, `ALTER TABLE `+table+` DISABLE TRIGGER USER`)
	names := func(query string) []string {
		rows, err := p.Query(t.Context(), query, table)
		require.NoError(t, err)
		out, err := pgx.CollectRows(rows, pgx.RowTo[string])
		require.NoError(t, err)
		return out
	}
	for _, c := range names(`SELECT conname FROM pg_constraint WHERE conrelid = $1::regclass AND contype <> 'n'`) {
		execSQL(t, p, `ALTER TABLE `+table+` DROP CONSTRAINT IF EXISTS `+pgx.Identifier{c}.Sanitize()+` CASCADE`)
	}
	for _, c := range names(`SELECT attname::text FROM pg_attribute
		WHERE attrelid = $1::regclass AND attnum > 0 AND attnotnull AND attidentity = '' AND NOT attisdropped`) {
		execSQL(t, p, `ALTER TABLE `+table+` ALTER COLUMN `+pgx.Identifier{c}.Sanitize()+` DROP NOT NULL`)
	}
}
