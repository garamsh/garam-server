package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration000160_DeletesTheRowsThatNameASupervisor applies 000160
// (garam ADR-0345, garam-server#42) over an organization holding a bot
// a supervisor held, with its execution, a team and a project
// membership and an access token, beside a bot an operator holds, and
// credential events of the supervisor, of the operator and of the
// operator's bot. The supervisor's bot goes with its rows and the feed
// is told of it; the operator's bot and its membership stay. The
// supervisor's events go and the others stay. Afterwards neither a
// supervisor's assignment nor a supervisor's credential is accepted.
// The way down takes them again and restores no row.
func TestMigration000160_DeletesTheRowsThatNameASupervisor(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000160_supervisor_rows")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(159))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)

	const (
		org        = "grn:root/iam/org/mig160"
		team       = "grn:mig160/iam/group/eng"
		project    = "grn:mig160/iam/project/web"
		supervisor = "grn:mig160/iam/supervisor/host-1"
		operator   = "grn:mig160/iam/operator/op1"
		held       = "grn:mig160/iam/bot/held"
		kept       = "grn:mig160/iam/bot/kept"
	)
	execSQL(t, p, "UPDATE policy_feed SET enabled = true")
	execSQL(t, p, "INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'mig160', now(), now())", org)
	execSQL(t, p, "INSERT INTO groups (grn, org_grn, name, created_at, updated_at) VALUES ($1, $2, 'eng', now(), now())", team, org)
	execSQL(t, p, "INSERT INTO projects (grn, org_grn, name, created_at, updated_at) VALUES ($1, $2, 'web', now(), now())", project, org)
	execSQL(t, p, "INSERT INTO operators (grn, org_grn, registered_by, created_at, name) VALUES ($1, $2, 'grn:mig160/iam/user/ada', now(), 'op1')", operator, org)
	for _, b := range []struct{ bot, assignee string }{{held, supervisor}, {kept, operator}} {
		execSQL(t, p, `INSERT INTO bots (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at)
			VALUES ($1, $2, 'ready', 'unknown', now(), now())`, b.bot, org)
		execSQL(t, p, "INSERT INTO bot_executions (bot_grn, updated_at) VALUES ($1, now())", b.bot)
		execSQL(t, p, `INSERT INTO bot_assignments (bot_grn, assignee_grn, epoch, created_at, updated_at)
			VALUES ($1, $2, 1, now(), now())`, b.bot, b.assignee)
		execSQL(t, p, "INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)", team, b.bot)
		execSQL(t, p, "INSERT INTO project_members (project_grn, member_grn) VALUES ($1, $2)", project, b.bot)
	}
	for _, tk := range []struct{ hash, digit, bot, assignee string }{
		{"h-held", "0", held, supervisor},
		{"h-kept", "1", kept, operator},
	} {
		execSQL(t, p, `INSERT INTO bot_access_tokens (token_hash, serial, bot_grn, assignee_grn, epoch, issued_at, expires_at)
			VALUES ($1, 't' || repeat($2, 32), $3, $4, 1, now(), now() + interval '1 hour')`, tk.hash, tk.digit, tk.bot, tk.assignee)
	}
	const event = `INSERT INTO audit_credential_events (subject_grn, org_grn, credential, action, outcome, recorded_at)
		VALUES ($1, $2, $3, 'issue', 'issued', now())`
	for _, e := range []struct{ subject, credential string }{
		{supervisor, "supervisor_credential"},
		{supervisor, "supervisor_certificate"},
		{held, "bot_access_token"},
		{operator, "operator_certificate"},
		{kept, "bot_access_token"},
	} {
		execSQL(t, p, event, e.subject, org, e.credential)
	}
	execSQL(t, p, "DELETE FROM policy_outbox")

	require.NoError(t, m.Migrate(160))

	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM bots WHERE grn = $1", held), "the supervisor's bot goes")
	for _, table := range []string{"bot_executions", "bot_assignments", "bot_access_tokens", "group_members", "project_members"} {
		col := "bot_grn"
		if table == "group_members" || table == "project_members" {
			col = "member_grn"
		}
		assert.Zerof(t, countRows(t, p, "SELECT count(*) FROM "+table+" WHERE "+col+" = $1", held), "its %s go", table)
		assert.Equalf(t, 1, countRows(t, p, "SELECT count(*) FROM "+table+" WHERE "+col+" = $1", kept), "the operator's bot keeps its %s", table)
	}
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM bots WHERE grn = $1", kept), "the operator's bot stays")
	assert.Equal(t, 1, countRows(t, p,
		"SELECT count(*) FROM policy_outbox WHERE entity_type = 'Iam::Bot' AND entity_id = $1", held),
		"the feed is told the bot went")
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM audit_credential_events WHERE subject_grn = $1", supervisor),
		"the supervisor's events go")
	assert.Equal(t, 3, countRows(t, p, "SELECT count(*) FROM audit_credential_events WHERE org_grn = $1", org),
		"the operator's and the bots' events stay, the held bot's among them")

	_, err = p.Exec(ctx, `INSERT INTO bot_assignments (bot_grn, assignee_grn, epoch, created_at, updated_at)
		VALUES ($1, $2, 2, now(), now()) ON CONFLICT (bot_grn) DO UPDATE SET assignee_grn = excluded.assignee_grn`, kept, supervisor)
	assert.Error(t, err, "no assignment names a supervisor")
	_, err = p.Exec(ctx, event, supervisor, org, "supervisor_credential")
	assert.Error(t, err, "no supervisor's credential is recorded")

	require.NoError(t, m.Migrate(159), "000160 rolls back")
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM bots WHERE grn = $1", held), "no bot comes back")
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM audit_credential_events WHERE subject_grn = $1", supervisor),
		"no event comes back")
	execSQL(t, p, event, supervisor, org, "supervisor_credential")
	execSQL(t, p, `UPDATE bot_assignments SET assignee_grn = $2 WHERE bot_grn = $1`, kept, supervisor)
}
