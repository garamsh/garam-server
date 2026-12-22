package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	mig187Org   = "grn:root/iam/org/mig187"
	mig187Ada   = "grn:mig187/iam/user/ada"
	mig187Bob   = "grn:mig187/iam/user/bob"
	mig187Task  = "c0000000-0000-0000-0000-000000000001"
	mig187Done  = "c0000000-0000-0000-0000-000000000002"
	mig187Plain = "c0000000-0000-0000-0000-000000000003"
)

// at186 is a schema at 000186 with an organization holding a task, a
// done one, a page of nobody's shared only to those listed, and a
// notice.
func at186(t *testing.T, name string) (*migrate.Migrate, *pgxpool.Pool) {
	t.Helper()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000187_"+name)
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(186))
	p, err := pgxpool.New(t.Context(), databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'mig187', now(), now())`, mig187Org)
	for _, u := range []string{mig187Ada, mig187Bob} {
		execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, 'x', now(), now())`, u)
	}
	page := func(id, properties string, listed bool) {
		execSQL(t, p, `INSERT INTO cowork_nodes (id, org_grn, title, kind, author_grn, editor_grn, size, position, properties, listed_only)
			VALUES ($1, $2, 'Plan', 'page', $3, $3, 0, 'a', $4::jsonb, $5)`, id, mig187Org, mig187Ada, properties, listed)
	}
	page(mig187Task, `{"assignee":"`+mig187Bob+`","status":"doing"}`, false)
	page(mig187Done, `{"assignee":"`+mig187Ada+`","status":"done"}`, false)
	page(mig187Plain, `{"status":"review"}`, true)
	execSQL(t, p, `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by) VALUES ($1, $2, 'manage', $2)`, mig187Plain, mig187Ada)
	execSQL(t, p, `INSERT INTO cowork_notices (node_id, user_grn, by_grn, kind) VALUES ($1, $2, $3, 'assigned')`, mig187Task, mig187Bob, mig187Ada)
	execSQL(t, p, `UPDATE policy_feed SET enabled = true`)
	execSQL(t, p, `DELETE FROM policy_outbox`)
	return m, p
}

// TestMigration000187_TakesTheTasksThereAreIntoTheIndex holds what the
// upgrade does to stored rows: each page with an assignee is a task with
// its first move and whom it names, a notice stays as it is, unread, and
// the policy service is told of each restricted page's new forbid and
// listings.
func TestMigration000187_TakesTheTasksThereAreIntoTheIndex(t *testing.T) {
	m, p := at186(t, "up")
	require.NoError(t, m.Migrate(187))

	assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM cowork_tasks`))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_tasks WHERE node_id = $1 AND done_at IS NOT NULL`, mig187Done))
	assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM cowork_task_people WHERE node_id = $1`, mig187Task), "its assignee and its author")
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_task_people WHERE node_id = $1`, mig187Done), "one row for one person")
	var said string
	require.NoError(t, p.QueryRow(t.Context(), `SELECT convert_from(said, 'UTF8') FROM cowork_task_moves WHERE node_id = $1`, mig187Task).Scan(&said))
	assert.JSONEq(t, `{"move":"assign","status":"doing","to":"`+mig187Bob+`"}`, said)
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_notices WHERE user_grn = $1 AND read_at IS NULL AND comment_id IS NULL`, mig187Bob))

	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM policy_outbox WHERE entity_type = 'Iam::DocumentAccess'
		AND entity_id = 'restrict grn:mig187/iam/document/`+mig187Plain+`'`))
	assert.Equal(t, 3, countRows(t, p, `SELECT count(*) FROM policy_outbox WHERE entity_type = 'Iam::Listing'
		AND entity_id LIKE 'grn:mig187/iam/listing/`+mig187Plain+`-page-%'`))
}

// TestMigration000187_DownGivesTheSchemaOf000186Back compares every
// function, column, index and constraint with what 000186 left, and
// finds the pages and the notices of pages where they were.
func TestMigration000187_DownGivesTheSchemaOf000186Back(t *testing.T) {
	m, p := at186(t, "back")
	schema := func() []string {
		rows, err := p.Query(t.Context(), `
			SELECT p.proname || ' ' || pg_get_functiondef(p.oid) FROM pg_proc p WHERE p.pronamespace = current_schema()::regnamespace AND p.prokind = 'f'
			UNION ALL SELECT table_name || '.' || column_name || ' ' || data_type || ' ' || is_nullable FROM information_schema.columns WHERE table_schema = current_schema()
			UNION ALL SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema()
			UNION ALL SELECT conrelid::regclass || ' ' || conname || ' ' || pg_get_constraintdef(oid) FROM pg_constraint WHERE connamespace = current_schema()::regnamespace
			UNION ALL SELECT pg_get_triggerdef(t.oid) FROM pg_trigger t JOIN pg_class c ON c.oid = t.tgrelid WHERE c.relnamespace = current_schema()::regnamespace AND NOT t.tgisinternal
			ORDER BY 1`)
		require.NoError(t, err)
		var out []string
		for rows.Next() {
			var s string
			require.NoError(t, rows.Scan(&s))
			out = append(out, s)
		}
		require.NoError(t, rows.Err())
		return out
	}
	before := schema()
	require.NoError(t, m.Migrate(187))
	require.NotEqual(t, before, schema(), "control: the upgrade changes it")
	require.NoError(t, m.Migrate(186))
	assert.Equal(t, before, schema())
	assert.Equal(t, 3, countRows(t, p, `SELECT count(*) FROM cowork_nodes`))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_notices`))
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM policy_outbox WHERE entity_id LIKE '%-page-%'`))
	require.NoError(t, m.Migrate(187), "and up again")
}

// TestMigration000187_DownRefusesWhatTheEarlierModelCannotHold holds
// that rolling back widens no access in silence and drops nothing it
// cannot read.
func TestMigration000187_DownRefusesWhatTheEarlierModelCannotHold(t *testing.T) {
	for name, held := range map[string]string{
		"pageonly": `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by, page_only) VALUES ('` + mig187Plain + `', '` + mig187Bob + `', 'edit', '` + mig187Ada + `', true)`,
		"untold":   `INSERT INTO policy_outbox (entity_type, entity_id) VALUES ('Iam::DocumentAccess', 'page grn:mig187/iam/document/` + mig187Plain + ` ` + mig187Bob + `')`,
		"sealed":   `UPDATE cowork_task_moves SET key_version = 1, said = '\x01'::bytea || int4send(1) || convert_to(repeat('x', 40), 'UTF8')`,
	} {
		t.Run(name, func(t *testing.T) {
			m, p := at186(t, "no_"+name)
			require.NoError(t, m.Migrate(187))
			execSQL(t, p, held)
			require.Error(t, m.Migrate(186), "the way down stops")
			assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM cowork_task_moves`), "nothing was undone")
			if name == "untold" {
				assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM policy_outbox WHERE entity_id LIKE 'page %'`), "and the service is still to be told")
			}
		})
	}
}

// TestMigration000187_LeavesASealedPageToTheSealingAndTasksWithoutWakes
// holds what else the upgrade makes of the pages there are: one it
// cannot read is on the list the sealing reads, a task keeps no wake and
// a meeting does, and a bot that only answers for a task has it in no
// Inbox.
func TestMigration000187_LeavesASealedPageToTheSealingAndTasksWithoutWakes(t *testing.T) {
	const sealed, bot = "c0000000-0000-0000-0000-000000000004", "grn:mig187/iam/bot/helper"
	m, p := at186(t, "rest")
	execSQL(t, p, `INSERT INTO cowork_space_keys (org_grn, version, wrapped) VALUES ($1, 1, '\x01')`, mig187Org)
	const some = `'\x01'::bytea || int4send(1) || convert_to(repeat('x', 40), 'UTF8')`
	execSQL(t, p, `INSERT INTO cowork_nodes (id, org_grn, title, kind, author_grn, editor_grn, size, position, properties, body, key_version,
			title_sealed, body_sealed, properties_sealed, sheet_sealed, links_sealed)
		VALUES ($1, $2, '', 'page', $3, $3, 0, 'b', '{}', '', 1, `+some+`, `+some+`, `+some+`, `+some+`, `+some+`)`, sealed, mig187Org, mig187Ada)
	execSQL(t, p, `UPDATE cowork_nodes SET properties = properties || jsonb_build_object('accountable', $2::text) WHERE id = $1`, mig187Task, bot)
	for _, page := range []string{mig187Task, mig187Plain} {
		execSQL(t, p, `INSERT INTO cowork_wakes (node_id, who, at) VALUES ($1, $2, now() + interval '1 hour')`, page, mig187Bob)
	}
	require.NoError(t, m.Migrate(187))

	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_tasks_unread WHERE node_id = $1`, sealed))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_tasks_unread`), "one it read is on no list")
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM cowork_wakes WHERE node_id = $1`, mig187Task))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_wakes WHERE node_id = $1`, mig187Plain), "control: a page nobody is assigned to is a meeting still")
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM cowork_task_people WHERE who_grn = $1`, bot))
	assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM cowork_task_people WHERE node_id = $1`, mig187Task))
}
