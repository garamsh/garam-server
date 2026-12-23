package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// TestMigration000188_ACommentBecomesAConversationAndGoesBack holds what
// the upgrade does to the comments there are, that going back stops
// while one is sealed, and that it then leaves each comment that says
// something and counts nothing of what it drops.
func TestMigration000188_ACommentBecomesAConversationAndGoesBack(t *testing.T) {
	const page, first, second = "d0000000-0000-0000-0000-000000000001", "d0000000-0000-0000-0000-000000000002", "d0000000-0000-0000-0000-000000000003"
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000188")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(187))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	org, ada := grn.Org("mig188"), "grn:root/iam/user/ada"
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'mig188', now(), now())`, org.String())
	execSQL(t, p, `INSERT INTO cowork_nodes (id, org_grn, title, body, kind, author_grn, editor_grn, size, position)
		VALUES ($1, $2, 'Plan', E'one two\n', 'page', $3, $3, 0, 'a')`, page, org.String(), ada)
	for _, id := range []string{first, second} {
		execSQL(t, p, `INSERT INTO cowork_comments (id, node_id, author_grn, body) VALUES ($1, $2, $3, 'noted')`, id, page, ada)
	}
	// The store is that of the last migration.
	require.NoError(t, m.Migrate(errandWritesMigration))
	store := documentpg.New(p, yjsEngine(t), spaceKeys(t))
	counted := liveWorld{store: store, w: registrationWorld{org: org, pool: p}}
	countedBytes(t, counted, "after the upgrade")
	s := said{t, store, onPage(org, page)}
	list := s.list(openThreads)
	require.Len(t, list.Threads, 2, "each comment began one, about the page")
	assert.Nil(t, list.Threads[0].Place)
	assert.Equal(t, "noted", list.Threads[0].First.Body)

	held := s.add(ada, onWords("which?", "two"))
	s.add(ada, document.CommentDraft{Body: "that", Thread: held.ID})
	s.add(ada, document.CommentDraft{Body: "it is", Thread: first})
	require.NoError(t, store.DeleteComment(ctx, s.on, ada, first, false))
	require.Error(t, m.Migrate(187), "the way back stops while a comment is sealed")
	require.NoError(t, m.Force(188))
	require.NoError(t, m.Migrate(errandWritesMigration))
	require.NoError(t, store.Unseal(ctx))
	require.NoError(t, m.Migrate(187))
	var left []string
	rows, err := p.Query(ctx, `SELECT body FROM cowork_comments ORDER BY seq`)
	require.NoError(t, err)
	for rows.Next() {
		var body string
		require.NoError(t, rows.Scan(&body))
		left = append(left, body)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{"noted", "which?", "that", "it is"}, left, "what a deleted one said was gone already")
	countedBytes(t, counted, "a place is counted no more")
	execSQL(t, p, `UPDATE cowork_comments SET body = 'longer than it was' WHERE body = 'that'`)
	countedBytes(t, counted, "and the triggers are those from before")
	require.NoError(t, m.Migrate(188), "and up again")
}
