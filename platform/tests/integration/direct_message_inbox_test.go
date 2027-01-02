package integration_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/org"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
)

const (
	adaThread = "grn:acme/iam/direct-message/user/ada"
	bobThread = "grn:acme/iam/direct-message/user/bob"
)

func newDirectInbox(t *testing.T) *coworkHTTP {
	t.Helper()
	h := newDirectHTTP(t)
	h.moveTasks(true)
	return h
}

func TestDirectMessage_IsOneLineOfTheRecipientsInbox(t *testing.T) {
	h := newDirectInbox(t)
	status, sent := h.say("ada", bobAt, "r-1", "Count 1.5 boxes. Then "+directWord)
	require.Equal(t, http.StatusCreated, status)
	status, second := h.say("ada", bobAt, "r-2", "and this\nnot that")
	require.Equal(t, http.StatusCreated, status)

	body, rows := h.inbox("bob", myInbox)
	require.Len(t, rows, 2)
	row := rows[1]
	assert.Equal(t, "mail", row["kind"])
	assert.Equal(t, adaThread+"#message="+sent["id"].(string), row["link"])
	assert.Equal(t, "Count 1.5 boxes.", row["title"])
	assert.Equal(t, "and this", rows[0]["title"])
	assert.Nil(t, row["line"])
	assert.Equal(t, map[string]any{"type": "mail", "id": sent["id"]}, row["of"])
	from := row["from"].(map[string]any)
	assert.Equal(t, adaAt, from["id"])
	assert.Equal(t, "ada", from["name"])
	assert.Equal(t, "in_org", from["standing"])
	assert.Equal(t, "mail", row["reply"])
	assert.Equal(t, "none", row["turn"])
	assert.Equal(t, "read", row["preview"])
	assert.Equal(t, false, row["read"])
	assert.Equal(t, float64(2), body["unread"])
	assert.Equal(t, float64(0), body["yours"])
	_, one := h.inbox("bob", myInbox+"?link="+adaThread)
	assert.Len(t, one, 2)
	assert.Equal(t, second["id"], one[0]["of"].(map[string]any)["id"])

	// Nobody else has a row, the organization's owner among them.
	for _, who := range []string{"ada", "carol"} {
		_, none := h.inbox(who, myInbox)
		assert.Empty(t, none, who)
		_, none = h.inbox(who, myInbox+"?link="+adaThread)
		assert.Empty(t, none, who)
	}

	// Another marks nothing; the recipient marks their own.
	status, _ = h.markRows("carol", myInbox, map[string]any{"read": true}, row)
	require.Equal(t, http.StatusNoContent, status)
	body, _ = h.inbox("bob", myInbox)
	assert.Equal(t, float64(2), body["unread"])
	status, _ = h.markRows("bob", myInbox, map[string]any{"read": true}, row)
	require.Equal(t, http.StatusNoContent, status)
	body, _ = h.inbox("bob", myInbox)
	assert.Equal(t, float64(1), body["unread"])
}

func TestDirectMessage_AnAnswerIsDoneWithItsConversationsRows(t *testing.T) {
	h := newDirectInbox(t)
	status, _ := h.say("ada", bobAt, "r-1", "one")
	require.Equal(t, http.StatusCreated, status)
	status, _ = h.say("ada", bobAt, "r-2", "two")
	require.Equal(t, http.StatusCreated, status)
	status, _ = h.say("carol", bobAt, "r-1", "from carol")
	require.Equal(t, http.StatusCreated, status)

	status, _ = h.say("bob", adaAt, "r-1", "answer")
	require.Equal(t, http.StatusCreated, status)

	_, rows := h.inbox("bob", myInbox)
	require.Len(t, rows, 1, "another conversation's row stays")
	assert.Equal(t, carolAt, rows[0]["from"].(map[string]any)["id"])
	_, done := h.inbox("bob", myInbox+"?done=true")
	assert.Len(t, done, 2)
	_, rows = h.inbox("ada", myInbox)
	require.Len(t, rows, 1)
	assert.Equal(t, bobThread, rows[0]["link"].(string)[:len(bobThread)])
}

func TestDirectMessage_ARowSaysWhereItsSenderStandsNow(t *testing.T) {
	cases := map[string]struct {
		change   func(t *testing.T, h *coworkHTTP)
		standing string
		deleted  any
		reply    string
	}{
		"suspended": {func(t *testing.T, h *coworkHTTP) {
			_, err := h.orgs.SuspendMember(context.Background(), h.acme, personGRN("ada"), org.RoleOwner)
			require.NoError(t, err)
		}, "in_org", nil, "none"},
		"left": {func(t *testing.T, h *coworkHTTP) {
			require.NoError(t, h.orgs.RemoveMember(context.Background(), h.acme, personGRN("ada"), org.RoleOwner))
		}, "out_of_org", nil, "none"},
		"deleted": {func(t *testing.T, h *coworkHTTP) {
			require.NoError(t, h.orgs.RemoveMember(context.Background(), h.acme, personGRN("ada"), org.RoleOwner))
			require.NoError(t, userpg.New(h.db).Delete(context.Background(), personGRN("ada")))
		}, "out_of_org", true, "none"},
		"the reader may send no more": {func(_ *testing.T, h *coworkHTTP) {
			h.decisions.forbid(personGRN("bob"), "iam:message.send")
		}, "in_org", nil, "none"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			h := newDirectInbox(t)
			status, _ := h.say("ada", bobAt, "r-1", "before")
			require.Equal(t, http.StatusCreated, status)
			c.change(t, h)

			_, rows := h.inbox("bob", myInbox)
			require.Len(t, rows, 1)
			from := rows[0]["from"].(map[string]any)
			assert.Equal(t, c.standing, from["standing"])
			assert.Equal(t, c.deleted, from["deleted"])
			if c.deleted != nil {
				assert.Empty(t, from["name"])
			}
			assert.Equal(t, c.reply, rows[0]["reply"])
			assert.Equal(t, "before", rows[0]["title"])
		})
	}
}

func TestDirectMessage_ARowOfOneThatDoesNotOpenSaysNothingOfIt(t *testing.T) {
	h := newDirectInbox(t)
	status, _ := h.say("ada", bobAt, "r-1", "x "+directWord)
	require.Equal(t, http.StatusCreated, status)
	h.exec(`UPDATE direct_messages SET body_sealed = set_byte(body_sealed, octet_length(body_sealed) - 1,
		get_byte(body_sealed, octet_length(body_sealed) - 1) # 1)`)

	_, rows := h.inbox("bob", myInbox)
	require.Len(t, rows, 1)
	assert.Equal(t, "unavailable", rows[0]["preview"])
	assert.Nil(t, rows[0]["title"])
}

// A row is drawn from a message sent to its reader and from no other,
// whatever it names.
func TestDirectMessage_ARowSaysNothingOfAnothersMessage(t *testing.T) {
	h := newDirectInbox(t)
	status, sent := h.say("ada", bobAt, "r-1", "for bob "+directWord)
	require.Equal(t, http.StatusCreated, status)
	h.exec(`UPDATE inbox_rows SET owner_grn = $1 WHERE of_id = $2`, carolAt, sent["id"])

	_, rows := h.inbox("carol", myInbox)
	require.Len(t, rows, 1)
	assert.Equal(t, "hidden", rows[0]["preview"])
	assert.Nil(t, rows[0]["title"])
	assert.Nil(t, rows[0]["from"])
}

// A bot's message is a line like a person's: it names the bot, is done
// by a message to it, and goes when the bot goes.
func TestDirectMessage_ABotsMessageIsALineToo(t *testing.T) {
	h := newDirectInbox(t)
	_, seat := h.adasBot()
	status, sent := h.say("bot", bobAt, "r-1", "Done. "+directWord)
	require.Equal(t, http.StatusCreated, status, "%v", sent)

	_, rows := h.inbox("bob", myInbox)
	require.Len(t, rows, 1)
	from := rows[0]["from"].(map[string]any)
	assert.Equal(t, seat, from["id"])
	assert.NotEmpty(t, from["name"])
	assert.Nil(t, from["deleted"])
	assert.Equal(t, "in_org", from["standing"])
	assert.Equal(t, "mail", rows[0]["reply"])
	assert.Equal(t, "Done.", rows[0]["title"])

	status, out := h.say("bob", seat, "r-2", "thanks")
	require.Equal(t, http.StatusCreated, status, "%v", out)
	_, rows = h.inbox("bob", myInbox)
	assert.Empty(t, rows, "an answer is done with the line")

	status, _ = h.say("bot", bobAt, "r-3", "again")
	require.Equal(t, http.StatusCreated, status)
	h.exec(`DELETE FROM registered_bots`)
	_, rows = h.inbox("bob", myInbox)
	assert.Empty(t, rows)
	_, done := h.inbox("bob", myInbox+"?done=true")
	assert.Empty(t, done)
}

func TestDirectMessage_ABotNotTakingMailOffersNoReply(t *testing.T) {
	h := newDirectInbox(t)
	bot, _ := h.adasBot()
	status, _ := h.say("bot", bobAt, "r-1", "done")
	require.Equal(t, http.StatusCreated, status)
	h.exec(`INSERT INTO bot_switch_offs (bot_grn, org_grn) VALUES ($1, $2)`, bot.String(), h.acme.String())

	_, rows := h.inbox("bob", myInbox)
	require.Len(t, rows, 1)
	assert.Equal(t, "none", rows[0]["reply"])
}

// Its migration adds to the rows of the one before it and takes nothing
// of theirs, going down alone or with it.
func TestDirectMessage_ItsInboxMigrationGoesDownAndUp(t *testing.T) {
	url := isolatedSchema(t, pool(t), "migrate_direct_message_inbox")
	m, err := migrate.New("file://"+migrationsDir(t), url)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	if err := m.Migrate(314); !errors.Is(err, migrate.ErrNoChange) {
		require.NoError(t, err)
	}
	p := connect(t, url, nil)
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('grn:acme', 'acme', now(), now())`)
	row := func(kind, ofType, notice string) {
		t.Helper()
		execSQL(t, p, `INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, of_id, notice) VALUES
			('grn:x', 'grn:acme', '`+kind+`', 'l', '`+ofType+`', gen_random_uuid(), `+notice+`)`)
	}
	row("event", "email_domain", "'email_domain_ended'")
	row("mail", "direct", "NULL")

	require.NoError(t, m.Steps(-1))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM inbox_rows WHERE of_type = 'email_domain'`))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM inbox_rows`))
	row("event", "email_domain", "'email_domain_ended'")
	require.NoError(t, m.Steps(1))
	row("mail", "direct", "NULL")
	row("event", "email_domain", "'email_domain_ended'")

	require.NoError(t, m.Steps(-2))
	require.NoError(t, m.Steps(2))
	row("mail", "direct", "NULL")
}
