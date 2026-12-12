package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration000105_RemovesTheCoworkAppAndItsInstallations applies
// 000105 over an organization holding the installations 000097 gave
// it: cowork's app and installation go, with the system permit the
// installation fed the policy service, and codehub's stay. The keys,
// instances and tokens held under the app go with it, and the feed
// is told of the installation and the instance. The way down writes
// the app and one installation per organization back, and nothing
// that hung from them.
func TestMigration000105_RemovesTheCoworkAppAndItsInstallations(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000105_cowork")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(96))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)

	root := orgRootGRN("aged").String()
	execSQL(t, p, "INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'aged', now(), now())", root)
	require.NoError(t, m.Migrate(104))
	const held = "SELECT count(*) FROM installations WHERE org_grn = $1 AND grn = $2"
	const appRows = "SELECT count(*) FROM apps WHERE grn = 'grn:root/iam/app/cowork'"
	require.Equal(t, 1, countRows(t, p, appRows))
	require.Equal(t, 1, countRows(t, p, held, root, "grn:aged/iam/installation/cowork"))

	// What an app that was registered and used leaves behind: a key, an
	// instance of the installation and a token the key was exchanged
	// for. The feed is on, so deleting each marks it.
	const inst = "grn:aged/iam/instance/c0w0rk"
	execSQL(t, p, "UPDATE policy_feed SET enabled = true")
	execSQL(t, p, `INSERT INTO app_keys (app_grn, kid, public_jwk)
		VALUES ('grn:root/iam/app/cowork', 'k1', '{}')`)
	execSQL(t, p, `INSERT INTO instances (grn, org_grn, created_by, created_at, name, installation_grn)
		VALUES ($1, $2, 'grn:aged/iam/user/u', now(), 'main', 'grn:aged/iam/installation/cowork')`, inst, root)
	execSQL(t, p, `INSERT INTO installation_tokens (token_hash, installation_grn, key_id, issued_at, expires_at)
		SELECT 'h1', 'grn:aged/iam/installation/cowork', id, now(), now() + interval '1 hour'
		FROM app_keys WHERE kid = 'k1'`)
	execSQL(t, p, "DELETE FROM policy_outbox")

	require.NoError(t, m.Migrate(105))
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM app_keys WHERE app_grn = 'grn:root/iam/app/cowork'"))
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM instances WHERE grn = $1", inst))
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM installation_tokens WHERE token_hash = 'h1'"))
	marks := outboxMarks(t, p)
	assert.Contains(t, marks, "Iam::Installation grn:aged/iam/installation/cowork", "the feed is told the installation went")
	assert.Contains(t, marks, "Iam::Instance "+inst, "the feed is told the instance went")
	assert.Zero(t, countRows(t, p, appRows))
	assert.Zero(t, countRows(t, p, held, root, "grn:aged/iam/installation/cowork"))
	assert.Equal(t, 1, countRows(t, p, held, root, "grn:aged/iam/installation/codehub"), "codehub's installation stands")
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM apps WHERE slug = 'codehub'"))

	require.NoError(t, m.Migrate(104), "000105 rolls back")
	assert.Equal(t, 1, countRows(t, p, appRows))
	assert.Equal(t, 1, countRows(t, p, held, root, "grn:aged/iam/installation/cowork"))
	sends := `SELECT count(*) FROM policy_entity_state('Iam::Installation', $1), unnest(operations) AS o
		WHERE o = 'iam:message.send'`
	assert.Equal(t, 1, countRows(t, p, sends, "grn:aged/iam/installation/cowork"))
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM instances WHERE grn = $1", inst), "an instance is not written back")
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM app_keys WHERE app_grn = 'grn:root/iam/app/cowork'"), "a key is not written back")
}
