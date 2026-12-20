package integration_test

import (
	"context"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration000166_MarksEveryBotsLinksOfAFeedThatIsOn applies 000166
// (ADR-0351) over an organization holding a bot of its own, a live and
// a tombstoned declared bot, a declared secret, and an active, a
// requested and an ended registration. A feed that is on is marked with
// the links of every bot that is one, and with the entity of each
// registration that is not active; a feed that is off is marked with
// nothing. The way down takes the mark kind and its state function away.
func TestMigration000166_MarksEveryBotsLinksOfAFeedThatIsOn(t *testing.T) {
	for _, on := range []bool{true, false} {
		name := "a feed that is off"
		if on {
			name = "a feed that is on"
		}
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			schema := "migrate_000166_off"
			if on {
				schema = "migrate_000166_on"
			}
			databaseURL := isolatedSchema(t, pool(t), schema)
			m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
			require.NoError(t, err)
			t.Cleanup(func() { _, _ = m.Close() })
			require.NoError(t, m.Migrate(165))
			p, err := pgxpool.New(ctx, databaseURL)
			require.NoError(t, err)
			t.Cleanup(p.Close)

			seedMigration000166(t, p)
			if on {
				execSQL(t, p, `UPDATE policy_feed SET enabled = true`)
			}
			// The marks the seed raised are the earlier migrations'; what
			// is left after 000166 is what it marked.
			execSQL(t, p, `DELETE FROM policy_outbox`)

			require.NoError(t, m.Migrate(166))

			var want []string
			if on {
				want = []string{
					"Iam::Bot " + mig166Asked,
					"Iam::Bot " + mig166Ended,
					"Iam::BotLink " + mig166House,
					"Iam::BotLink " + mig166Live,
					"Iam::BotLink " + mig166Active,
					"Iam::BotLink " + mig166Asked,
					"Iam::BotLink " + mig166Ended,
				}
			}
			assert.Equal(t, want, markKeysOrNil(outboxMarks(t, p)),
				"the tombstoned declaration and the secret are no bots to mark")

			// What a delivery reads for each: only a live bot holds the
			// worker link, and only a registration names an owner.
			for bot, state := range map[string]botLinkRow{
				mig166House:  {Worker: true},
				mig166Live:   {Worker: true},
				mig166Gone:   {},
				mig166Active: {Worker: true, Owner: mig166Ada},
				mig166Asked:  {Owner: mig166Ada},
				mig166Ended:  {Owner: mig166Ada},
			} {
				assert.Equal(t, state, readBotLinkRow(ctx, t, p, bot), bot)
			}

			require.NoError(t, m.Migrate(165), "000166 rolls back")
			assert.Zero(t, countRows(t, p, `SELECT count(*) FROM policy_outbox WHERE entity_type = 'Iam::BotLink'`))
			assert.Zero(t, countRows(t, p, `SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
				WHERE p.proname = 'policy_bot_link_state' AND n.nspname = current_schema()`),
				"the state function goes")
			_, err = p.Exec(ctx, `INSERT INTO policy_outbox (entity_type, entity_id) VALUES ('Iam::BotLink', $1)`, mig166House)
			assert.Error(t, err, "and the outbox refuses the mark kind again")
		})
	}
}

const (
	mig166Org    = "grn:root/iam/org/mig166"
	mig166Ada    = "grn:mig166/iam/user/ada"
	mig166House  = "grn:mig166/iam/bot/house"
	mig166Live   = "grn:mig166/iam/bot/mig166-live"
	mig166Gone   = "grn:mig166/iam/bot/mig166-gone"
	mig166Active = "grn:mig166/iam/bot/reg-active"
	mig166Asked  = "grn:mig166/iam/bot/reg-asked"
	mig166Ended  = "grn:mig166/iam/bot/reg-ended"
)

func seedMigration000166(t *testing.T, p *pgxpool.Pool) {
	t.Helper()
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'mig166', now(), now())`, mig166Org)
	execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, 'ada', now(), now())`, mig166Ada)
	execSQL(t, p, `INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ($1, $2, 'member', now())`, mig166Org, mig166Ada)
	execSQL(t, p, `INSERT INTO bots (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at)
		VALUES ($1, $2, 'ready', 'unknown', now(), now())`, mig166House, mig166Org)

	installation, instance := "grn:mig166/iam/installation/codehub", "grn:mig166/iam/instance/i1"
	execSQL(t, p, `INSERT INTO installations (grn, org_grn, app_grn, scope, created_by, created_at)
		VALUES ($1, $2, 'grn:root/iam/app/codehub', 'organization', $3, now())`, installation, mig166Org, mig166Ada)
	execSQL(t, p, `INSERT INTO instances (grn, org_grn, installation_grn, created_by, created_at, name, kind)
		VALUES ($1, $2, $3, $4, now(), 'i1', '')`, instance, mig166Org, installation, mig166Ada)
	declare := func(id, kind string, tombstoned bool) {
		execSQL(t, p, `INSERT INTO bot_declaration_ids (id) VALUES ($1)`, id)
		execSQL(t, p, `INSERT INTO bot_declarations (id, instance_grn, generation, kind, namespace, name, object, last_seq, tombstoned, created_at, updated_at)
			VALUES ($1, $2, 1, $3, 'default', $1, CASE WHEN $4 THEN NULL ELSE '{}'::jsonb END, 1, $4, now(), now())`,
			id, instance, kind, tombstoned)
	}
	declare("mig166-live", "Bot", false)
	declare("mig166-gone", "Bot", true)
	declare("mig166-secret", "Secret", false)

	for g, state := range map[string]string{mig166Active: "active", mig166Asked: "requested", mig166Ended: "ended"} {
		execSQL(t, p, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version, ended_at)
			VALUES ($1, $2, $3, 'Bot', $4, 'on_this_pc', 'Reads.', 1, CASE WHEN $4 = 'ended' THEN now() END)`,
			g, mig166Org, mig166Ada, state)
	}
}

// botLinkRow is one answer of policy_bot_link_state: whether the bot
// holds the worker link, and the owner its owner link names, if any.
type botLinkRow struct {
	Worker bool
	Owner  string
}

func readBotLinkRow(ctx context.Context, t *testing.T, p *pgxpool.Pool, bot string) botLinkRow {
	t.Helper()
	var row botLinkRow
	var owner *string
	require.NoError(t, p.QueryRow(ctx, `SELECT worker, owner FROM policy_bot_link_state($1)`, bot).Scan(&row.Worker, &owner))
	if owner != nil {
		row.Owner = *owner
	}
	return row
}

// markKeysOrNil is markKeys with an empty outbox read as nil, the
// expectation of a feed that marked nothing.
func markKeysOrNil(marks map[string]int64) []string {
	if len(marks) == 0 {
		return nil
	}
	return markKeys(marks)
}
