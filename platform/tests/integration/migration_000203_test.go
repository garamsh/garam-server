package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// TestMigration000203_GoesBackAndCountsNothingOfWhatItDrops goes back
// with a question and its answer kept.
func TestMigration000203_GoesBackAndCountsNothingOfWhatItDrops(t *testing.T) {
	const page, errand, question = "d0000000-0000-0000-0000-000000000001", "d0000000-0000-0000-0000-000000000002", "d0000000-0000-0000-0000-000000000003"
	databaseURL := isolatedSchema(t, pool(t), "migrate_000203")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(errandWritesMigration))
	p, err := pgxpool.New(t.Context(), databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	org, bob := grn.Org("mig203"), "grn:root/iam/user/bob"
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'mig203', now(), now())`, org.String())
	execSQL(t, p, `INSERT INTO cowork_nodes (id, org_grn, title, body, kind, author_grn, editor_grn, size, position)
		VALUES ($1, $2, 'Plan', 'one', 'page', $3, $3, 3, 'a')`, page, org.String(), bob)
	execSQL(t, p, `INSERT INTO cowork_errands (owner_grn, id, org_grn, node_id, bot_grn, bot_name, state)
		VALUES ($1, $2, $3, $4, 'grn:root/iam/bot/scout', 'Scout', 'waiting')`, bob, errand, org.String(), page)
	execSQL(t, p, `INSERT INTO cowork_errand_questions (id, node_id, owner_grn, errand_id, conversation, said)
		VALUES ($1, $2, $3, $4, 1, '{"kind":"question","text":"Which?"}')`, question, page, bob, errand)
	execSQL(t, p, `INSERT INTO cowork_errand_answers (node_id, question_id, said) VALUES ($1, $2, '{"words":"both"}')`, page, question)
	store := documentpg.New(p, yjsEngine(t), spaceKeys(t))
	counted := liveWorld{store: store, w: registrationWorld{org: org, pool: p}}
	countedBytes(t, counted, "control: they are counted")
	require.NoError(t, m.Migrate(202))
	countedBytes(t, counted, "what is dropped is counted no more")
	require.NoError(t, m.Migrate(errandWritesMigration), "and up again")
	countedBytes(t, counted, "up again")
}
