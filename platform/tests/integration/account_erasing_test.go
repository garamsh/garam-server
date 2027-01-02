package integration_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/account"
	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// listedColumns reads one of the lists of account_columns_test.go.
func listedColumns(list string) map[string][]string {
	columns := map[string][]string{}
	table := ""
	for _, word := range strings.Fields(list) {
		if name, ok := strings.CutSuffix(word, ":"); ok {
			table = name
			continue
		}
		columns[table] = append(columns[table], word)
	}
	return columns
}

// TestAccountErasing_AnswersForEveryColumn holds every field that can name
// a person, one inside a JSON value included, to one of the three lists.
func TestAccountErasing_AnswersForEveryColumn(t *testing.T) {
	listed := map[string]int{}
	for _, list := range []string{columnsErased, columnsKept, columnsOfNobody} {
		for table, columns := range listedColumns(list) {
			for _, column := range columns {
				listed[table+"."+column]++
			}
		}
	}
	for column, times := range listed {
		assert.Equal(t, 1, times, "%s is in %d lists", column, times)
	}
	rows, err := pool(t).Query(t.Context(), `
		SELECT c.table_name || '.' || c.column_name
		FROM information_schema.columns c JOIN pg_tables p ON p.schemaname = c.table_schema AND p.tablename = c.table_name
		WHERE c.table_schema = 'public' AND (c.data_type IN ('text', 'character varying', 'jsonb', 'json', 'bytea')
			OR c.udt_name IN ('_text', '_varchar', '_jsonb', '_bytea'))`)
	require.NoError(t, err)
	stored, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	for _, column := range stored {
		assert.Contains(t, listed, column, "say in account_columns_test.go what erasing an account does with it")
	}
	for column := range listed {
		assert.Contains(t, stored, column, "the column is gone")
	}
}

// erasingWorld is an organization ada and bob are members of and ina owns.
type erasingWorld struct {
	p             *pgxpool.Pool
	orgs          *orgpg.Store
	accounts      *accountpg.Store
	acme          grn.GRN
	ina, ada, bob grn.GRN
}

func newErasingWorld(t *testing.T) erasingWorld {
	t.Helper()
	ctx := context.Background()
	p := pool(t)
	w := erasingWorld{p: p, orgs: orgsOn(p), accounts: accountsOn(p), acme: grn.Org("acme"),
		ina: grnOf("user", "ina"), ada: grnOf("user", "ada"), bob: grnOf("user", "bob")}
	for _, who := range []grn.GRN{w.ina, w.ada, w.bob} {
		require.NoError(t, userpg.New(p).Create(ctx, user.New(who, "The name of "+who.Identifier)))
	}
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(w.acme, "Acme"), org.NewMembership(w.acme, w.ina, org.RoleOwner)))
	for _, who := range []grn.GRN{w.ada, w.bob} {
		require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.acme, who, org.RoleMember)))
	}
	return w
}

// ask asks for the deletion of who's account and lets the seven days pass.
func (w erasingWorld) ask(t *testing.T, who grn.GRN) {
	t.Helper()
	_, _, err := w.accounts.Request(context.Background(), who)
	require.NoError(t, err)
	w.pass(t, who)
}

// pass moves the request and its date back seven days.
func (w erasingWorld) pass(t *testing.T, who grn.GRN) {
	t.Helper()
	execSQL(t, w.p, `UPDATE users SET deletion_requested_at = deletion_requested_at - interval '7 days',
		deletion_due_at = deletion_due_at - interval '7 days' WHERE grn = $1`, who.String())
}

// seededWith are the values the checks of the schema ask for beside a
// person in one column, by table and that column, or by table alone. A
// column that is one of a set of words is given the first, and any other
// that needs a value one of its type. UUID is one drawn for the row.
var seededWith = map[string]map[string]string{
	"audit_credential_events":     {"credential": "'bot_delegation'", "outcome": "'issued'", "subject_grn": "'grn:acme/iam/bot/helper'"},
	"audit_send_events":           {"decision": "'refused'"},
	"bot_automations":             {"every": "'hours'", "interval_n": "1", "switched_on": "false", "words": sealedAtOne, "key_version": "1"},
	"bot_waits":                   {"words": sealedAtOne, "key_version": "1"},
	"bot_chat_cards":              {"sealed": sealedAtOne, "key_version": "1"},
	"bot_chat_contexts":           {"bot_grn": "'grn:acme/iam/bot/UUID'"},
	"bot_chat_turns":              {"message_id": "gen_random_uuid()"},
	"connection_bots":             {"bot_grn": "'grn:acme/iam/bot/UUID'"},
	"connection_calls":            {"bot_grn": "'grn:acme/iam/bot/UUID'"},
	"bot_seats":                   {"grn": "'grn:acme/iam/seat/' || gen_random_uuid()"},
	"cowork_blobs":                {"file_key": sealedAtOne, "key_version": "1"},
	"cowork_comments":             {"node_id": "gen_random_uuid()"},
	"cowork_draft_keys":           {"draft_key": sealedAtOne, "key_version": "1"},
	"cowork_comments.resolved_by": {"id": "'UUID'", "thread_id": "'UUID'", "resolved_at": "now()"},
	"cowork_notices":              {"kind": "'mentioned'", "node_id": "gen_random_uuid()", "bot_grn": "NULL"},
	"cowork_notices.by_grn":       {"user_grn": "'somebody'"},
	"cowork_publications":         {"token": "gen_random_uuid()"},
	"cowork_shares":               {"copy_id": "gen_random_uuid()"},
	"cowork_space_keys":           {"org_grn": "NULL"},
	"email_sends":                 {"content_sealed": sealedAtOne, "key_version": "1"},
	"email_org_states":            {"digest_key_sealed": sealedAtOne, "key_version": "1"},
	"device_authorizations":       {"decision": "'approved'", "decided_at": "now()"},
	"installations":               {"grn": "'grn:acme/iam/installation/UUID'", "app_grn": "'grn:root/iam/app/UUID'", "scope": "'organization'"},
	"inbox_rows":                  {"kind": "'company'", "of_type": "'company'", "company": "'export_asked'", "of_id": "gen_random_uuid()"},
	"instances":                   {"grn": "'grn:acme/iam/instance/' || gen_random_uuid()", "installation_grn": "'grn:acme/iam/installation/x'"},
	"messages":                    {"body": "'x'"},
	"operation_authorities":       {"operation": "'iam:bot.create'", "body_sha256": "repeat('0', 64)"},
	"operator_delegations":        {"operator_grn": "'grn:acme/iam/operator/UUID'", "operations": "ARRAY['iam:bot.create']"},
	"operator_keys":               {"algorithm": "'RS256'"},
	"operators":                   {"grn": "'grn:acme/iam/operator/' || gen_random_uuid()"},
	"org_changes":                 {"event": "'member_added'"},
	"org_deletions":               {"org_grn": "gen_random_uuid()"},
	"org_marks":                   {"settled_at": "now()"},
	"org_services":                {"org_grn": "'grn:UUID'", "name": "'cowork'"},
	"personal_bots":               {"grn": "'grn:root/iam/bot/' || gen_random_uuid()"},
	"preview_sessions":            {"sandbox": "repeat('0', 32)"},
	"registered_bots":             {"grn": "'grn:root/iam/bot/' || gen_random_uuid()", "isolation": "'isolated'", "soul": "'x'", "soul_version": "1"},
	"service_erasures":            {"service": "'cowork'"},
	"direct_messages":             {"body_sealed": sealedAtOne, "key_version": "1", "sender_grn": "'grn:root/iam/user/' || gen_random_uuid()", "recipient_grn": "'grn:root/iam/user/' || gen_random_uuid()"},
	"remote_approvals":            {"approval_id": bytesOf16},
	"remote_asks":                 {"target": "'x'"},
	"remote_claims":               {"device_id": bytesOf32},
	"remote_devices":              {"device_id": bytesOf32, "identity_key": bytesOf65, "approval_key": bytesOf65},
	"remote_envelopes":            {"recipient_id": bytesOf32, "sender_id": bytesOf32, "signature": bytesOf64, "ends_at": "now()"},
	"remote_kept_numbers":         {"recipient_id": bytesOf32, "sender_id": bytesOf32},
	"remote_key_documents":        {"device_id": bytesOf32, "signature": bytesOf64},
	"remote_leavings":             {"device_id": bytesOf32, "signature": bytesOf64},
	"remote_push_tokens":          {"device_id": bytesOf32},
	"remote_reader_tokens":        {"device_id": bytesOf32},
	"remote_list_entries":         {"signature": bytesOf64},
	"remote_streams":              {"device_id": bytesOf32},
	"slack_answers":               {"said": sealedAtOne, "key_version": "1"},
	"slack_words":                 {"said": sealedAtOne, "key_version": "1"},
	"store_files":                 {"data": "'x'", "size": "1", "order_id": "gen_random_uuid()"},
	// One with no maker left either goes with the account.
	"store_orders":          {"maker_org_grn": "'grn:root/iam/org/acme'"},
	"task_answers":          {"said": sealedAtOne, "key_version": "1"},
	"task_changes":          {"parts": "ARRAY['made']"},
	"tasks.confirmed_by":    {"confirmed_version": "1", "head": sealedAtOne, "text": sealedAtOne, "key_version": "1"},
	"task_comments":         {"said": sealedAtOne, "key_version": "1"},
	"task_errand_answers":   {"said": sealedAtOne, "key_version": "1"},
	"task_errand_questions": {"said": sealedAtOne, "key_version": "1"},
	"task_people":           {"reader": "true"},
	"staff_grants":          {"made_in": "pg_current_xact_id()", "reason": sealedAtOne, "key_version": "1", "started_at": "now()", "ends_at": "now() + interval '24 hours'", "ended_at": "now()"},
	"task_moves":            {"said": sealedAtOne, "key_version": "1"},
	"task_questions":        {"said": sealedAtOne, "key_version": "1"},
	"team_mail":             {"direction": "'in'", "received": "'team'", "writer_grn": "'somebody'", "held_at": "NULL"},
	"team_mail.holder_grn":  {"held_at": "now()"},
	"team_mail.for_grn":     {"direction": "'out'", "received": "NULL", "in_reply_to": "gen_random_uuid()"},
	"user_photos":           {"id": "replace(gen_random_uuid()::text, '-', '')", "photo_key": sealedAtOne, "key_version": "1", "size": "1"},

	// What org_export_kinds_test.go seeds beside those.
	"apps":                            {"grn": "'grn:acme/iam/app/UUID'", "slug": "'UUID'", "delivery": "'pull'"},
	"bot_access_tokens":               {"audience_grn": "'grn:acme/iam/operator/x'", "serial": "'t' || repeat('0', 32)", "assignee_grn": "'grn:acme/iam/operator/x'"},
	"bot_activations":                 {"generation": "repeat('0', 32)", "audience_grn": "'grn:acme/iam/operator/x'"},
	"bot_assignments":                 {"bot_grn": "'grn:acme/iam/bot/UUID'", "assignee_grn": "'grn:acme/iam/operator/x'"},
	"bot_declaration_changes":         {"object": "'{}'"},
	"bot_enrollment_approvals":        {"placement": "'managed'"},
	"bot_model_usage":                 {"period": "date_trunc('month', now())"},
	"bot_seat_mail.seat_grn":          {"from_bot_grn": "'grn:acme/iam/bot/x'"},
	"bot_seat_task_left":              {"again": "true"},
	"bot_tokens":                      {"expires_at": "now() + interval '1 hour'"},
	"bot_usage_notices":               {"bot_id": "'x'", "period": "now()"},
	"machine_authentication_evidence": {"caller_grn": "'grn:acme/iam/bot/UUID'"},
	"org_exports":                     {"state": "'canceled'", "ended_at": "now()"},
}

// Bytes of the lengths the checks of the remote devices' tables ask for.
// The device is one and the same, so that the rows of a person hang from
// each other as they do where the foreign keys hold.
const (
	bytesOf16 = `decode(repeat('01', 16), 'hex')`
	bytesOf32 = `decode(repeat('01', 32), 'hex')`
	bytesOf64 = `decode(repeat('01', 64), 'hex')`
	bytesOf65 = `decode(repeat('01', 65), 'hex')`
)

// sealedAtOne is of the length and with the version of what the first key
// of a space sealed.
const sealedAtOne = `'\x0100000001'::bytea || sha256(gen_random_uuid()::text::bytea)`

// seed writes one row that holds who in column, with triggers and foreign
// keys off, so that no row it leans on is needed.
func (w erasingWorld) seed(t *testing.T, table, column string, who grn.GRN) {
	t.Helper()
	ctx := t.Context()
	rows, err := w.p.Query(ctx, `SELECT column_name, udt_name,
			is_nullable = 'YES' OR column_default IS NOT NULL OR is_identity = 'YES' OR is_generated = 'ALWAYS',
			(SELECT (regexp_match(pg_get_constraintdef(k.oid), '^CHECK \(\(' || column_name || ' = ANY \(ARRAY\[(''[^'']+'')'))[1]
			 FROM pg_constraint k WHERE k.conrelid = table_name::text::regclass AND k.contype = 'c'
			   AND pg_get_constraintdef(k.oid) ~ ('^CHECK \(\(' || column_name || ' = ANY'))
		FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1`, table)
	require.NoError(t, err)
	type stored struct {
		Name, Type string
		Optional   bool
		Word       *string
	}
	columns, err := pgx.CollectRows(rows, pgx.RowToStructByPos[stored])
	require.NoError(t, err)
	var names, values []string
	for _, c := range columns {
		value, given := seededWith[table+"."+column][c.Name]
		if !given {
			value, given = seededWith[table][c.Name]
		}
		switch {
		case c.Name == column && c.Type == "_text":
			value = "ARRAY['" + who.String() + "']"
		case c.Name == column:
			value = "'" + who.String() + "'"
		case given:
		case c.Name == "org_grn":
			value = "'" + w.acme.String() + "'"
		case c.Optional:
			continue
		case c.Word != nil:
			value = *c.Word
		default:
			value = map[string]string{"text": "'x-" + uuid.NewString()[:8] + "'", "uuid": "gen_random_uuid()",
				"bytea": "sha256(gen_random_uuid()::text::bytea)", "timestamptz": "now()", "bool": "false", "jsonb": "'{}'",
				"_text": "'{}'", "int4": "1", "int8": "1", "float8": "1", "_uuid": "'{}'", "_timestamptz": "'{}'"}[c.Type]
			require.NotEmpty(t, value, "a %s for %s.%s", c.Type, table, c.Name)
		}
		names, values = append(names, c.Name), append(values, value)
	}
	drawn := uuid.NewString()
	tx, err := w.p.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SET LOCAL session_replication_role = replica`)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, fmt.Sprintf(`INSERT INTO %s (%s) VALUES (%s)`, table, strings.Join(names, ", "),
		strings.ReplaceAll(strings.Join(values, ", "), "UUID", drawn)))
	require.NoError(t, err, "a row of %s with %s", table, column)
	require.NoError(t, tx.Commit(ctx))
}

// holding counts the rows of table whose column holds who.
func (w erasingWorld) holding(t *testing.T, table, column string, who grn.GRN) int {
	t.Helper()
	return countRows(t, w.p, fmt.Sprintf(`SELECT count(*) FROM %s WHERE to_jsonb(%s)::text LIKE '%%' || $1 || '%%'`, table, column), who.String())
}

// namesAPerson reports whether a listed column holds the GRN of a person.
func namesAPerson(column string) bool {
	switch column {
	case "actor", "asked_for", "cause_principal", "conversation", "entity_id", "let_readers", "member_grns", "note_taker", "readers", "who":
		return true
	case "bot_grn", "from_bot_grn", "grn":
		return false
	}
	return strings.HasSuffix(column, "_grn") || strings.HasSuffix(column, "_by")
}

// TestAccountErasing_LeavesNothingItSaysItErases writes a row for ada and
// one for bob into every column that names a person, and erases ada: no
// column of the first list holds ada, those of the second still do, and
// every row of bob's is there.
func TestAccountErasing_LeavesNothingItSaysItErases(t *testing.T) {
	w := newErasingWorld(t)
	ctx := t.Context()
	eng, app := grn.New("acme", org.ServiceTypeGroup, "eng"), grn.New("acme", org.ServiceTypeProject, "app")
	require.NoError(t, w.orgs.CreateGroup(ctx, org.NewGroup(eng, "Eng", w.acme)))
	require.NoError(t, w.orgs.CreateProject(ctx, org.NewProject(app, "App", w.acme)))
	seededWith["group_members"] = map[string]string{"group_grn": "'" + eng.String() + "'"}
	seededWith["project_members"] = map[string]string{"project_grn": "'" + app.String() + "'"}

	type held struct{ table, column string }
	erased, bobs, kept := []held{}, map[held]int{}, map[held]int{}
	for i, list := range []string{columnsErased, columnsKept} {
		for table, columns := range listedColumns(list) {
			for _, column := range columns {
				if table == "org_members" || table == "cowork_space_keys" && column == "owner_grn" ||
					table == "registered_bot_access_traces" || !namesAPerson(column) {
					continue
				}
				h := held{table, column}
				w.seed(t, table, column, w.ada)
				w.seed(t, table, column, w.bob)
				bobs[h] = w.holding(t, table, column, w.bob)
				if i == 0 {
					erased = append(erased, h)
				} else {
					kept[h] = w.holding(t, table, column, w.ada)
				}
			}
		}
	}
	for _, who := range []grn.GRN{w.ada, w.bob} {
		execSQL(t, w.p, `INSERT INTO store_files (owner_grn, role, name, media_type, size, data)
			VALUES ($1, 'attachment', 'staged', 'text/plain', 1, 'x')`, who.String())
	}
	bobs[held{"store_files", "owner_grn"}]++
	require.Greater(t, len(erased), 25)
	require.Greater(t, len(kept), 50)
	w.ask(t, w.ada)

	require.NoError(t, w.accounts.Erase(ctx, w.ada))

	for _, h := range append(erased, held{"users", "grn"}, held{"org_members", "user_grn"}) {
		assert.Zero(t, w.holding(t, h.table, h.column, w.ada), "%s.%s", h.table, h.column)
	}
	for h, n := range kept {
		if h.table == "audit_account_events" {
			n = 1
		}
		assert.GreaterOrEqual(t, w.holding(t, h.table, h.column, w.ada), n, "%s.%s", h.table, h.column)
	}
	for h, n := range bobs {
		assert.Equal(t, n, w.holding(t, h.table, h.column, w.bob), "%s.%s", h.table, h.column)
	}
	staged := `SELECT count(*) FROM store_files WHERE order_id IS NULL AND owner_grn = $1`
	assert.Zero(t, countRows(t, w.p, staged, w.ada.String()))
	assert.Equal(t, 1, countRows(t, w.p, staged, w.bob.String()))
	assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM audit_account_events WHERE subject_grn = $1`, w.ada.String()))
	assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM audit_account_events WHERE subject_grn = $1 AND change = 'deleted'`, w.ada.String()))
	for table := range listedColumns(columnsErased + columnsKept + columnsOfNobody) {
		assert.Zero(t, countRows(t, w.p, fmt.Sprintf(`SELECT count(*) FROM %s r WHERE to_jsonb(r)::text LIKE '%%The name of ada%%'`, table)), table)
	}
}

// stopAfter makes the statements past the first left fail, as a process
// that stops makes them.
type stopAfter struct{ left atomic.Int64 }

func (s *stopAfter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	if s.left.Add(-1) >= 0 {
		return ctx
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	return stopped
}

func (*stopAfter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// TestAccountErasing_GoesOnFromAnyStop stops the erasing after its first
// statement, then after its second, and so on, each run going on from what
// the one before left, until one is through.
func TestAccountErasing_GoesOnFromAnyStop(t *testing.T) {
	w := newErasingWorld(t)
	const helper = "grn:acme/iam/bot/helper"
	other := grn.Org("other")
	require.NoError(t, w.orgs.CreateOrg(t.Context(), org.NewOrganization(other, "Other"),
		org.NewMembership(other, w.ina, org.RoleOwner), org.NewMembership(other, w.ada, org.RoleAdmin)))
	w.chat(t, w.acme, w.ada, helper)
	w.chat(t, other, w.ada, helper)
	w.ask(t, w.ada)

	stops := 0
	for ; ; stops++ {
		require.Less(t, stops, 200)
		stop := &stopAfter{}
		stopping := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(c *pgxpool.Config) { c.ConnConfig.Tracer = stop })
		stop.left.Store(int64(stops))
		err := accountsOn(stopping).Erase(t.Context(), w.ada)
		stopping.Close()
		if err == nil && countRows(t, w.p, `SELECT count(*) FROM users WHERE grn = $1`, w.ada.String()) == 0 {
			break
		}
	}
	assert.Greater(t, stops, 20)
	assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM org_members WHERE user_grn = $1`, w.ada.String()))
	assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM org_messages`))
	assert.Equal(t, 2, countRows(t, w.p, `SELECT count(*) FROM bot_chat_forgets`))
	assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM audit_account_events WHERE subject_grn = $1`, w.ada.String()))
	assert.Equal(t, 2, countRows(t, w.p, `SELECT count(*) FROM audit_change_events WHERE change = 'member_removed'`))
	require.NoError(t, w.accounts.Erase(t.Context(), w.ada), "there is nobody left to erase")
}

// chat writes a message each way between who and a bot of organization,
// what each read, how who keeps the chat, and the name the bot knows it by.
func (w erasingWorld) chat(t *testing.T, organization, who grn.GRN, bot string) {
	t.Helper()
	at := []any{organization.String(), who.String(), bot}
	execSQL(t, w.p, `INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, body) VALUES ($1, $2, $3, 'hello'), ($1, $3, $2, 'hi')`, at...)
	execSQL(t, w.p, `INSERT INTO org_chat_settings (org_grn, owner_grn, conversation, name) VALUES ($1, $2, $3, 'my bot')`, at...)
	execSQL(t, w.p, `INSERT INTO bot_chat_contexts (org_grn, person_grn, bot_grn) VALUES ($1, $2, $3)`, at...)
}

// TestAccountErasing_TakesTheChatsWithBotsWherever: in an organization the
// person is in, one they left and one they were removed from since asking;
// another member's chats and those between people stay.
func TestAccountErasing_TakesTheChatsWithBotsWherever(t *testing.T) {
	w := newErasingWorld(t)
	ctx := t.Context()
	left, removed := grn.Org("left"), grn.Org("removed")
	for _, o := range []grn.GRN{left, removed} {
		require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(o, "Org"),
			org.NewMembership(o, w.ina, org.RoleOwner), org.NewMembership(o, w.ada, org.RoleMember)))
	}
	botOf := func(o grn.GRN) string { return "grn:" + o.Identifier + "/iam/bot/helper" }
	for _, o := range []grn.GRN{w.acme, left, removed} {
		w.chat(t, o, w.ada, botOf(o))
	}
	w.chat(t, w.acme, w.bob, botOf(w.acme))
	execSQL(t, w.p, `INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, body) VALUES ($1, $2, $3, 'between people')`,
		w.acme.String(), w.ada.String(), w.bob.String())
	require.NoError(t, w.orgs.RemoveMember(ctx, left, w.ada, ""))
	w.ask(t, w.ada)
	require.NoError(t, w.orgs.RemoveMember(ctx, removed, w.ada, ""))

	require.NoError(t, w.accounts.Erase(ctx, w.ada))

	assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM org_messages WHERE $1 IN (sender_grn, recipient_grn)`, w.ada.String()))
	assert.Equal(t, 2, countRows(t, w.p, `SELECT count(*) FROM org_messages WHERE $1 IN (sender_grn, recipient_grn) AND $2 IN (sender_grn, recipient_grn)`,
		w.bob.String(), botOf(w.acme)))
	assert.Equal(t, 3, countRows(t, w.p, `SELECT count(*) FROM bot_chat_forgets`))
	assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM bot_chat_contexts`))
	assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM org_chat_settings`))
}

// TestAccountErasing_BeginsNowhereWhereOneOrganizationIsInTheWay: the
// person owns one of three alone by the date, so nothing of theirs has
// changed in any and they can still keep the account; with an owner
// beside them it is erased.
func TestAccountErasing_BeginsNowhereWhereOneOrganizationIsInTheWay(t *testing.T) {
	w := newErasingWorld(t)
	ctx := t.Context()
	first, last := grn.Org("a-first"), grn.Org("z-last")
	for _, o := range []grn.GRN{first, last} {
		require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(o, "Org"),
			org.NewMembership(o, w.ina, org.RoleOwner), org.NewMembership(o, w.ada, org.RoleOwner)))
	}
	w.chat(t, first, w.ada, "grn:a-first/iam/bot/helper")
	w.ask(t, w.ada)
	execSQL(t, w.p, `UPDATE org_members SET role = 'member' WHERE org_grn = $1 AND user_grn = $2`, last.String(), w.ina.String())
	due, err := w.accounts.Due(ctx)
	require.NoError(t, err)
	assert.Equal(t, []grn.GRN{w.ada}, due)

	err = w.accounts.Erase(ctx, w.ada)

	var held *account.LastOwnerError
	require.ErrorAs(t, err, &held)
	assert.Equal(t, []account.Owned{{GRN: last, Name: "Org"}}, held.Organizations)
	assert.False(t, deletionOf(t, w.p, w.ada).Started())
	assert.Equal(t, 3, countRows(t, w.p, `SELECT count(*) FROM org_members WHERE user_grn = $1`, w.ada.String()))
	assert.Equal(t, 2, countRows(t, w.p, `SELECT count(*) FROM org_messages`))
	require.NoError(t, w.accounts.Cancel(ctx, w.ada, ""))
	assert.Nil(t, suspendedAt(t, w.orgs, first, w.ada))
	require.NoError(t, w.accounts.Erase(ctx, w.ada), "nothing is asked for any more")
	assert.Equal(t, 3, countRows(t, w.p, `SELECT count(*) FROM org_members WHERE user_grn = $1`, w.ada.String()))

	execSQL(t, w.p, `UPDATE org_members SET role = 'owner' WHERE org_grn = $1 AND user_grn = $2`, last.String(), w.ina.String())
	w.ask(t, w.ada)
	require.NoError(t, w.accounts.Erase(ctx, w.ada))
	assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM users WHERE grn = $1`, w.ada.String()))
}

// TestAccountErasing_BeforeItsDateDoesNothing, also where the account is
// named to it.
func TestAccountErasing_BeforeItsDateDoesNothing(t *testing.T) {
	w := newErasingWorld(t)
	_, _, err := w.accounts.Request(t.Context(), w.ada)
	require.NoError(t, err)
	execSQL(t, w.p, `UPDATE users SET deletion_due_at = now() + interval '1 minute' WHERE grn = $1`, w.ada.String())
	due, err := w.accounts.Due(t.Context())
	require.NoError(t, err)
	assert.Empty(t, due)
	require.NoError(t, w.accounts.Erase(t.Context(), w.ada))
	assert.False(t, deletionOf(t, w.p, w.ada).Started())
}

// TestAccountErasing_AtOnce runs the erasing in two processes beside the
// person taking the deletion back: they keep the account whole, or it is
// erased once.
func TestAccountErasing_AtOnce(t *testing.T) {
	for range 5 {
		w := newErasingWorld(t)
		ctx := t.Context()
		w.ask(t, w.ada)
		erase := func() error { return accountsOn(w.p).Erase(ctx, w.ada) }
		errs := atOnce(erase, func() error { return w.accounts.Cancel(ctx, w.ada, "") }, erase)
		require.NoError(t, errors.Join(errs[0], errs[2]))
		if errs[1] == nil {
			assert.Nil(t, suspendedAt(t, w.orgs, w.acme, w.ada))
			continue
		}
		assert.True(t, errors.Is(errs[1], user.ErrAccountErasing) || errors.Is(errs[1], user.ErrUserNotFound), "%v", errs[1])
		require.NoError(t, erase())
		assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM users WHERE grn = $1`, w.ada.String()))
		assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM audit_account_events WHERE change = 'deleted'`))
	}
}

// TestAccountErasing_ComingBackIsANewAccount: the same way to sign in
// leads to nobody until an account is made with it, which is a new one
// and in no organization.
func TestAccountErasing_ComingBackIsANewAccount(t *testing.T) {
	w := newErasingWorld(t)
	ctx := t.Context()
	signIns := authnpg.NewSignInStore(w.p)
	first := accountToMake(t, googleSignIn(t, "1"))
	require.NoError(t, signIns.CreateAccount(ctx, first))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.acme, first.User.GRN, org.RoleMember)))
	w.ask(t, first.User.GRN)
	require.NoError(t, w.accounts.Erase(ctx, first.User.GRN))

	second := accountToMake(t, googleSignIn(t, "1"))
	require.NoError(t, signIns.CreateAccount(ctx, second))
	found, err := signIns.Find(ctx, second.SignIn)
	require.NoError(t, err)
	assert.NotEqual(t, first.User.GRN, found)
	in, err := w.orgs.ListActiveOrgsByMember(ctx, found)
	require.NoError(t, err)
	assert.Empty(t, in)
}

// TestAccountErasing_TheirBotsAndInvitations: what a bot of theirs wrote
// to a seat nobody sits at, and its presence, go with the bot, and an
// invitation they made still admits who holds it.
func TestAccountErasing_TheirBotsAndInvitations(t *testing.T) {
	w := newRegistrationWorld(t, "erasing")
	ctx := t.Context()
	erasing := erasingWorld{p: w.pool, orgs: w.orgs, accounts: accountsOn(w.pool)}
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.org, registerOwner(t, w), org.RoleOwner)))
	theirs, others := activeRegistration(t, w, w.owner), activeRegistration(t, w, w.sender)
	empty := activeRegistration(t, w, w.sender)
	seat := w.seatOf(empty.GRN)
	require.NoError(t, w.store.End(ctx, empty.GRN))
	for _, from := range []grn.GRN{theirs.GRN, others.GRN} {
		execSQL(t, w.pool, `INSERT INTO bot_seat_mail (seat_grn, from_bot_grn, body) VALUES ($1, $2, 'for who comes')`, seat.String(), from.String())
	}
	inv := org.NewInvitation("from-the-erased", w.org, org.RoleMember, w.owner, time.Now().Add(time.Hour))
	require.NoError(t, w.orgs.CreateInvitation(ctx, inv))
	for _, bot := range []grn.GRN{theirs.GRN, others.GRN} {
		execSQL(t, w.pool, `INSERT INTO org_presence (org_grn, participant_grn, status) VALUES ($1, $2, 'online')`, w.org.String(), bot.String())
		execSQL(t, w.pool, `INSERT INTO presence_runners (runner, owner_grn, heard_at) VALUES ($1, $1, now())`, bot.String())
	}
	// A line of the log of changes for each bot, made by who owns it.
	line := func(bot, owner grn.GRN) {
		execSQL(t, w.pool, `INSERT INTO org_changes (org_grn, event, kind, item, item_name, before, after, actor_kind, actor_grn)
			VALUES ($1, 'renamed', 'bots', $2, 'Now', '{"name":"Was"}', '{"name":"Now","state":"active"}', 'person', $3)`,
			w.org.String(), bot.String(), owner.String())
		// The database takes the sign-in from the request, and there is none.
		execSQL(t, w.pool, `UPDATE org_changes SET session_id = 'sign-in' WHERE event = 'renamed' AND item = $1`, bot.String())
	}
	line(theirs.GRN, w.owner)
	line(others.GRN, w.sender)
	erasing.ask(t, w.owner)

	require.NoError(t, erasing.accounts.Erase(ctx, w.owner))

	const changed = `SELECT count(*) FROM org_changes WHERE event = 'renamed' AND item = $1 AND `
	assert.Equal(t, 1, countRows(t, w.pool, changed+`item_name IS NULL AND before IS NULL
		AND after = '{"state":"active"}' AND session_id IS NULL`, theirs.GRN.String()))
	assert.Equal(t, 1, countRows(t, w.pool, changed+`item_name = 'Now' AND before = '{"name":"Was"}'
		AND after ->> 'name' = 'Now' AND session_id = 'sign-in'`, others.GRN.String()))

	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM registered_bots WHERE owner_grn = $1`, w.owner.String()))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM bot_seat_mail WHERE from_bot_grn = $1`, theirs.GRN.String()))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM bot_seat_mail WHERE from_bot_grn = $1`, others.GRN.String()))
	for _, present := range []string{`org_presence WHERE participant_grn`, `presence_runners WHERE owner_grn`} {
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM `+present+` = $1`, theirs.GRN.String()), present)
		assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM `+present+` = $1`, others.GRN.String()), present)
	}
	guest := grnOf("user", "guest")
	require.NoError(t, w.users.Create(ctx, user.New(guest, "Guest")))
	_, err := w.orgs.AcceptInvitation(ctx, inv.Token, guest)
	require.NoError(t, err)
}

// registerOwner makes a person to own w's organization.
func registerOwner(t *testing.T, w registrationWorld) grn.GRN {
	t.Helper()
	head := grnOf("user", w.org.Identifier+"-head")
	require.NoError(t, w.users.Create(t.Context(), user.New(head, "Head")))
	return head
}

// TestAccountErasing_WaitsForNoPolicyService: with nothing delivering the
// feed the account is erased, and its mark waits to be told.
func TestAccountErasing_WaitsForNoPolicyService(t *testing.T) {
	w := newErasingWorld(t)
	startFeed(t, w.p)
	w.ask(t, w.ada)
	require.NoError(t, w.accounts.Erase(t.Context(), w.ada))
	assert.Contains(t, outboxMarks(t, w.p), "Iam::User "+w.ada.String())
	assert.Nil(t, readEntityState(t, w.p, "Iam::User", w.ada.String()))
}

// TestMigration000221_GoesDownPastWhoWasErased: an invitation of somebody
// erased stays, and new ones name somebody there is.
func TestMigration000221_GoesDownPastWhoWasErased(t *testing.T) {
	databaseURL := isolatedSchema(t, pool(t), "migrate_000221")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(221))
	p, err := pgxpool.New(t.Context(), databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('grn:root/iam/org/acme', 'Acme', now(), now())`)
	const invite = `INSERT INTO invitations (token, org_grn, role, created_by, created_at, expires_at)
		VALUES ($1, 'grn:root/iam/org/acme', 'member', 'gone', now(), now() + interval '1 hour')`
	execSQL(t, p, invite, "before")
	execSQL(t, p, `INSERT INTO audit_account_events (subject_grn, change) VALUES ('gone', 'deleted')`)
	require.NoError(t, m.Migrate(220))
	_, err = p.Exec(t.Context(), invite, "after")
	require.Error(t, err)
	require.NoError(t, m.Migrate(221))
	execSQL(t, p, invite, "again")
}

// The work a bot reported for a person's message goes with the message.
func TestAccountErasing_TakesTheWorksOfThePersonsTurns(t *testing.T) {
	w := newErasingWorld(t)
	ctx := t.Context()
	const helper = "grn:acme/iam/bot/helper"
	w.chat(t, w.acme, w.ada, helper)
	execSQL(t, w.p, `INSERT INTO bot_chat_turns (org_grn, bot_grn, message_id, message_seq)
		SELECT org_grn, recipient_grn, id, seq FROM org_messages WHERE sender_grn = $1`, w.ada.String())
	execSQL(t, w.p, `INSERT INTO bot_chat_works (turn_id, claim_id, key_version, name)
		SELECT id, gen_random_uuid(), 1, '\x00' FROM bot_chat_turns`)
	execSQL(t, w.p, `INSERT INTO bot_chat_steps (turn_id, step_id, state, started_at, key_version, words, output)
		SELECT turn_id, 's1', 'done', now(), 1, '\x00', '\x00' FROM bot_chat_works`)
	execSQL(t, w.p, `INSERT INTO bot_chat_cards (id, org_grn, bot_grn, person_grn, turn_id, kind, revision, sealed, key_version)
		SELECT gen_random_uuid(), c.org_grn, c.bot_grn, m.sender_grn, c.id, 'choose', 'r', `+sealedAtOne+`, 1
		FROM bot_chat_turns c JOIN org_messages m ON m.id = c.message_id`)
	require.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM bot_chat_cards`))
	require.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM bot_chat_steps`))
	w.ask(t, w.ada)

	require.NoError(t, w.accounts.Erase(ctx, w.ada))

	assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM bot_chat_works`))
	assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM bot_chat_steps`))
	assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM bot_chat_cards`))
}

func TestAccountErasing_NoAccountIsErasedWithoutServicesToAsk(t *testing.T) {
	w := newErasingWorld(t)
	require.ErrorContains(t, accountpg.New(w.p, keySpace(t, w.p)).Erase(t.Context(), w.ada), "no services to ask")
}
