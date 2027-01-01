package integration_test

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/connection"
	connectiondb "github.com/garamsh/garam-server/platform/internal/connection/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// connectionTokenRoute is the route a cluster's connector asks for a
// connection's token on (cluster-connection v1alpha1 CTOK).
const connectionTokenRoute = "POST /cluster-connection/v1alpha1/connections/token"

// tokenRecords installs garam-bot-connector in the organization slug,
// which exists, and records two instances of it.
func tokenRecords(t *testing.T, p *pgxpool.Pool, slug string) (grn.GRN, grn.GRN) {
	t.Helper()
	ctx := context.Background()
	s := apppg.New(p)
	g, err := app.AppGRN(grn.RootOwner, connectorSlug)
	require.NoError(t, err)
	connector, err := s.GetApp(ctx, g)
	require.NoError(t, err)
	i, err := app.NewInstallation(orgRootGRN(slug), connector, scopedGRN(slug, "user", "ada"), app.Scope{})
	require.NoError(t, err)
	installed, err := s.CreateInstallation(ctx, i)
	require.NoError(t, err)
	records := instancesOf(t, p, installed, 2)
	return records[0], records[1]
}

// declaredBot names a bot of the organization slug that only a
// declaration holds, as every bot a cluster runs is.
func declaredBot(t *testing.T, slug string) grn.GRN {
	t.Helper()
	return bot.BotGRN(slug, "decl-"+randomHex(t)[:12])
}

// placeBot places the bot b on record by a Bot declaration, live or
// tombstoned.
func placeBot(t *testing.T, p *pgxpool.Pool, record, b grn.GRN, tombstoned bool) {
	t.Helper()
	ctx := context.Background()
	_, err := p.Exec(ctx, `INSERT INTO bot_declaration_ids (id) VALUES ($1)`, b.Identifier)
	require.NoError(t, err)
	_, err = p.Exec(ctx, `INSERT INTO bot_declarations (id, instance_grn, generation, kind, namespace, name, object, last_seq, tombstoned, created_at, updated_at)
		VALUES ($1, $2, 1, 'Bot', 'garam-bots', $1, CASE WHEN $3 THEN NULL ELSE '{}'::jsonb END, 1, $3, now(), now())`,
		b.Identifier, record.String(), tombstoned)
	require.NoError(t, err)
}

// issued is one row of audit_connection_tokens.
type issued struct {
	instance, bot, namespace, name, uid, connection, outcome string
}

func issuedRows(t *testing.T, p *pgxpool.Pool, org grn.GRN) []issued {
	t.Helper()
	rows, err := p.Query(context.Background(), `SELECT instance_grn, bot_grn, sandbox_namespace, sandbox_name,
		sandbox_uid, connection, outcome FROM audit_connection_tokens WHERE org_grn = $1 ORDER BY id`, org.String())
	require.NoError(t, err)
	defer rows.Close()
	var out []issued
	for rows.Next() {
		var r issued
		require.NoError(t, rows.Scan(&r.instance, &r.bot, &r.namespace, &r.name, &r.uid, &r.connection, &r.outcome))
		out = append(out, r)
	}
	require.NoError(t, rows.Err())
	return out
}

// TestConnection_IssuesOnlyForABotPlacedOnTheAskingRecordAndRecordsEachAnswer
// holds garam ADR-0344 and CTOK-3 to CTOK-5 against Postgres and a
// provider: the record a token is asked by must hold a live declaration
// placing the bot, the principal must be that bot's GRN, and the
// connection's allow list must name it. Each refusal is controlled by
// the same request with only the refused part set right, every answer
// is a row naming the record, the bot, the Sandbox and the connection,
// and no row or log line holds a token.
func TestConnection_IssuesOnlyForABotPlacedOnTheAskingRecordAndRecordsEachAnswer(t *testing.T) {
	ctx := context.Background()
	s := newConnectionStack(t)
	allowed, unlisted := declaredBot(t, "connacme"), declaredBot(t, "connacme")
	elsewhere, gone := declaredBot(t, "connacme"), declaredBot(t, "connacme")
	cluster, other := tokenRecords(t, s.pool, "connacme")
	placeBot(t, s.pool, cluster, allowed, false)
	placeBot(t, s.pool, cluster, unlisted, false)
	placeBot(t, s.pool, other, elsewhere, false)
	placeBot(t, s.pool, cluster, gone, true)
	s.connect(t, "tracker", "tracker")
	_, err := s.service.SetAllowList(ctx, s.acme, "tracker",
		connection.AllowList{Bots: []grn.GRN{allowed, elsewhere}}, s.ada)
	require.NoError(t, err, "an allow list names a bot a declaration holds")
	s.give(t, "tracker", allowed, elsewhere)

	connector, err := apppg.New(s.pool).GetApp(ctx, grn.New(grn.RootOwner, app.AppType, connectorSlug))
	require.NoError(t, err)
	assert.Contains(t, connector.MachineOperations, connectionTokenRoute, "the connector's instances reach the route")

	sandbox := connection.Sandbox{Namespace: "garam-workspaces", Name: "ws", UID: "0d6f6a52-2b1c-4c9e-9a51-7f6c1c1d2e3f"}
	ask := func(record, b grn.GRN, principal, name string) connection.Issuance {
		return connection.Issuance{Cluster: record, Bot: b, Connection: name, Principal: principal, Sandbox: sandbox}
	}

	token, err := s.service.Issue(ctx, ask(cluster, allowed, allowed.String(), "tracker"))
	require.NoError(t, err)
	assert.NotEmpty(t, token.AccessToken)
	assert.Equal(t, []string{"api.tracker.example"}, token.Hosts)
	assert.Equal(t, connection.Header{Name: "Authorization", Scheme: "Bearer"}, token.Header)
	assert.True(t, token.ExpiresAt.After(s.now), "the provider's expiry is answered")

	switches := botrecordpg.New(s.pool)
	_, err = switches.SetSwitch(ctx, s.acme, allowed, true)
	require.NoError(t, err)
	_, err = s.service.Issue(ctx, ask(cluster, allowed, allowed.String(), "tracker"))
	assert.ErrorIs(t, err, connection.ErrNotAllowed, "a bot switched off is issued nothing")
	_, err = switches.SetSwitch(ctx, s.acme, allowed, false)
	require.NoError(t, err)
	_, err = s.service.Issue(ctx, ask(cluster, allowed, allowed.String(), "tracker"))
	require.NoError(t, err, "switched on again, it is issued")

	_, err = s.service.Issue(ctx, ask(cluster, elsewhere, elsewhere.String(), "tracker"))
	assert.ErrorIs(t, err, connection.ErrNotAllowed, "a bot placed on another record is not this record's to ask for")
	_, err = s.service.Issue(ctx, ask(other, elsewhere, elsewhere.String(), "tracker"))
	assert.NoError(t, err, "the record it is placed on asks for it")

	_, err = s.service.Issue(ctx, ask(cluster, gone, gone.String(), "tracker"))
	assert.ErrorIs(t, err, connection.ErrNotAllowed, "a tombstoned declaration places nothing")

	_, err = s.service.Issue(ctx, ask(cluster, allowed, unlisted.String(), "tracker"))
	assert.ErrorIs(t, err, connection.ErrNotAllowed, "a principal naming another bot is refused")
	foreign := bot.BotGRN("connglobex", allowed.Identifier)
	_, err = s.service.Issue(ctx, ask(cluster, allowed, foreign.String(), "tracker"))
	assert.ErrorIs(t, err, connection.ErrNotAllowed, "a principal naming another organization's bot is refused")

	_, err = s.service.Issue(ctx, ask(cluster, unlisted, unlisted.String(), "tracker"))
	assert.ErrorIs(t, err, connection.ErrNotAllowed, "a placed bot the allow list leaves out is refused")
	assert.Equal(t, errorx.KindPermissionDenied, errorx.KindOf(err), "refused as PermissionDenied")
	_, err = s.service.Issue(ctx, ask(cluster, allowed, allowed.String(), "absent"))
	assert.ErrorIs(t, err, connection.ErrNotFound)

	s.now = s.now.Add(2 * time.Hour)
	s.provider.down = true
	_, err = s.service.Issue(ctx, ask(cluster, allowed, allowed.String(), "tracker"))
	assert.ErrorIs(t, err, connection.ErrProviderUnavailable)
	s.provider.down, s.provider.refuse = false, true
	_, err = s.service.Issue(ctx, ask(cluster, allowed, allowed.String(), "tracker"))
	assert.ErrorIs(t, err, connection.ErrReconnectNeeded, "a connection its provider will not renew issues nothing")

	row := func(record, b grn.GRN, name, outcome string) issued {
		return issued{record.String(), b.String(), sandbox.Namespace, sandbox.Name, sandbox.UID, name, outcome}
	}
	assert.Equal(t, []issued{
		row(cluster, allowed, "tracker", "issued"),
		row(cluster, allowed, "tracker", "not_allowed"),
		row(cluster, allowed, "tracker", "issued"),
		row(cluster, elsewhere, "tracker", "not_placed"),
		row(other, elsewhere, "tracker", "issued"),
		row(cluster, gone, "tracker", "not_placed"),
		row(cluster, allowed, "tracker", "principal_mismatch"),
		row(cluster, allowed, "tracker", "principal_mismatch"),
		row(cluster, unlisted, "tracker", "not_allowed"),
		row(cluster, allowed, "absent", "not_found"),
		row(cluster, allowed, "tracker", "unavailable"),
		row(cluster, allowed, "tracker", "reconnect_needed"),
	}, issuedRows(t, s.pool, s.acme))

	var held strings.Builder
	rows, err := s.pool.Query(ctx, `SELECT t::text FROM audit_connection_tokens t`)
	require.NoError(t, err)
	for rows.Next() {
		var r string
		require.NoError(t, rows.Scan(&r))
		held.WriteString(r + "\n")
	}
	require.NoError(t, rows.Err())
	require.Contains(t, held.String(), "connacme", "the rows were read")
	require.NotEmpty(t, s.provider.secrets)
	for _, secret := range s.provider.secrets {
		assert.NotContains(t, held.String(), secret, "an issuance row holds a secret in the clear")
		assert.NotContains(t, held.String(), hex.EncodeToString([]byte(secret)), "an issuance row holds a secret in the clear")
		assert.NotContains(t, s.logs.String(), secret, "a log line holds a secret")
	}
}

// TestConnection_ATokenItsProviderNamedNoExpiryForIsHandedOutForMinutes
// holds CTOK-4's expiry: a token whose provider named none is answered
// with one minutes away, so a gateway asks again; the provider's own
// expiry is the control.
func TestConnection_ATokenItsProviderNamedNoExpiryForIsHandedOutForMinutes(t *testing.T) {
	ctx := context.Background()
	s := newConnectionStack(t)
	b := declaredBot(t, "connacme")
	cluster, _ := tokenRecords(t, s.pool, "connacme")
	placeBot(t, s.pool, cluster, b, false)
	ask := func(name string) connection.Issuance {
		return connection.Issuance{Cluster: cluster, Bot: b, Connection: name, Principal: b.String(),
			Sandbox: connection.Sandbox{Namespace: "garam-workspaces", Name: "ws", UID: "uid"}}
	}

	s.connect(t, "expiring", "tracker")
	s.provider.expiresIn = 0
	s.connect(t, "unexpiring", "tracker")
	for _, name := range []string{"expiring", "unexpiring"} {
		_, err := s.service.SetAllowList(ctx, s.acme, name, connection.AllowList{All: true}, s.ada)
		require.NoError(t, err)
	}

	for _, name := range []string{"expiring", "unexpiring"} {
		s.give(t, name, ask(name).Bot)
	}
	expiring, err := s.service.Issue(ctx, ask("expiring"))
	require.NoError(t, err)
	assert.WithinDuration(t, s.now.Add(time.Hour), expiring.ExpiresAt, time.Second, "the provider's expiry")
	unexpiring, err := s.service.Issue(ctx, ask("unexpiring"))
	require.NoError(t, err)
	assert.WithinDuration(t, s.now.Add(5*time.Minute), unexpiring.ExpiresAt, time.Second)
}

// TestConnection_ARecordAskingPastItsBoundIsThrottledAndRecordsNothing
// holds the issuance bound: past IssuesPerCluster in one window a
// record is answered *operator.Exceeded and no row is written for it,
// while another record of the organization still asks.
func TestConnection_ARecordAskingPastItsBoundIsThrottledAndRecordsNothing(t *testing.T) {
	ctx := context.Background()
	s := newConnectionStack(t)
	b := declaredBot(t, "connacme")
	cluster, other := tokenRecords(t, s.pool, "connacme")
	placeBot(t, s.pool, cluster, b, false)
	ask := func(record grn.GRN) connection.Issuance {
		return connection.Issuance{Cluster: record, Bot: b, Connection: "absent", Principal: b.String(),
			Sandbox: connection.Sandbox{Namespace: "garam-workspaces", Name: "ws", UID: "uid"}}
	}
	for range connection.IssuesPerCluster {
		_, err := s.service.Issue(ctx, ask(cluster))
		require.ErrorIs(t, err, connection.ErrNotFound)
	}
	_, err := s.service.Issue(ctx, ask(cluster))
	var exceeded *operator.Exceeded
	assert.True(t, errors.As(err, &exceeded), "past the bound: %v", err)
	assert.Len(t, issuedRows(t, s.pool, s.acme), connection.IssuesPerCluster, "a throttled request writes no row")

	_, err = s.service.Issue(ctx, ask(other))
	assert.ErrorIs(t, err, connection.ErrNotAllowed, "another record is counted apart")
}

// TestConnection_ARecordThatIsGoneIsRefusedAsAnUnknownClient holds that
// a record deleted after its token was read is refused as
// operator.ErrClientInvalid and recorded nowhere, and a record that
// stands is the control.
func TestConnection_ARecordThatIsGoneIsRefusedAsAnUnknownClient(t *testing.T) {
	ctx := context.Background()
	s := newConnectionStack(t)
	b := declaredBot(t, "connacme")
	cluster, gone := tokenRecords(t, s.pool, "connacme")
	ask := func(record grn.GRN) connection.Issuance {
		return connection.Issuance{Cluster: record, Bot: b, Connection: "tracker", Principal: b.String(),
			Sandbox: connection.Sandbox{Namespace: "garam-workspaces", Name: "ws", UID: "uid"}}
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM instances WHERE grn = $1`, gone.String())
	require.NoError(t, err)

	_, err = s.service.Issue(ctx, ask(gone))
	assert.ErrorIs(t, err, operator.ErrClientInvalid)
	assert.Empty(t, issuedRows(t, s.pool, s.acme))
	_, err = s.service.Issue(ctx, ask(cluster))
	assert.ErrorIs(t, err, connection.ErrNotAllowed, "a record that stands is answered and recorded")
	assert.Len(t, issuedRows(t, s.pool, s.acme), 1)
}

// TestConnection_AnAllowListNamesABotARecordOrALiveDeclarationHolds
// holds which bots an allow list takes: one a bots row holds and one a
// live Bot declaration on one of the organization's records holds, and
// none that a tombstoned declaration, no declaration or another
// organization's record holds. A bot whose declaration is tombstoned
// after it was named is listed no more, and is issued nothing.
func TestConnection_AnAllowListNamesABotARecordOrALiveDeclarationHolds(t *testing.T) {
	ctx := context.Background()
	s := newConnectionStack(t)
	recorded := seedBot(t, botpg.NewExecutionStore(s.pool), s.acme)
	declared, tombstoned, undeclared := declaredBot(t, "connacme"), declaredBot(t, "connacme"), declaredBot(t, "connacme")
	cluster, _ := tokenRecords(t, s.pool, "connacme")
	createOrgs(t, s.pool, "conninitech")
	foreignRecord, _ := tokenRecords(t, s.pool, "conninitech")
	onForeignRecord := declaredBot(t, "connacme")
	placeBot(t, s.pool, cluster, declared, false)
	placeBot(t, s.pool, cluster, tombstoned, true)
	placeBot(t, s.pool, foreignRecord, onForeignRecord, false)
	s.connect(t, "tracker", "tracker")

	for name, b := range map[string]grn.GRN{
		"a tombstoned declaration":      tombstoned,
		"no declaration":                undeclared,
		"another organization's record": onForeignRecord,
	} {
		_, err := s.service.SetAllowList(ctx, s.acme, "tracker", connection.AllowList{Bots: []grn.GRN{declared, b}}, s.ada)
		assert.ErrorIs(t, err, connection.ErrAllowList, name)
	}
	rec, err := s.service.SetAllowList(ctx, s.acme, "tracker", connection.AllowList{Bots: []grn.GRN{recorded, declared}}, s.ada)
	require.NoError(t, err, "a bot record and a declared bot are both taken")
	assert.ElementsMatch(t, []grn.GRN{recorded, declared}, rec.AllowList.Bots)

	ask := connection.Issuance{Cluster: cluster, Bot: declared, Connection: "tracker", Principal: declared.String(),
		Sandbox: connection.Sandbox{Namespace: "garam-workspaces", Name: "ws", UID: "uid"}}
	s.give(t, "tracker", declared)
	_, err = s.service.Issue(ctx, ask)
	require.NoError(t, err, "the named declared bot is issued")

	_, err = s.pool.Exec(ctx, `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = $1`, declared.Identifier)
	require.NoError(t, err)
	listed, err := s.service.List(ctx, s.acme)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, []grn.GRN{recorded}, listed[0].AllowList.Bots, "a bot whose declaration is gone is listed no more")
}

// TestConnection_ARegisteredBotsPCIsIssuedForTheBotTheAllowListNames
// holds garam ADR-0346 decisions 4 and 6 against Postgres and a
// provider: an allow list may name an active registered bot, its PC is
// issued for it with no record or Sandbox, a registration that ended is
// listed no more and refused, and each answer is a row naming the bot
// and the connection alone, holding no secret.
func TestConnection_ARegisteredBotsPCIsIssuedForTheBotTheAllowListNames(t *testing.T) {
	ctx := context.Background()
	s := newConnectionStack(t)
	owner := grnOf("user", "connpc-owner")
	require.NoError(t, userpg.New(s.pool).Create(ctx, user.New(owner, "Ada")))
	require.NoError(t, orgpg.New(s.pool).AddMember(ctx, org.NewMembership(s.acme, owner, org.RoleMember)))
	regs := registrationpg.New(s.pool, keySpace(t, s.pool))
	register := func() grn.GRN {
		b, err := regs.Request(ctx, s.acme, owner, offer)
		require.NoError(t, err)
		_, err = regs.Approve(ctx, b.GRN, b.SoulVersion)
		require.NoError(t, err)
		return b.GRN
	}
	registered, unlisted := register(), register()
	s.connect(t, "tracker", "tracker")
	_, err := s.service.SetAllowList(ctx, s.acme, "tracker", connection.AllowList{Bots: []grn.GRN{registered}}, s.ada)
	require.NoError(t, err, "an allow list names an active registered bot")
	s.give(t, "tracker", registered)

	token, err := s.service.IssueRegistered(ctx, s.acme, registered, "tracker")
	require.NoError(t, err)
	assert.NotEmpty(t, token.AccessToken)
	assert.Equal(t, []string{"api.tracker.example"}, token.Hosts)
	_, err = s.service.IssueRegistered(ctx, s.acme, unlisted, "tracker")
	assert.ErrorIs(t, err, connection.ErrNotAllowed, "a registered bot the allow list leaves out is refused")
	_, err = s.service.IssueRegistered(ctx, s.acme, registered, "absent")
	assert.ErrorIs(t, err, connection.ErrNotFound)

	require.NoError(t, regs.End(ctx, registered))
	_, err = s.service.IssueRegistered(ctx, s.acme, registered, "tracker")
	assert.ErrorIs(t, err, connection.ErrNotAllowed, "an ended registration is listed no more")
	_, err = s.service.SetAllowList(ctx, s.acme, "tracker", connection.AllowList{Bots: []grn.GRN{registered}}, s.ada)
	assert.ErrorIs(t, err, connection.ErrAllowList, "an ended registration is not named again")

	rows, err := s.pool.Query(ctx, `SELECT t::text, bot_grn, connection, outcome,
		instance_grn IS NULL AND sandbox_namespace IS NULL AND sandbox_name IS NULL AND sandbox_uid IS NULL
		FROM audit_connection_tokens t WHERE org_grn = $1 ORDER BY id`, s.acme.String())
	require.NoError(t, err)
	type row struct {
		bot, connection, outcome string
		placeless                bool
	}
	var got []row
	var held strings.Builder
	for rows.Next() {
		var text string
		var r row
		require.NoError(t, rows.Scan(&text, &r.bot, &r.connection, &r.outcome, &r.placeless))
		held.WriteString(text + "\n")
		got = append(got, r)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []row{
		{registered.String(), "tracker", "issued", true},
		{unlisted.String(), "tracker", "not_allowed", true},
		{registered.String(), "absent", "not_found", true},
		{registered.String(), "tracker", "not_allowed", true},
	}, got)
	require.NotEmpty(t, s.provider.secrets)
	for _, secret := range s.provider.secrets {
		assert.NotContains(t, held.String(), secret, "an issuance row holds a secret in the clear")
		assert.NotContains(t, s.logs.String(), secret, "a log line holds a secret")
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO audit_connection_tokens (org_grn, instance_grn, bot_grn, connection, outcome)
		VALUES ($1, 'grn:root/app/x', $2, 'tracker', 'issued')`, s.acme.String(), registered.String())
	assert.Error(t, err, "a record without its Sandbox is refused")
}

// TestConnection_ABotsRowHoldsTheBotForItsOwnOrganizationOnly holds the
// store's own question, which the service's check of the GRN's
// organization does not stand behind: asked for an organization, a bots
// row of another organization is no hold.
func TestConnection_ABotsRowHoldsTheBotForItsOwnOrganizationOnly(t *testing.T) {
	ctx := context.Background()
	s := newConnectionStack(t)
	bots := botpg.NewExecutionStore(s.pool)
	own, foreign := seedBot(t, bots, s.acme), seedBot(t, bots, s.globex)
	queries := connectiondb.New(s.pool)

	for who, want := range map[grn.GRN]bool{own: true, foreign: false} {
		held, err := queries.OrgHoldsBot(ctx, connectiondb.OrgHoldsBotParams{BotGrn: who.String(), OrgGrn: s.acme.String()})
		require.NoError(t, err)
		assert.Equal(t, want, held, "%s for %s", who, s.acme)
	}
}
