package integration_test

import (
	"context"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 295 marks every organization's tasks moved, one whose move
// had begun too, and the notices of no organization, and leaves a mark
// that was there as it is (garam-server ADR-0499).
func TestMigration000295_MarksEveryOrganizationMoved(t *testing.T) {
	ctx := context.Background()
	url := isolatedSchema(t, pool(t), "migrate_000295")
	m, err := migrate.New("file://"+migrationsDir(t), url)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(292))
	p, err := pgxpool.New(ctx, url)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	for _, slug := range []string{"unmoved", "moving", "moved"} {
		orgRow(t, p, orgRootGRN(slug), slug)
	}
	execSQL(t, p, `INSERT INTO task_moving (org_grn, moved_at) VALUES ($1, NULL), ($2, '2020-01-01')`,
		orgRootGRN("moving").String(), orgRootGRN("moved").String())

	require.NoError(t, m.Migrate(295))

	rows, err := p.Query(ctx, `SELECT o.name FROM orgs o JOIN task_moving m ON m.org_grn = o.grn
		WHERE m.moved_at > '2021-01-01' ORDER BY o.name`)
	require.NoError(t, err)
	now, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	assert.Equal(t, []string{"moving", "unmoved"}, now)
	var left, kept int
	require.NoError(t, p.QueryRow(ctx, `SELECT (SELECT count(*) FROM notice_moving WHERE moved_at IS NULL),
		(SELECT count(*) FROM task_moving WHERE moved_at = '2020-01-01')`).Scan(&left, &kept))
	assert.Zero(t, left)
	assert.Equal(t, 1, kept)
}
