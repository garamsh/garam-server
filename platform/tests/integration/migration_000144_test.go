package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration000144_RemovesWhatAPersonOwned applies 000144 (ADR-0323)
// over a person's default-cluster installation and instance with a bot
// declared on it, beside an organization's. The person's go with their
// declaration, the organization's stay, and neither table keeps an
// owner column for a person. The way down puts the column back and
// brings none of the removed rows back.
func TestMigration000144_RemovesWhatAPersonOwned(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000144_personal_ownership")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(143))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)

	const (
		app          = "grn:root/iam/app/garam-default-cluster"
		org          = "grn:root/iam/org/mig144"
		ada          = "grn:root/iam/user/ada"
		orgInstall   = "grn:mig144/iam/installation/garam-default-cluster"
		orgInstance  = "grn:mig144/iam/instance/0123456789abcdef"
		adaInstall   = "grn:user-ada/iam/installation/garam-default-cluster"
		adaInstance  = "grn:user-ada/iam/instance/fedcba9876543210"
		adaBot       = "b-ada"
		organization = "organization"
	)
	execSQL(t, p, "INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'mig144', now(), now())", org)
	execSQL(t, p, "INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, 'ada', now(), now())", ada)
	execSQL(t, p, `INSERT INTO installations (grn, org_grn, app_grn, scope, created_by, created_at)
		VALUES ($1, $2, $3, $4, $3, now())`, orgInstall, org, app, organization)
	execSQL(t, p, `INSERT INTO installations (grn, user_grn, app_grn, scope, created_by, created_at)
		VALUES ($1, $2, $3, $4, $3, now())`, adaInstall, ada, app, organization)
	execSQL(t, p, `INSERT INTO instances (grn, org_grn, installation_grn, created_by, created_at, name)
		VALUES ($1, $2, $3, $4, now(), 'default cluster')`, orgInstance, org, orgInstall, app)
	execSQL(t, p, `INSERT INTO instances (grn, user_grn, installation_grn, created_by, created_at, name, metered)
		VALUES ($1, $2, $3, $4, now(), 'default cluster', false)`, adaInstance, ada, adaInstall, app)
	execSQL(t, p, "INSERT INTO bot_declaration_ids (id) VALUES ($1)", adaBot)
	execSQL(t, p, `INSERT INTO bot_declarations (id, instance_grn, generation, kind, namespace, name, object, last_seq, tombstoned, created_at, updated_at)
		VALUES ($1, $2, 1, 'Bot', 'user-ada', $1, '{}', 1, false, now(), now())`, adaBot, adaInstance)

	require.NoError(t, m.Migrate(144))

	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM installations WHERE grn = $1", orgInstall), "the organization's installation stays")
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM instances WHERE grn = $1", orgInstance), "the organization's instance stays")
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM installations WHERE grn = $1", adaInstall), "the person's installation goes")
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM instances WHERE grn = $1", adaInstance), "the person's instance goes")
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM bot_declarations WHERE instance_grn = $1", adaInstance), "the person's bot goes with it")
	ownerColumns := `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name IN ('installations', 'instances') AND column_name = 'user_grn'`
	assert.Zero(t, countRows(t, p, ownerColumns), "no person owns an installation or an instance")
	_, err = p.Exec(ctx, `INSERT INTO installations (grn, org_grn, app_grn, scope, created_by, created_at)
		VALUES ($1, NULL, $2, $3, $2, now())`, adaInstall, app, organization)
	assert.Error(t, err, "an installation names its organization")

	require.NoError(t, m.Migrate(143), "000144 rolls back")
	assert.Equal(t, 2, countRows(t, p, ownerColumns), "the owner column comes back on both tables")
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM instances WHERE user_grn IS NOT NULL"), "the removed rows do not come back")
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM instances WHERE grn = $1", orgInstance))
}
