package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	mig179Org    = "grn:root/iam/org/mig179"
	mig179Ada    = "grn:mig179/iam/user/ada"
	mig179Bob    = "grn:mig179/iam/user/bob"
	mig179Memory = "b0000000-0000-0000-0000-000000000001"
	mig179Home   = "b0000000-0000-0000-0000-000000000002"
	mig179Page   = "b0000000-0000-0000-0000-000000000003"
)

// TestMigration000179_AnUpgradeWithTheFeedOnMarksEveryRestrictionAndShare
// applies 000179 to an organization whose feed is already on, holding a
// bot's home page and a shared page, and finds the marks the policy
// service needs to hold them: the restriction of the home, the share,
// the organization's default role and every page.
func TestMigration000179_AnUpgradeWithTheFeedOnMarksEveryRestrictionAndShare(t *testing.T) {
	databaseURL := isolatedSchema(t, pool(t), "migrate_000179_feed")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(178))
	p, err := pgxpool.New(t.Context(), databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)

	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'mig179', now(), now())`, mig179Org)
	page := func(id, parent any, reserved any, title string) {
		execSQL(t, p, `INSERT INTO cowork_nodes (id, org_grn, title, kind, reserved, author_grn, editor_grn, size, parent_id, position)
			VALUES ($1, $2, $3, 'page', $4, $5, $5, 0, $6, 'a')`, id, mig179Org, title, reserved, mig179Ada, parent)
	}
	page(mig179Memory, nil, "memory", ".memory")
	page(mig179Home, mig179Memory, nil, "Lesson")
	page(mig179Page, nil, nil, "Plans")
	execSQL(t, p, `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by) VALUES ($1, $2, 'edit', $3)`,
		mig179Page, mig179Bob, mig179Ada)
	execSQL(t, p, `UPDATE policy_feed SET enabled = true`)
	execSQL(t, p, `DELETE FROM policy_outbox`)

	require.NoError(t, m.Migrate(179))

	marked := func(kind, id string) int {
		return countRows(t, p, `SELECT count(*) FROM policy_outbox WHERE entity_type = $1 AND entity_id = $2`, kind, id)
	}
	doc := func(id string) string { return "grn:mig179/iam/document/" + id }
	assert.Equal(t, 1, marked("Iam::Document", doc(mig179Page)), "a page is marked")
	assert.Equal(t, 1, marked("Iam::DocumentAccess", "restrict "+doc(mig179Home)), "a bot's home carries its restriction")
	assert.Equal(t, 0, marked("Iam::DocumentAccess", "restrict "+doc(mig179Page)), "a page that restricts nothing does not")
	assert.Equal(t, 1, marked("Iam::DocumentAccess", "share "+doc(mig179Page)+" "+mig179Bob), "a share is marked")
	assert.Equal(t, 1, marked("Iam::DocumentAccess", "default "+mig179Org), "the default role is marked")
}

// TestMigration000179_DownRefusesWhileARestrictionOrAViewShareStays
// holds that rolling back never widens access in silence: a page shared
// only to those listed, or a share that only views, stops it.
func TestMigration000179_DownRefusesWhileARestrictionOrAViewShareStays(t *testing.T) {
	for name, widen := range map[string]string{
		"listed": `UPDATE cowork_nodes SET listed_only = true WHERE id = '` + mig179Page + `'`,
		"view":   `UPDATE cowork_shares SET role = 'view'`,
	} {
		t.Run(name, func(t *testing.T) {
			databaseURL := isolatedSchema(t, pool(t), "migrate_000179_down_"+name)
			m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
			require.NoError(t, err)
			t.Cleanup(func() { _, _ = m.Close() })
			require.NoError(t, m.Migrate(178))
			p, err := pgxpool.New(t.Context(), databaseURL)
			require.NoError(t, err)
			t.Cleanup(p.Close)
			execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'mig179', now(), now())`, mig179Org)
			execSQL(t, p, `INSERT INTO cowork_nodes (id, org_grn, title, kind, author_grn, editor_grn, size, position)
				VALUES ($1, $2, 'Plans', 'page', $3, $3, 0, 'a')`, mig179Page, mig179Org, mig179Ada)
			execSQL(t, p, `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by) VALUES ($1, $2, 'edit', $3)`,
				mig179Page, mig179Bob, mig179Ada)
			require.NoError(t, m.Migrate(179))
			execSQL(t, p, widen)

			require.Error(t, m.Migrate(178), "the way down stops")
			assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_shares`), "nothing was undone")
			_, err = p.Exec(t.Context(), `SELECT listed_only FROM cowork_nodes LIMIT 1`)
			assert.NoError(t, err, "the column is still there")
		})
	}
}
