package integration_test

import (
	"errors"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The migration fills in the names of the runs kept, and from then on the
// database keeps and forgets them itself.
func TestTaskForget_ItsMigrationGoesDownAndUp(t *testing.T) {
	url := isolatedSchema(t, pool(t), "migrate_task_conversations")
	m, err := migrate.New("file://"+migrationsDir(t), url)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	// This migration is the last, so the schema before it is one step
	// back whatever number it is given.
	if err := m.Up(); !errors.Is(err, migrate.ErrNoChange) {
		require.NoError(t, err)
	}
	require.NoError(t, m.Steps(-1))
	p := connect(t, url, nil)
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('grn:acme', 'acme', now(), now())`)
	execSQL(t, p, `INSERT INTO cowork_space_keys (org_grn, version, wrapped) VALUES ('grn:acme', 1, 'wrapped')`)
	const task = "00000000-0000-0000-0000-000000000001"
	execSQL(t, p, `INSERT INTO tasks (id, org_grn, head, text, key_version)
		SELECT $1, 'grn:acme', sealed, sealed, 1
		FROM (SELECT '\x01'::bytea || int4send(1) || decode(repeat('00', 40), 'hex') AS sealed) s`, task)
	run := func(bot, conversation string, session any) {
		execSQL(t, p, `INSERT INTO bot_runs (org_grn, bot_grn, kind, task_id, conversation, session_id)
			VALUES ('grn:acme', $1, 'given', $2, $3, $4)`, bot, task, conversation, session)
	}
	const before, after = "00000000-0000-0000-0000-0000000000b1", "00000000-0000-0000-0000-0000000000a1"
	run("grn:bot", before, nil)

	require.NoError(t, m.Steps(1))
	run("grn:bot", after, nil)
	run("grn:bot", after, nil)
	kept := `SELECT count(*) FROM bot_task_conversations`
	assert.Equal(t, 2, countRows(t, p, kept))

	execSQL(t, p, `DELETE FROM tasks WHERE id = $1`, task)
	assert.Zero(t, countRows(t, p, kept))
	assert.Equal(t, []string{after, before}, texts(t, p,
		`SELECT context_id::text FROM bot_chat_forgets WHERE bot_grn = 'grn:bot' ORDER BY 1`))

	require.NoError(t, m.Steps(-1))
	require.NoError(t, m.Steps(1))
}
