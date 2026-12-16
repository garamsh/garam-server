package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// botTablesSeed is what an organization holds of one bot at 000142,
// when its tables still said agent: the record, its execution, an
// access token, the audit row of that token's issue and the evidence
// of the mint that answered it.
const botTablesSeed = `
INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('grn:root/iam/org/mig', 'mig', now(), now());
INSERT INTO operators (grn, org_grn, registered_by, created_at, name)
VALUES ('grn:mig/iam/operator/op1', 'grn:root/iam/org/mig', 'grn:mig/iam/user/ada', now(), 'op1');
INSERT INTO agents (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at)
VALUES ('grn:mig/iam/bot/a1', 'grn:root/iam/org/mig', 'ready', 'connected', now(), now());
INSERT INTO agent_executions (agent_grn, updated_at) VALUES ('grn:mig/iam/bot/a1', now());
INSERT INTO agent_tokens (token_hash, serial, agent_grn, assignee_grn, epoch, issued_at, expires_at)
VALUES ('h1', 't' || repeat('0', 32), 'grn:mig/iam/bot/a1', 'grn:mig/iam/operator/op1', 1, now(), now() + interval '1 hour');
INSERT INTO audit_credential_events (subject_grn, org_grn, credential, action, outcome, recorded_at)
VALUES ('grn:mig/iam/bot/a1', 'grn:root/iam/org/mig', 'agent_token', 'issue', 'issued', now());
INSERT INTO machine_authentication_evidence (caller_grn, path, org_grn, first_at, last_at, issued_until)
VALUES ('grn:mig/iam/operator/op1', 'agent_mint', 'grn:root/iam/org/mig', now(), now(), now() + interval '1 hour');
`

// TestMigration000143_RenamesTheAgentTablesToBotOnes applies 000143
// over a bot stored in the agent tables. After it the bot, its
// execution and its access token read from the bot tables under
// bot_grn, the audit row and the mint's evidence name the bot access
// token and the bot mint, the old names are refused, and no table of
// the schema is named for an agent. The way down restores the agent
// names over the same rows.
func TestMigration000143_RenamesTheAgentTablesToBotOnes(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000143_bot_tables")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(142))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	execSQL(t, p, botTablesSeed)

	require.NoError(t, m.Migrate(143))

	const bot = "grn:mig/iam/bot/a1"
	var record, execution, token string
	require.NoError(t, p.QueryRow(ctx, `SELECT
		(SELECT grn FROM bots),
		(SELECT bot_grn FROM bot_executions),
		(SELECT bot_grn FROM bot_access_tokens WHERE token_hash = 'h1')`).Scan(&record, &execution, &token))
	assert.Equal(t, []string{bot, bot, bot}, []string{record, execution, token})
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM audit_credential_events WHERE credential = 'bot_access_token'"))
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM machine_authentication_evidence WHERE path = 'bot_mint'"))
	_, err = p.Exec(ctx, `INSERT INTO audit_credential_events (subject_grn, org_grn, credential, action, outcome, recorded_at)
		VALUES ($1, 'grn:root/iam/org/mig', 'agent_token', 'issue', 'issued', now())`, bot)
	assert.Error(t, err, "the old credential kind is refused")
	_, err = p.Exec(ctx, `INSERT INTO audit_credential_events (subject_grn, org_grn, credential, action, outcome, recorded_at)
		VALUES ($1, 'grn:root/iam/org/mig', 'bot_access_token', 'renew', 'issued', now())`, bot)
	assert.NoError(t, err, "the control: the new one is stored")
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name LIKE 'agent%'`), "no table is named for an agent")
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND column_name LIKE '%agent%'`), "nor any column")
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM pg_proc
		WHERE pronamespace = current_schema()::regnamespace AND proname LIKE '%agent%'`), "nor any function")

	execSQL(t, p, "DELETE FROM audit_credential_events WHERE action = 'renew'")
	require.NoError(t, m.Migrate(142), "000143 rolls back")
	require.NoError(t, p.QueryRow(ctx, `SELECT
		(SELECT grn FROM agents),
		(SELECT agent_grn FROM agent_executions),
		(SELECT agent_grn FROM agent_tokens WHERE token_hash = 'h1')`).Scan(&record, &execution, &token))
	assert.Equal(t, []string{bot, bot, bot}, []string{record, execution, token})
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM audit_credential_events WHERE credential = 'agent_token'"))
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM machine_authentication_evidence WHERE path = 'agent_mint'"))
}
