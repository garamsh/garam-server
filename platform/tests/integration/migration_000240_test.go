package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
)

// TestMigration000240_MovesHandedOutInvitationsToTheirHash holds that
// an invitation issued before the migration still opens by the token its
// link carries, and that the way down keeps the accepted one and deletes
// the pending one, whose token a hash cannot give back (ADR-0439).
func TestMigration000240_MovesHandedOutInvitationsToTheirHash(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000240_invitations")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(236))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)

	root := orgRootGRN("aged").String()
	const inviter = "grn:root/iam/user/u"
	execSQL(t, p, "INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'aged', now(), now())", root)
	execSQL(t, p, "INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, 'u', now(), now())", inviter)
	execSQL(t, p, `INSERT INTO invitations (token, org_grn, role, created_by, created_at, expires_at)
		VALUES ('handed-out', $1, 'member', $2, now(), now() + interval '1 day')`, root, inviter)
	execSQL(t, p, `INSERT INTO invitations (token, org_grn, role, created_by, created_at, expires_at, accepted_by, accepted_at)
		VALUES ('spent', $1, 'member', $2, now(), now() + interval '1 day', $2, now())`, root, inviter)

	require.NoError(t, m.Migrate(240))
	got, err := orgpg.New(p).GetInvitation(ctx, "handed-out")
	require.NoError(t, err)
	assert.False(t, got.Accepted())
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM invitations WHERE token_hash IN ('handed-out', 'spent')"))

	require.NoError(t, m.Migrate(236), "000240 rolls back")
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM invitations"))
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM invitations WHERE accepted_at IS NOT NULL"))
}
