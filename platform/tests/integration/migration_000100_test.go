package integration_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// beforeRename is the version 000100 applies over.
const beforeRename = 99

// beforeBotTables is the last version whose tables still say agent:
// 000143 renames them, so these tests stop short of it.
const beforeBotTables = 142

// renameSeed is what an organization holds of one agent at
// beforeRename: the record, its execution and token, a grant naming
// agent operations, and the policy feed's rows for it.
const renameSeed = `
UPDATE policy_feed SET enabled = true;
INSERT INTO orgs (grn, name, created_at, updated_at)
VALUES ('grn:root/iam/org/mig', 'mig', now(), now()),
       ('grn:root/iam/org/other', 'other', now(), now());
INSERT INTO agents (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at)
VALUES ('grn:mig/iam/agent/a1', 'grn:root/iam/org/mig', 'ready', 'connected', now(), now());
INSERT INTO agent_executions (agent_grn, updated_at) VALUES ('grn:mig/iam/agent/a1', now());
INSERT INTO operators (grn, org_grn, registered_by, created_at, name)
VALUES ('grn:mig/iam/operator/op1', 'grn:root/iam/org/mig', 'grn:mig/iam/user/ada', now(), 'op1');
INSERT INTO agent_tokens (token_hash, serial, agent_grn, assignee_grn, epoch, issued_at, expires_at)
VALUES ('h1', 't' || repeat('0', 32), 'grn:mig/iam/agent/a1', 'grn:mig/iam/operator/op1', 1, now(), now() + interval '1 hour');
INSERT INTO operator_delegations (id, org_grn, operator_grn, request_id, operations, expires_at, granted_by, granted_at)
VALUES ('g-1', 'grn:root/iam/org/mig', 'grn:mig/iam/operator/op1', 'r-1',
        '{iam:agent.create,iam:agent-template.read}', now() + interval '1 hour', 'grn:mig/iam/user/ada', now());
INSERT INTO apps (grn, slug, name, visibility, instances, delivery,
                  requested_actions, fixed_policies, review_actions, review_bot_hosting)
VALUES ('grn:root/iam/app/rename-app', 'rename-app', 'rename', 'private', 'many', 'pull',
        '{iam:agent.create,iam:agent.read,iam:bot.read}', '{iam:agent.read,iam:message.send}',
        '{iam:agent.activate,iam:agent-template.publish}', false);
`

// declareInstallation installs the app in an organization, and
// declareInstance gives it the one instance a bot is declared in.
const declareInstallation = `
INSERT INTO installations (grn, org_grn, app_grn, scope, created_by, created_at, accepted_actions)
VALUES ('grn:' || $1 || '/iam/installation/rename-app', 'grn:root/iam/org/' || $1,
        'grn:root/iam/app/rename-app', 'organization', 'grn:' || $1 || '/iam/user/ada', now(),
        '{iam:agent.read,iam:message.send}')
ON CONFLICT DO NOTHING;
`

const declareInstance = `
INSERT INTO instances (grn, org_grn, installation_grn, created_by, created_at, name)
VALUES ('grn:' || $1 || '/iam/instance/i1', 'grn:root/iam/org/' || $1,
        'grn:' || $1 || '/iam/installation/rename-app', 'grn:' || $1 || '/iam/user/ada', now(), 'i1')
ON CONFLICT DO NOTHING;
`

const declareBot = `
INSERT INTO bot_declarations (id, instance_grn, generation, kind, namespace, name, object, last_seq, tombstoned, created_at, updated_at)
VALUES ($2, 'grn:' || $1 || '/iam/instance/i1', 1, 'Bot', 'default', $2, '{}', 1, false, now(), now());
`

func declareBotIn(ctx context.Context, conn *pgx.Conn, org, id string) error {
	for _, sql := range []string{declareInstallation, declareInstance} {
		if _, err := conn.Exec(ctx, sql, org); err != nil {
			return err
		}
	}
	if _, err := conn.Exec(ctx, `INSERT INTO bot_declaration_ids (id) VALUES ($1) ON CONFLICT DO NOTHING`, id); err != nil {
		return err
	}
	_, err := conn.Exec(ctx, declareBot, org, id)
	return err
}

func insertAgent(ctx context.Context, conn *pgx.Conn, grn string) error {
	_, err := conn.Exec(ctx, `INSERT INTO agents (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at)
		VALUES ($1, 'grn:root/iam/org/' || grn_org($1), 'pending', 'unknown', now(), now())`, grn)
	return err
}

// renameSchema migrates a schema of its own to beforeRename and
// answers a connection that resolves to it.
func renameSchema(t *testing.T, name string) (*migrate.Migrate, *pgx.Conn) {
	t.Helper()
	ctx := context.Background()
	databaseURL := isolatedSchema(t, pool(t), name)
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(beforeRename))
	conn, err := pgx.Connect(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(ctx) })
	_, err = conn.Exec(ctx, renameSeed)
	require.NoError(t, err)
	return m, conn
}

// agentNames counts, over every text, text[] and jsonb column of the
// connection's schema, the values that still name an agent: an
// `iam/agent` GRN, an `iam:agent` action or the `Iam::Agent` type.
func agentNames(t *testing.T, conn *pgx.Conn) map[string]int {
	t.Helper()
	ctx := context.Background()
	rows, err := conn.Query(ctx, `SELECT table_name, column_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND data_type IN ('text', 'ARRAY', 'jsonb')
		  AND table_name IN (SELECT table_name FROM information_schema.tables
		                     WHERE table_schema = current_schema() AND table_type = 'BASE TABLE')`)
	require.NoError(t, err)
	columns, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ Table, Column string }])
	require.NoError(t, err)
	require.NotEmpty(t, columns)
	found := map[string]int{}
	for _, c := range columns {
		var n int
		require.NoError(t, conn.QueryRow(ctx, `SELECT count(*) FROM `+pgx.Identifier{c.Table}.Sanitize()+
			` WHERE `+pgx.Identifier{c.Column}.Sanitize()+`::text ~ '/iam/agent/|iam:agent|Iam::Agent'`).Scan(&n))
		if n > 0 {
			found[c.Table+"."+c.Column] = n
		}
	}
	return found
}

// agentDefinitions lists the constraints and functions of the
// connection's schema whose definition still names an agent: the
// `agent` service type as a literal, an `iam:agent` action, the
// `Iam::Agent` type or an `iam/agent` GRN.
func agentDefinitions(t *testing.T, conn *pgx.Conn) []string {
	t.Helper()
	rows, err := conn.Query(context.Background(), `
		SELECT c.conrelid::regclass || '.' || c.conname FROM pg_constraint c
		WHERE c.connamespace = current_schema()::regnamespace
		  AND pg_get_constraintdef(c.oid) ~ $1
		UNION ALL
		SELECT p.proname FROM pg_proc p
		WHERE p.pronamespace = current_schema()::regnamespace AND p.prokind = 'f'
		  AND pg_get_functiondef(p.oid) ~ $1
		ORDER BY 1`, `'agent'|iam:agent|Iam::Agent|/iam/agent/`)
	require.NoError(t, err)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return names
}

// renamed is what the seeded agent reads as after the rename.
func renamed(t *testing.T, conn *pgx.Conn) []any {
	t.Helper()
	var agent, token, execution string
	var operations, outbox []string
	var requested, fixed, review, accepted []string
	require.NoError(t, conn.QueryRow(context.Background(), `SELECT
		(SELECT grn FROM agents WHERE org_grn = 'grn:root/iam/org/mig'),
		(SELECT agent_grn FROM agent_tokens WHERE token_hash = 'h1'),
		(SELECT agent_grn FROM agent_executions),
		(SELECT operations FROM operator_delegations WHERE id = 'g-1'),
		(SELECT array_agg(DISTINCT entity_type || ' ' || entity_id ORDER BY entity_type || ' ' || entity_id)
		 FROM policy_outbox WHERE entity_id LIKE 'grn:mig/iam/%/a1'),
		(SELECT array_agg(DISTINCT a COLLATE "C" ORDER BY a COLLATE "C") FROM apps, unnest(requested_actions) AS a
		 WHERE slug = 'rename-app'),
		(SELECT array_agg(DISTINCT a COLLATE "C" ORDER BY a COLLATE "C") FROM apps, unnest(fixed_policies) AS a
		 WHERE slug = 'rename-app'),
		(SELECT array_agg(DISTINCT a COLLATE "C" ORDER BY a COLLATE "C") FROM apps, unnest(review_actions) AS a
		 WHERE slug = 'rename-app'),
		(SELECT array_agg(DISTINCT a COLLATE "C" ORDER BY a COLLATE "C") FROM installations, unnest(accepted_actions) AS a
		 WHERE org_grn = 'grn:root/iam/org/other')`).
		Scan(&agent, &token, &execution, &operations, &outbox, &requested, &fixed, &review, &accepted))
	return []any{agent, token, execution, operations, outbox, requested, fixed, review, accepted}
}

// TestMigration000100_RenamesEveryAgentNameToItsBotOne applies 000100
// over an organization holding an agent, and a declared bot of the
// same identifier in another organization, which does not stop it.
// After it no column of the schema names an agent, the agent and what
// hangs off it read as the bot, and a second run changes nothing.
// An `iam/agent` GRN is refused from then on, beside its control.
func TestMigration000100_RenamesEveryAgentNameToItsBotOne(t *testing.T) {
	ctx := context.Background()
	m, conn := renameSchema(t, "migrate_000100_rename")
	require.NoError(t, declareBotIn(ctx, conn, "other", "a1"),
		"another organization's bot of the same identifier")
	require.NotEmpty(t, agentNames(t, conn), "the scan finds the agent names seeded")
	require.NotEmpty(t, agentDefinitions(t, conn), "the scan finds the checks and functions naming an agent")

	require.NoError(t, m.Migrate(beforeBotTables))
	assert.Empty(t, agentNames(t, conn))
	assert.Empty(t, agentDefinitions(t, conn))
	bot := "grn:mig/iam/bot/a1"
	want := []any{bot, bot, bot,
		[]string{"iam:bot.create", "iam:bot-template.read"},
		[]string{"Iam::Bot " + bot},
		[]string{"iam:bot.create", "iam:bot.read"},
		[]string{"iam:bot.read", "iam:message.send"},
		[]string{"iam:bot-template.publish", "iam:bot.activate"},
		[]string{"iam:bot.read", "iam:message.send"}}
	assert.Equal(t, want, renamed(t, conn))

	up, err := os.ReadFile(filepath.Join(migrationsDir(t), "000100_agent_renamed_bot.up.sql"))
	require.NoError(t, err)
	tx, err := conn.Begin(ctx)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, string(up))
	require.NoError(t, err, "a second run applies")
	require.NoError(t, tx.Commit(ctx))
	assert.Equal(t, want, renamed(t, conn), "a second run changes nothing")

	assert.Error(t, insertAgent(ctx, conn, "grn:mig/iam/agent/a2"), "an iam/agent GRN is refused")
	assert.NoError(t, insertAgent(ctx, conn, "grn:mig/iam/bot/a2"), "the control: its bot GRN is stored")
}

// TestMigration000100_AnIdentifierHeldTwiceRefusesTheRenameAndAfterIt
// holds both halves of ADR-0203 decision 4. Over an agent and a
// declared bot of one identifier in one organization the migration
// fails and the agent is as it was. After the migration, creating
// either under an identifier the other holds is refused, each beside
// a control of an identifier nobody holds.
func TestMigration000100_AnIdentifierHeldTwiceRefusesTheRenameAndAfterIt(t *testing.T) {
	ctx := context.Background()

	t.Run("before", func(t *testing.T) {
		m, conn := renameSchema(t, "migrate_000100_held")
		require.NoError(t, declareBotIn(ctx, conn, "mig", "a1"))
		require.Error(t, m.Up())
		var agent string
		require.NoError(t, conn.QueryRow(ctx, `SELECT grn FROM agents`).Scan(&agent))
		assert.Equal(t, "grn:mig/iam/agent/a1", agent, "the failed run changed nothing")
	})

	t.Run("after", func(t *testing.T) {
		m, conn := renameSchema(t, "migrate_000100_after")
		require.NoError(t, m.Migrate(beforeBotTables))

		assert.Error(t, declareBotIn(ctx, conn, "mig", "a1"), "a declaration of the agent's identifier")
		assert.NoError(t, declareBotIn(ctx, conn, "mig", "d1"), "the control: a declaration of a free one")
		assert.Error(t, insertAgent(ctx, conn, "grn:mig/iam/bot/d1"), "an agent of the declaration's identifier")
		assert.NoError(t, insertAgent(ctx, conn, "grn:mig/iam/bot/a3"), "the control: an agent of a free one")
	})
}
