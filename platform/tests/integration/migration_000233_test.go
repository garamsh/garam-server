package integration_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sealedMessagesMigration is 000233's number, and beforeSealedMessages
// that of the one before it.
const (
	sealedMessagesMigration = 233
	beforeSealedMessages    = 232
)

const (
	mig233Org  = "grn:root/iam/org/mig233"
	mig233Ada  = "grn:root/iam/user/mig233-ada"
	mig233Bob  = "grn:root/iam/user/mig233-bob"
	mig233Bot  = "grn:mig233/iam/bot/scout"
	mig233Seat = "grn:mig233/iam/seat/desk"
)

// mig233Rows writes a row of each table of messages as the release
// before 000233 does, naming none of its columns.
var mig233Rows = map[string]string{
	"org_messages":        `INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, body) VALUES ('` + mig233Org + `', '` + mig233Ada + `', '` + mig233Bob + `', 'said')`,
	"org_chat_settings":   `INSERT INTO org_chat_settings (org_grn, owner_grn, conversation, name) VALUES ('` + mig233Org + `', '` + mig233Ada + `', gen_random_uuid()::text, 'said')`,
	"registered_bot_mail": `INSERT INTO registered_bot_mail (bot_grn, person_grn, direction, body) VALUES ('` + mig233Bot + `', '` + mig233Ada + `', 'in', 'said')`,
	"bot_seat_mail":       `INSERT INTO bot_seat_mail (seat_grn, person_grn, body) VALUES ('` + mig233Seat + `', '` + mig233Ada + `', 'said')`,
	"team_mail": `INSERT INTO team_mail (org_grn, team_grn, team_name, direction, writer_grn, body, received)
		VALUES ('` + mig233Org + `', 'grn:mig233/iam/group/desk', 'Desk', 'in', '` + mig233Ada + `', 'said', 'admins')`,
	"org_mail": `INSERT INTO org_mail (org_grn, sender_grn, subject, body) VALUES ('` + mig233Org + `', '` + mig233Ada + `', 'said', 'said')`,
	"messages": `INSERT INTO messages (id, recipient_grn, sender_grn, idempotency_key, body, created_at)
		VALUES (replace(gen_random_uuid()::text, '-', ''), '` + mig233Bot + `', '` + mig233Bot + `', gen_random_uuid()::text, 'said', now())`,
}

// mig233Texts are the columns of a row that hold its text.
func mig233Texts(table string) []string {
	switch table {
	case "org_chat_settings":
		return []string{"name"}
	case "org_mail":
		return []string{"subject", "body"}
	}
	return []string{"body"}
}

// seal227 is the change that seals a row's texts under version. The
// value is made as a sealed one begins, which is all the database
// reads.
func seal227(table string, version string) string {
	set := []string{"key_version = " + version}
	for _, c := range mig233Texts(table) {
		set = append(set, c+" = ''", c+`_sealed = '\x01'::bytea || int4send(`+version+`) || decode(repeat('ab', 32), 'hex')`)
	}
	return `UPDATE ` + table + ` SET ` + strings.Join(set, ", ")
}

// at233 is a schema of the migration before 000233 with a row in each
// table of messages.
func at233(t *testing.T, name string) (*migrate.Migrate, *pgxpool.Pool) {
	t.Helper()
	url := isolatedSchema(t, pool(t), "migrate_000233_"+name)
	m, err := migrate.New("file://"+migrationsDir(t), url)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(beforeSealedMessages))
	p, err := pgxpool.New(t.Context(), url)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'mig233', now(), now())`, mig233Org)
	for _, u := range []string{mig233Ada, mig233Bob} {
		execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, 'x', now(), now())`, u)
	}
	execSQL(t, p, `INSERT INTO bot_seats (grn, org_grn, state, version, instructions_shown) VALUES ($1, $2, 'open', 1, true)`, mig233Seat, mig233Org)
	for _, insert := range mig233Rows {
		execSQL(t, p, insert)
	}
	return m, p
}

// refusedBy asserts that a statement breaks the constraint.
func refusedBy(t *testing.T, p *pgxpool.Pool, constraint, sql string) {
	t.Helper()
	_, err := p.Exec(t.Context(), sql)
	var refused *pgconn.PgError
	require.ErrorAs(t, err, &refused, sql)
	assert.Equal(t, constraint, refused.ConstraintName, sql)
}

// TestMigration000233_ARowHoldsOneFormOfItsText takes the migration
// over a row in each table. Each reads as it was, the release before
// writes on, and a row is sealed whole or not at all. The way back
// waits until none is sealed, and gives the schema back.
func TestMigration000233_ARowHoldsOneFormOfItsText(t *testing.T) {
	m, p := at233(t, "forms")
	columns := func() int {
		return countRows(t, p, `SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema()`)
	}
	before := columns()
	require.NoError(t, m.Migrate(sealedMessagesMigration))
	for table, insert := range mig233Rows {
		texts := mig233Texts(table)
		execSQL(t, p, insert)
		assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM `+table+` WHERE key_version = 0 AND `+texts[0]+` = 'said'`), table)

		check := table + "_sealed_check"
		sealed := seal227(table, "1")
		refusedBy(t, p, check, `UPDATE `+table+` SET key_version = 1`)
		refusedBy(t, p, check, strings.Replace(sealed, "key_version = 1", "key_version = 2", 1))
		refusedBy(t, p, check, strings.Replace(sealed, "key_version = 1", "key_version = 0", 1))
		for _, c := range texts {
			refusedBy(t, p, check, strings.Replace(sealed, c+" = ''", c+" = 'said'", 1))
			refusedBy(t, p, check, strings.Replace(sealed, "repeat('ab', 32)", "''", 1))
		}
		execSQL(t, p, sealed)
		for _, c := range texts {
			refusedBy(t, p, check, `UPDATE `+table+` SET `+c+`_sealed = NULL`)
			refusedBy(t, p, check, `UPDATE `+table+` SET `+c+` = 'said'`)
		}
	}
	// The empty and the overlong text the columns refused before are.
	for table, bound := range map[string]int{"org_messages": 32769, "registered_bot_mail": 65537, "bot_seat_mail": 65537, "team_mail": 65537, "org_mail": 32769} {
		into, said, _ := strings.Cut(mig233Rows[table], "VALUES")
		for _, text := range []string{"''", "repeat('a', " + strconv.Itoa(bound) + ")"} {
			refusedBy(t, p, table+"_sealed_check", into+"VALUES"+strings.Replace(said, "'said'", text, 1))
		}
	}

	require.ErrorContains(t, m.Migrate(beforeSealedMessages), "garam cowork unseal --messages", "the way back stops while a row is sealed")
	require.NoError(t, m.Force(233))
	for table := range mig233Rows {
		set := []string{"key_version = 0"}
		for _, c := range mig233Texts(table) {
			set = append(set, c+" = 'said'", c+"_sealed = NULL")
		}
		execSQL(t, p, `UPDATE `+table+` SET `+strings.Join(set, ", "))
	}
	require.NoError(t, m.Migrate(beforeSealedMessages))
	assert.Equal(t, before, columns())
	for table := range mig233Rows {
		assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM `+table+` WHERE `+mig233Texts(table)[0]+` = 'said'`), table)
	}
	refusedBy(t, p, "org_messages_body_check", `UPDATE org_messages SET body = ''`)
	require.NoError(t, m.Migrate(sealedMessagesMigration), "and the way up goes over it again")
}

// TestMigration000233_ACompletedMessageHoldsNoForm completes a sealed
// message.
func TestMigration000233_ACompletedMessageHoldsNoForm(t *testing.T) {
	m, p := at233(t, "completed")
	require.NoError(t, m.Migrate(sealedMessagesMigration))
	execSQL(t, p, seal227("messages", "1"))
	const complete = `UPDATE messages SET claim_id = 'c', claimed_at = now(), claim_expires_at = now(), completed_at = now(), body = NULL`
	refusedBy(t, p, "messages_sealed_check", complete)
	execSQL(t, p, complete+`, body_sealed = NULL, key_version = 0`)
}

// TestMigration000233_AWaitingPieceGoesToItsBotAsItStands fills a seat
// whose mail is in both forms: the bot has each with its identifier and
// every byte.
func TestMigration000233_AWaitingPieceGoesToItsBotAsItStands(t *testing.T) {
	m, p := at233(t, "given")
	require.NoError(t, m.Migrate(sealedMessagesMigration))
	execSQL(t, p, seal227("bot_seat_mail", "3"))
	execSQL(t, p, mig233Rows["bot_seat_mail"])
	execSQL(t, p, `DELETE FROM registered_bot_mail`)
	const row = `SELECT string_agg(concat_ws('|', id, body, encode(body_sealed, 'hex'), key_version, created_at), E'\n' ORDER BY id) FROM `
	var waited, given string
	require.NoError(t, p.QueryRow(t.Context(), row+`bot_seat_mail`).Scan(&waited))
	execSQL(t, p, `UPDATE bot_seats SET state = 'filled', bot_grn = $1, accepted_version = 1, filled_at = now()`, mig233Bot)
	require.NoError(t, p.QueryRow(t.Context(), row+`registered_bot_mail`).Scan(&given))
	assert.Equal(t, waited, given)
	assert.Contains(t, given, "|3|")
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM bot_seat_mail`))
}

// TestMigration000233_AnUndeliveredPieceIsToldWithoutWhatIsSealed
// deletes a seat whose mail is in both forms. Its writer is told of
// each, with how the one in plaintext began.
func TestMigration000233_AnUndeliveredPieceIsToldWithoutWhatIsSealed(t *testing.T) {
	m, p := at233(t, "undelivered")
	require.NoError(t, m.Migrate(sealedMessagesMigration))
	execSQL(t, p, seal227("bot_seat_mail", "1"))
	execSQL(t, p, mig233Rows["bot_seat_mail"])
	execSQL(t, p, `DELETE FROM registered_bot_mail`)
	execSQL(t, p, `DELETE FROM bot_seats`)
	const notice = `What was written to this seat was not delivered: the seat was deleted while no bot was in it. ` +
		`Write to somebody else in the organization if it still needs an answer.`
	var told []string
	require.NoError(t, p.QueryRow(t.Context(), `SELECT array_agg(body ORDER BY length(body)) FROM registered_bot_mail WHERE person_grn = $1`, mig233Ada).Scan(&told))
	assert.Equal(t, []string{notice, notice + "\n\nIt began: said"}, told)
}

// TestMigration000233_AKeyStaysWhileAMessageIsUnderIt deletes the
// versions of an organization's key as a release that does not know the
// messages would: one a row of any table is under stays, one with none
// goes, and all go with their organization.
func TestMigration000233_AKeyStaysWhileAMessageIsUnderIt(t *testing.T) {
	m, p := at233(t, "keys")
	require.NoError(t, m.Migrate(sealedMessagesMigration))
	tables := []string{}
	for table := range mig233Rows {
		tables = append(tables, table)
	}
	slices.Sort(tables)
	for i, table := range tables {
		execSQL(t, p, `INSERT INTO cowork_space_keys (org_grn, version, wrapped) VALUES ($1, $2, 'w')`, mig233Org, i+1)
		execSQL(t, p, seal227(table, strconv.Itoa(i+1)))
	}
	execSQL(t, p, `INSERT INTO cowork_space_keys (org_grn, version, wrapped) VALUES ($1, 90, 'w')`, mig233Org)
	execSQL(t, p, `INSERT INTO cowork_space_keys (user_grn, version, wrapped) VALUES ($1, 1, 'w')`, mig233Ada)
	execSQL(t, p, `DELETE FROM cowork_space_keys`)
	assert.Equal(t, len(tables), countRows(t, p, `SELECT count(*) FROM cowork_space_keys`), "those without a row are gone")
	for i, table := range tables {
		execSQL(t, p, `DELETE FROM `+table)
		execSQL(t, p, `DELETE FROM cowork_space_keys`)
		assert.Zero(t, countRows(t, p, `SELECT count(*) FROM cowork_space_keys WHERE version = $1`, i+1), table)
	}

	execSQL(t, p, mig233Rows["org_messages"])
	execSQL(t, p, seal227("org_messages", "1"))
	execSQL(t, p, `INSERT INTO cowork_space_keys (org_grn, version, wrapped) VALUES ($1, 1, 'w')`, mig233Org)
	// The organization is deleted here without what begins its deletion.
	execSQL(t, p, `ALTER TABLE orgs DISABLE TRIGGER orgs_begun`)
	execSQL(t, p, `DELETE FROM orgs`)
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM cowork_space_keys`))
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM org_messages`))
}
