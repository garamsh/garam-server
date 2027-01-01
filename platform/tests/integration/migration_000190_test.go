package integration_test

import (
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgevent"
	orgeventpg "github.com/garamsh/garam-server/platform/internal/orgevent/postgres"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	connection "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam/lib/grn"
)

// TestMigration000190_AnIdentifierIsOneBots holds what the upgrade does
// to the bots there are: each identifier becomes one bot's, a row under
// another's is kept as it is, told of and answers as no bot, what a
// deleted bot left keeps its identifier, and every other bot goes on.
func TestMigration000190_AnIdentifierIsOneBots(t *testing.T) {
	const (
		registered = "reg-aaaaaaaaaaaaaaaa"
		gone       = "reg-bbbbbbbbbbbbbbbb"
		drawn      = "reg-cccccccccccccccc"
	)
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000190")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(189))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	org, ada, place := grn.Org("mig190"), grn.New("root", "user", "local-ada"), grn.New("mig190", "instance", "i1")
	botOf := func(id string) grn.GRN { return bot.BotGRN("mig190", id) }
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'mig190', now(), now())`, org.String())
	execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, 'Ada', now(), now())`, ada.String())
	execSQL(t, p, `INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ($1, $2, 'member', now())`, org.String(), ada.String())
	execSQL(t, p, `INSERT INTO installations (grn, org_grn, app_grn, scope, created_by, created_at)
		SELECT 'grn:mig190/iam/installation/' || slug, $1, grn, 'organization', $2, now() FROM apps WHERE slug = 'garam-bot-connector'`, org.String(), ada.String())
	execSQL(t, p, `INSERT INTO instances (grn, org_grn, installation_grn, created_by, created_at, name, kind)
		VALUES ($1, $2, 'grn:mig190/iam/installation/garam-bot-connector', $3, now(), 'i1', '')`, place.String(), org.String(), ada.String())
	execSQL(t, p, `INSERT INTO instance_keys (instance_grn, kid, public_jwk, created_at) VALUES ($1, 'k', '{}', now())`, place.String())
	execSQL(t, p, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version)
		VALUES ($1, $2, $3, 'Mine', 'active', 'on_this_pc', 'Reads.', 1)`, botOf(registered).String(), org.String(), ada.String())
	execSQL(t, p, `INSERT INTO registered_bot_mail (bot_grn, direction, body, person_grn) VALUES ($1, 'in', 'hello', $2)`,
		botOf(registered).String(), ada.String())
	execSQL(t, p, `INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, to_group, body) VALUES ($1, $2, $3, false, 'hi')`,
		org.String(), ada.String(), botOf(gone).String())
	execSQL(t, p, `INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, to_group, body) VALUES ($1, $2, $3, false, 'hi')`,
		org.String(), ada.String(), botOf("decl-gone").String())
	execSQL(t, p, `INSERT INTO bots (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at)
		VALUES ($1, $2, 'pending', 'unknown', now(), now())`, botOf("mira").String(), org.String())
	execSQL(t, p, `INSERT INTO bot_declaration_ids (id) VALUES ('decl-gone')`)
	for seq, id := range []string{registered, drawn, "decl-live", "reg-office"} {
		execSQL(t, p, `INSERT INTO bot_declaration_ids (id) VALUES ($1)`, id)
		execSQL(t, p, `INSERT INTO bot_declarations (id, instance_grn, generation, kind, namespace, name, object, last_seq, tombstoned, created_at, updated_at)
			VALUES ($1, $2, 1, 'Bot', 'team-a', $1, '{}'::jsonb, $3, false, now(), now())`, id, place.String(), seq+1)
		execSQL(t, p, `INSERT INTO bot_tokens (token_hash, instance_grn, key_id, declaration_id, scope, jkt, issued_at, expires_at)
			SELECT $1, $2, id, $1, '{}', 'jkt', now(), now() + interval '1 hour' FROM instance_keys`, id, place.String())
	}
	execSQL(t, p, `INSERT INTO bot_declaration_heads (instance_grn, head) VALUES ($1, 4)`, place.String())
	at := time.Now().UTC().Truncate(time.Minute)
	limitOf := func(id string) connection.UsageEvent {
		e := modelEvent("limit-"+id, id, at, 0)
		e.Type, e.Data.Limit = connection.UsageTypeLLMLimit, connection.LimitRequestsPerMinute
		return e
	}
	for _, id := range []string{registered, "decl-live"} {
		execSQL(t, p, `INSERT INTO bot_model_usage (instance_grn, source, event_id, org_grn, bot_id, period, at, route, model,
				requests, input_tokens, output_tokens, refused, limit_kind, received_at)
			VALUES ($1, '/sluice/node-a', 'before-' || $3, $2, $3, date_trunc('month', $4::timestamptz AT TIME ZONE 'UTC')::date, $4,
				'anthropic', 'claude-sonnet', 1, 1, 1, 0, 'requestsPerMinute', $4)`, place.String(), org.String(), id, at)
	}

	require.NoError(t, m.Migrate(190))

	kinds := map[string]string{}
	rows, err := p.Query(ctx, `SELECT grn_id(grn), kind FROM bot_identifiers`)
	require.NoError(t, err)
	for rows.Next() {
		var id, kind string
		require.NoError(t, rows.Scan(&id, &kind))
		kinds[id] = kind
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, map[string]string{registered: "registered", gone: "registered", drawn: "registered", "mira": "recorded",
		"decl-live": "declared", "decl-gone": "declared", "reg-office": "declared"}, kinds)
	assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM bot_identifier_conflicts
		WHERE claimed_as = 'declared' AND instance_grn = $1 AND grn_id(grn) = ANY($2)`, place.String(), []string{registered, drawn}))
	assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM bot_identifier_conflicts`))

	// The stores below read the schema of now.
	require.NoError(t, m.Up())

	s, regs := botpg.New(p, plainKeySpace(t, p)), registrationpg.New(p, plainKeySpace(t, p))
	signing, _ := newKey(t)
	issuer, err := identity.NewIssuer(issuerURL, signing, nil, time.Now,
		identity.WithBotOwners(regs, orgpg.New(p), postgres.New(p)), identity.WithPlacedBots(s), identity.WithRuns(botrunpg.New(p)))
	require.NoError(t, err)
	for _, id := range []string{registered, drawn} {
		_, err = s.BotPlace(ctx, botOf(id))
		assert.ErrorIs(t, err, bot.ErrBotNotFound, id)
		_, err = s.ResolveBotToken(ctx, id)
		assert.ErrorIs(t, err, bot.ErrBotTokenInvalid, id)
		_, err = issuer.DeclaredOwner(ctx, place, botOf(id))
		assert.ErrorIs(t, err, identity.ErrNotDelegable, id)
		_, _, err = s.Declare(ctx, place, id, object(t, id))
		assert.ErrorIs(t, err, bot.ErrDeclarationTaken, id)
	}
	owner, err := issuer.RegisteredOwner(ctx, botOf(registered))
	require.NoError(t, err)
	assert.Equal(t, ada, owner)
	for _, id := range []string{"decl-live", "reg-office"} {
		_, err = s.ResolveBotToken(ctx, id)
		assert.NoError(t, err, id)
		owner, err = issuer.DeclaredOwner(ctx, place, botOf(id))
		require.NoError(t, err, id)
		assert.Equal(t, org, owner, id)
		_, created, err := s.Declare(ctx, place, id, object(t, id))
		require.NoError(t, err, "a bot declared before goes on: %s", id)
		assert.False(t, created)
	}
	listed, err := chatpg.New(p, plainKeySpace(t, p)).Bots(ctx, org)
	require.NoError(t, err)
	assert.Len(t, listed, 2)
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_parties WHERE grn = $1`, botOf(registered).String()))

	require.NoError(t, s.KeepUsage(ctx, place, []connection.UsageEvent{limitOf(registered), limitOf("decl-live")}))
	month, err := s.ModelUsage(ctx, org)
	require.NoError(t, err)
	require.Len(t, month.Models, 1, "usage is the declared bot's alone")
	assert.Equal(t, botOf("decl-live"), month.Models[0].Bot)
	assert.EqualValues(t, 2, month.Models[0].Limits)
	events, err := orgeventpg.New(p, plainKeySpace(t, p)).Events(ctx, org, listfilter.Filter{})
	require.NoError(t, err)
	var limits []grn.GRN
	for _, e := range events {
		if e.Kind == orgevent.BotModelLimit {
			limits = append(limits, e.Who)
		}
	}
	assert.Equal(t, []grn.GRN{botOf("decl-live"), botOf("decl-live")}, limits)
	assert.Positive(t, startFeed(t, p), "the feed starts over two rows of one identifier")

	_, err = s.Tombstone(ctx, place, registered)
	require.NoError(t, err, "a row under another bot's identifier can be deleted")
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM registered_bot_mail`), "and takes nothing of that bot's")
	_, err = p.Exec(ctx, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version)
		VALUES ($1, $2, $3, 'Bot', 'active', 'on_this_pc', 'Reads.', 1)`, botOf(gone).String(), org.String(), ada.String())
	assert.ErrorContains(t, err, "bot_identifiers_pkey", "what a deleted bot left is no later bot's")

	require.NoError(t, m.Migrate(189))
	require.NoError(t, m.Migrate(190), "and up again")
}
