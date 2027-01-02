package integration_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/contact"
	contactpg "github.com/garamsh/garam-server/platform/internal/contact/postgres"
	directmessagepg "github.com/garamsh/garam-server/platform/internal/directmessage/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

const (
	directPath = "/v1/orgs/acme/direct-messages"
	adaAt      = "grn:root/iam/user/ada"
	bobAt      = "grn:root/iam/user/bob"
	carolAt    = "grn:root/iam/user/carol"
	eveAt      = "grn:root/iam/user/eve"
	directWord = "quetzalcoatlus-northropi"
)

// newDirectHTTP is newCoworkHTTP with direct messages configured and
// carol, a third member of acme.
func newDirectHTTP(t *testing.T) *coworkHTTP {
	t.Helper()
	h := newCoworkHTTP(t)
	h.api.WithDirectMessages(directmessagepg.New(h.db, keySpace(t, h.db))).
		WithRegistrations(registrationpg.New(h.db, keySpace(t, h.db))).
		WithContacts(contact.NewService(contactpg.New(h.db, keySpace(t, h.db))), nil)
	who := personGRN("carol")
	require.NoError(t, userpg.New(h.db).Create(context.Background(), user.New(who, "carol")))
	require.NoError(t, h.orgs.AddMember(context.Background(), org.NewMembership(h.acme, who, org.RoleOwner)))
	token, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, authnpg.NewSessionStore(h.db).Create(context.Background(), token, authn.NewSession(who, time.Hour)))
	h.tokens["carol"] = token
	// The policy service lets a member write to a person by themself,
	// which no role's actions name (policy's user-acts-through-a-bot).
	for _, name := range []string{"ada", "bob", "carol"} {
		h.decisions.permit(personGRN(name), "iam:message.send")
	}
	return h
}

func (h *coworkHTTP) say(from, to, id, body string) (int, map[string]any) {
	h.t.Helper()
	status, _, out := h.do(from, http.MethodPost, directPath, map[string]any{"to": to, "requestId": id, "body": body})
	return status, out
}

func (h *coworkHTTP) talk(who, with string) (int, map[string]any) {
	h.t.Helper()
	status, _, out := h.do(who, http.MethodGet, directPath+"?with="+with, nil)
	return status, out
}

func bodiesOf(out map[string]any) []string {
	var bodies []string
	list, _ := out["messages"].([]any)
	for _, m := range list {
		bodies = append(bodies, m.(map[string]any)["body"].(string))
	}
	return bodies
}

func (h *coworkHTTP) kept() int {
	h.t.Helper()
	var n int
	require.NoError(h.t, h.db.QueryRow(context.Background(), `SELECT count(*) FROM direct_messages`).Scan(&n))
	return n
}

func (h *coworkHTTP) exec(sql string, args ...any) {
	h.t.Helper()
	_, err := h.db.Exec(context.Background(), sql, args...)
	require.NoError(h.t, err)
}

func TestDirectMessage_IsReadByItsTwoAlone(t *testing.T) {
	h := newDirectHTTP(t)

	status, sent := h.say("ada", bobAt, "r-1", "first "+directWord)
	require.Equal(t, http.StatusCreated, status, "%v", sent)
	assert.Equal(t, adaAt, sent["from"])
	assert.Equal(t, bobAt, sent["to"])
	status, _ = h.say("bob", adaAt, "r-1", "second "+directWord)
	require.Equal(t, http.StatusCreated, status)

	for who, with := range map[string]string{"ada": bobAt, "bob": adaAt} {
		status, out := h.talk(who, with)
		require.Equal(t, http.StatusOK, status, "%v", out)
		assert.Equal(t, []string{"first " + directWord, "second " + directWord}, bodiesOf(out), who)
		assert.Equal(t, true, out["canSend"])
		assert.Equal(t, with, out["with"].(map[string]any)["id"])
	}

	// A third member names either of the two and reads their own
	// conversation with them, which holds nothing.
	for _, with := range []string{adaAt, bobAt} {
		status, out := h.talk("carol", with)
		require.Equal(t, http.StatusOK, status)
		assert.Empty(t, bodiesOf(out))
	}
	// One of another organization is answered nothing at all.
	status, out := h.talk("eve", adaAt)
	assert.Equal(t, http.StatusForbidden, status, "%v", out)
	status, _ = h.say("eve", adaAt, "r-1", "hello")
	assert.Equal(t, http.StatusForbidden, status)
}

func TestDirectMessage_PagesReadOldestFirstFromTheLatest(t *testing.T) {
	h := newDirectHTTP(t)
	for i := range 3 {
		status, _ := h.say("ada", bobAt, fmt.Sprint("r-", i), fmt.Sprint("m", i))
		require.Equal(t, http.StatusCreated, status)
	}

	status, latest := h.talk("bob", adaAt+"&pageSize=2")
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, []string{"m1", "m2"}, bodiesOf(latest))
	_, older := h.talk("bob", adaAt+"&pageSize=2&pageToken="+latest["nextPageToken"].(string))
	assert.Equal(t, []string{"m0"}, bodiesOf(older))
	assert.Nil(t, older["nextPageToken"])
}

func TestDirectMessage_TellsNothingOfWhoCannotBeNamed(t *testing.T) {
	h := newDirectHTTP(t)

	// Somebody of another organization is answered as nobody is.
	status, stranger := h.say("ada", eveAt, "r-1", "hello")
	require.Equal(t, http.StatusNotFound, status, "%v", stranger)
	status, nobody := h.say("ada", "grn:root/iam/user/nobody", "r-2", "hello")
	require.Equal(t, http.StatusNotFound, status)
	assert.Equal(t, nobody, stranger)
	status, _ = h.say("ada", "grn:acme/iam/bot/kai", "r-3", "hello")
	assert.Equal(t, http.StatusNotFound, status)
	for _, with := range []string{eveAt, "grn:root/iam/user/nobody", adaAt, "kai"} {
		status, out := h.talk("ada", with)
		assert.Equal(t, http.StatusNotFound, status, "%s: %v", with, out)
	}
	assert.Zero(t, h.kept())
}

func TestDirectMessage_KeepsWhatWasSaidToOneWhoCannotBeWrittenTo(t *testing.T) {
	cases := map[string]func(t *testing.T, h *coworkHTTP){
		"suspended": func(t *testing.T, h *coworkHTTP) {
			_, err := h.orgs.SuspendMember(context.Background(), h.acme, personGRN("bob"), org.RoleOwner)
			require.NoError(t, err)
		},
		"left": func(t *testing.T, h *coworkHTTP) {
			require.NoError(t, h.orgs.RemoveMember(context.Background(), h.acme, personGRN("bob"), org.RoleOwner))
		},
		"deleted": func(t *testing.T, h *coworkHTTP) {
			require.NoError(t, h.orgs.RemoveMember(context.Background(), h.acme, personGRN("bob"), org.RoleOwner))
			require.NoError(t, userpg.New(h.db).Delete(context.Background(), personGRN("bob")))
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			h := newDirectHTTP(t)
			status, _ := h.say("ada", bobAt, "r-1", "before")
			require.Equal(t, http.StatusCreated, status)
			change(t, h)

			status, out := h.say("ada", bobAt, "r-2", "after")
			require.Equal(t, http.StatusConflict, status, "%v", out)
			assert.Equal(t, "message.recipient_unavailable", out["reason"])
			assert.Equal(t, 1, h.kept())

			status, out = h.talk("ada", bobAt)
			require.Equal(t, http.StatusOK, status)
			assert.Equal(t, []string{"before"}, bodiesOf(out))
			assert.Equal(t, false, out["canSend"])
			with := out["with"].(map[string]any)
			assert.Equal(t, name == "deleted", with["deleted"])
			if name == "deleted" {
				assert.Nil(t, with["name"])
			}

			// A send made again is answered with what was kept.
			status, again := h.say("ada", bobAt, "r-1", "before")
			assert.Equal(t, http.StatusCreated, status, "%v", again)
			assert.Equal(t, 1, h.kept())

			// Carol never wrote to them and is answered by where they
			// stand: a suspended member is still one.
			status, _ = h.say("carol", bobAt, "r-1", "hello")
			want := http.StatusNotFound
			if name == "suspended" {
				want = http.StatusConflict
			}
			assert.Equal(t, want, status)
			status, _ = h.talk("carol", bobAt)
			assert.Equal(t, http.StatusNotFound, status)
		})
	}
}

func TestDirectMessage_IsKeptOnceUnderItsRequestID(t *testing.T) {
	h := newDirectHTTP(t)
	status, first := h.say("ada", bobAt, "r-1", "once")
	require.Equal(t, http.StatusCreated, status)

	status, again := h.say("ada", bobAt, "r-1", "once")
	require.Equal(t, http.StatusCreated, status)
	assert.Equal(t, first["id"], again["id"])
	for _, other := range [][2]string{{bobAt, "twice"}, {carolAt, "once"}} {
		status, out := h.say("ada", other[0], "r-1", other[1])
		require.Equal(t, http.StatusConflict, status, "%v", out)
		assert.Equal(t, "message.request_reused", out["reason"])
	}
	assert.Equal(t, 1, h.kept())
}

func TestDirectMessage_RefusesADraftThatIsNone(t *testing.T) {
	h := newDirectHTTP(t)
	long := strings.Repeat("a", 32*1024)
	for name, of := range map[string]struct{ to, id, body string }{
		"to oneself":   {adaAt, "r", "x"},
		"no body":      {bobAt, "r", ""},
		"a long body":  {bobAt, "r", long + "a"},
		"no id":        {bobAt, "", "x"},
		"an id spaced": {bobAt, "a b", "x"},
	} {
		status, out := h.say("ada", of.to, of.id, of.body)
		assert.Equal(t, http.StatusBadRequest, status, "%s: %v", name, out)
	}
	assert.Zero(t, h.kept())
	status, _ := h.say("ada", bobAt, "r", long)
	assert.Equal(t, http.StatusCreated, status)
}

func TestDirectMessage_IsSentOnlyWherePolicyAllows(t *testing.T) {
	h := newDirectHTTP(t)
	status, _ := h.say("ada", bobAt, "r-1", "before")
	require.Equal(t, http.StatusCreated, status)
	h.decisions.forbid(personGRN("ada"), "iam:message.send")

	status, out := h.say("ada", bobAt, "r-2", "after")
	assert.Equal(t, http.StatusForbidden, status, "%v", out)
	assert.Equal(t, 1, h.kept())
	status, out = h.talk("ada", bobAt)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, false, out["canSend"])
	// With nothing exchanged there is nothing to show, and no saying why.
	status, _ = h.talk("ada", carolAt)
	assert.Equal(t, http.StatusNotFound, status)
}

func TestDirectMessage_IsLimitedInTheHour(t *testing.T) {
	h := newDirectHTTP(t)
	for i := range 120 {
		status, out := h.say("ada", bobAt, fmt.Sprint("r-", i), "x")
		require.Equal(t, http.StatusCreated, status, "%d: %v", i, out)
	}

	status, out := h.say("ada", carolAt, "over", "x")
	require.Equal(t, http.StatusTooManyRequests, status, "%v", out)
	assert.Equal(t, "message.limit", out["reason"])
	status, _ = h.say("ada", bobAt, "r-0", "x")
	assert.Equal(t, http.StatusCreated, status, "one made again is no new one")
	status, _ = h.say("bob", adaAt, "r", "x")
	assert.Equal(t, http.StatusCreated, status, "the limit is the sender's")

	h.exec(`UPDATE direct_messages SET created_at = created_at - interval '61 minutes'`)
	status, _ = h.say("ada", carolAt, "over", "x")
	assert.Equal(t, http.StatusCreated, status)
}

// The words are in no log, no record and no column, and open only
// between the two they were sent between.
func TestDirectMessage_KeepsItsWordsSealed(t *testing.T) {
	var logs bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(was) })
	h := newDirectHTTP(t)

	status, _ := h.say("ada", bobAt, "r-1", directWord)
	require.Equal(t, http.StatusCreated, status)
	status, _ = h.say("ada", bobAt, "r-1", "other "+directWord)
	require.Equal(t, http.StatusConflict, status)
	status, _ = h.say("ada", eveAt, "r-2", directWord)
	require.Equal(t, http.StatusNotFound, status)

	assert.NotContains(t, logs.String(), directWord)
	ctx := context.Background()
	rows, err := h.db.Query(ctx, `SELECT tablename FROM pg_tables WHERE schemaname = 'public'`)
	require.NoError(t, err)
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	require.Contains(t, tables, "direct_messages")
	for _, table := range tables {
		var n int
		require.NoError(t, h.db.QueryRow(ctx, fmt.Sprintf(
			`SELECT count(*) FROM %s t WHERE t::text LIKE '%%' || $1 || '%%' OR t::text LIKE '%%' || encode($1::bytea, 'hex') || '%%'`,
			pgx.Identifier{table}.Sanitize()), directWord).Scan(&n))
		assert.Zero(t, n, table)
	}

	// Given another recipient, the row opens for nobody.
	h.exec(`UPDATE direct_messages SET recipient_grn = $1`, carolAt)
	status, out := h.talk("carol", adaAt)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, []string{""}, bodiesOf(out))
}

// The organization's key is rotated and the sealing passes bring what
// was said to the new version, which still reads.
func TestDirectMessage_IsSealedAgainUnderARotatedKey(t *testing.T) {
	h := newDirectHTTP(t)
	ctx := context.Background()
	status, _ := h.say("ada", bobAt, "r-1", directWord)
	require.Equal(t, http.StatusCreated, status)

	passes := documentpg.New(h.db, yjsEngine(t), spaceKeys(t))
	keys, err := passes.SpaceKeys(ctx)
	require.NoError(t, err)
	for _, k := range keys {
		_, err := passes.Rotate(ctx, k)
		require.NoError(t, err)
	}
	require.NoError(t, passes.Seal(ctx))

	var version int
	require.NoError(t, h.db.QueryRow(ctx, `SELECT key_version FROM direct_messages`).Scan(&version))
	assert.Equal(t, 2, version)
	_, out := h.talk("bob", adaAt)
	assert.Equal(t, []string{directWord}, bodiesOf(out))
}

// A deleted organization takes what was said in it along, and answers as
// one that was never there.
func TestDirectMessage_GoesWithItsOrganization(t *testing.T) {
	h := newDirectHTTP(t)
	status, _ := h.say("ada", bobAt, "r-1", directWord)
	require.Equal(t, http.StatusCreated, status)

	require.NoError(t, deleteOrg(context.Background(), orgsOn(h.db), h.acme))

	assert.Zero(t, h.kept())
	gone, _ := h.talk("ada", bobAt)
	never, _, _ := h.do("ada", http.MethodGet, "/v1/orgs/nowhere/direct-messages?with="+bobAt, nil)
	assert.Equal(t, never, gone)
	assert.NotEqual(t, http.StatusOK, gone)
}

// adasBot is ada's bot, with the address its seat has and a credential
// that the token "bot" presents.
func (h *coworkHTTP) adasBot() (grn.GRN, string) {
	h.t.Helper()
	bot := h.credentialedBot()
	// The fake service holds no worker role of a bot, so what that
	// role gives is permitted here.
	h.decisions.permit(bot, "iam:message.send")
	var address string
	require.NoError(h.t, h.db.QueryRow(context.Background(),
		`SELECT seat_grn FROM registered_bots WHERE grn = $1`, bot.String()).Scan(&address))
	return bot, address
}

func (h *coworkHTTP) recipients(who, query string) (int, []map[string]any, map[string]any) {
	h.t.Helper()
	status, _, out := h.do(who, http.MethodGet, "/v1/me/direct-message-recipients"+query, nil)
	list, _ := out["recipients"].([]any)
	found := make([]map[string]any, len(list))
	for i, e := range list {
		found[i] = e.(map[string]any)
	}
	return status, found, out
}

func recipientIDs(rows []map[string]any) []string {
	ids := []string{}
	for _, r := range rows {
		ids = append(ids, r["id"].(string))
	}
	return ids
}

func (h *coworkHTTP) mailKept() int {
	h.t.Helper()
	var n int
	require.NoError(h.t, h.db.QueryRow(context.Background(), `SELECT count(*) FROM registered_bot_mail`).Scan(&n))
	return n
}

func TestDirectMessage_ToABotIsItsMail(t *testing.T) {
	h := newDirectHTTP(t)
	bot, seat := h.adasBot()

	status, sent := h.say("ada", seat, "r-1", "ask "+directWord)
	require.Equal(t, http.StatusCreated, status, "%v", sent)
	assert.Equal(t, seat, sent["to"])
	assert.Equal(t, false, sent["outside"])
	assert.Zero(t, h.kept(), "it is kept as mail and nowhere else")

	// The bot reads it and answers it as any mail.
	mailbox := "/v1/orgs/acme/registered-bots/" + bot.Identifier + "/mail"
	status, _, waiting := h.do("bot", http.MethodGet, mailbox, nil)
	require.Equal(t, http.StatusOK, status, "%v", waiting)
	assert.Equal(t, "ask "+directWord, waiting["mail"].([]any)[0].(map[string]any)["body"])
	status, _, reply := h.do("bot", http.MethodPost, mailbox+"/"+sent["id"].(string)+"/reply", map[string]any{"body": "told"})
	require.Equal(t, http.StatusCreated, status, "%v", reply)

	status, out := h.talk("ada", seat)
	require.Equal(t, http.StatusOK, status, "%v", out)
	assert.Equal(t, []string{"ask " + directWord, "told"}, bodiesOf(out))
	assert.Equal(t, seat, out["messages"].([]any)[1].(map[string]any)["from"])
	assert.Equal(t, "bot", out["with"].(map[string]any)["kind"])
	assert.Equal(t, true, out["canSend"])

	// What is no mail is refused as mail.
	for _, none := range []string{"   ", "a\x00b"} {
		status, out = h.say("ada", seat, "r-none", none)
		assert.Equal(t, http.StatusBadRequest, status, "%q: %v", none, out)
	}

	// Another member's conversation with the bot is their own.
	status, out = h.talk("bob", seat)
	require.Equal(t, http.StatusOK, status)
	assert.Empty(t, bodiesOf(out))

	// One request id names one send, whatever it went to.
	status, again := h.say("ada", seat, "r-1", "ask "+directWord)
	require.Equal(t, http.StatusCreated, status)
	assert.Equal(t, sent["id"], again["id"])
	for _, other := range [][2]string{{seat, "else"}, {bobAt, "ask " + directWord}} {
		status, out := h.say("ada", other[0], "r-1", other[1])
		require.Equal(t, http.StatusConflict, status, "%v", out)
		assert.Equal(t, "message.request_reused", out["reason"])
	}
	status, _ = h.say("ada", bobAt, "r-2", "person first")
	require.Equal(t, http.StatusCreated, status)
	status, out = h.say("ada", seat, "r-2", "person first")
	require.Equal(t, http.StatusConflict, status, "%v", out)
	assert.Equal(t, 2, h.mailKept())
}

func TestDirectMessage_ABotWritesToAPerson(t *testing.T) {
	h := newDirectHTTP(t)
	bot, seat := h.adasBot()

	status, sent := h.say("bot", bobAt, "r-1", "done")
	require.Equal(t, http.StatusCreated, status, "%v", sent)
	assert.Equal(t, seat, sent["from"])
	// Its credential names no run, so nothing tells whose words these are.
	assert.Equal(t, true, sent["outside"])
	status, _ = h.say("bot", bobAt, "r-1", "done")
	require.Equal(t, http.StatusCreated, status)
	assert.Equal(t, 1, h.kept())

	status, out := h.talk("bob", seat)
	require.Equal(t, http.StatusOK, status, "%v", out)
	assert.Equal(t, []string{"done"}, bodiesOf(out))
	status, _ = h.say("bob", seat, "r-1", "thanks")
	require.Equal(t, http.StatusCreated, status)
	_, out = h.talk("bob", seat)
	assert.Equal(t, []string{"done", "thanks"}, bodiesOf(out))

	status, out = h.say("bot", seat, "r-2", "to myself")
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Equal(t, "message.self", out["reason"])
	status, out = h.say("bot", eveAt, "r-3", "hello")
	assert.Equal(t, http.StatusNotFound, status, "%v", out)

	h.decisions.forbid(bot, "iam:message.send")
	status, out = h.say("bot", bobAt, "r-4", "no")
	assert.Equal(t, http.StatusForbidden, status, "%v", out)
	assert.Equal(t, 1, h.kept())
}

func TestDirectMessage_ABotReachesThirtyAnHour(t *testing.T) {
	h := newDirectHTTP(t)
	h.adasBot()
	for i := range 30 {
		status, out := h.say("bot", bobAt, fmt.Sprint("r-", i), "x")
		require.Equal(t, http.StatusCreated, status, "%d: %v", i, out)
	}

	status, out := h.say("bot", carolAt, "over", "x")
	require.Equal(t, http.StatusTooManyRequests, status, "%v", out)
	assert.Equal(t, "message.limit", out["reason"])
	status, _ = h.say("bot", bobAt, "r-0", "x")
	assert.Equal(t, http.StatusCreated, status, "one made again is no new one")
	assert.Equal(t, 30, h.kept())
}

func TestDirectMessage_TakesNoMailWhereNoBotDoes(t *testing.T) {
	cases := map[string]func(h *coworkHTTP, bot grn.GRN){
		"switched off": func(h *coworkHTTP, bot grn.GRN) {
			h.exec(`INSERT INTO bot_switch_offs (bot_grn, org_grn) VALUES ($1, $2)`, bot.String(), h.acme.String())
		},
		"ended": func(h *coworkHTTP, bot grn.GRN) {
			require.NoError(h.t, registrationpg.New(h.db, keySpace(h.t, h.db)).End(context.Background(), bot))
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			h := newDirectHTTP(t)
			bot, seat := h.adasBot()
			status, _ := h.say("ada", seat, "r-1", "before")
			require.Equal(t, http.StatusCreated, status)
			change(h, bot)

			status, out := h.say("ada", seat, "r-2", "after")
			require.Equal(t, http.StatusConflict, status, "%v", out)
			assert.Equal(t, "message.recipient_unavailable", out["reason"])
			assert.Equal(t, 1, h.mailKept())
			status, out = h.talk("ada", seat)
			require.Equal(t, http.StatusOK, status, "%v", out)
			assert.Equal(t, []string{"before"}, bodiesOf(out))
			assert.Equal(t, false, out["canSend"])
			status, again := h.say("ada", seat, "r-1", "before")
			assert.Equal(t, http.StatusCreated, status, "%v", again)

			_, found, _ := h.recipients("ada", "")
			assert.NotContains(t, recipientIDs(found), seat)
		})
	}
}

// Mail sent while a seat is empty waits there, in the same
// conversation.
func TestDirectMessage_HoldsWhatWaitsAtAnEmptySeat(t *testing.T) {
	h := newDirectHTTP(t)
	bot, seat := h.adasBot()
	status, _ := h.say("ada", seat, "r-1", "before")
	require.Equal(t, http.StatusCreated, status)
	require.NoError(t, registrationpg.New(h.db, keySpace(t, h.db)).End(context.Background(), bot))

	id := strings.TrimPrefix(seat, "grn:acme/iam/seat/")
	status, _, left := h.do("ada", http.MethodPost, "/v1/orgs/acme/seats/"+id+"/mail", map[string]any{"body": "waiting"})
	require.Equal(t, http.StatusCreated, status, "%v", left)

	status, out := h.talk("ada", seat)
	require.Equal(t, http.StatusOK, status, "%v", out)
	assert.Equal(t, []string{"before", "waiting"}, bodiesOf(out))
}

func TestDirectMessage_TellsNothingOfABotTheCallerMayNotRead(t *testing.T) {
	h := newDirectHTTP(t)
	_, seat := h.adasBot()
	status, _ := h.say("carol", seat, "r-0", "before")
	require.Equal(t, http.StatusCreated, status)
	h.decisions.forbid(personGRN("bob"), org.ActionBotRead)
	h.decisions.forbid(personGRN("carol"), org.ActionBotRead)

	status, missing := h.say("bob", "grn:acme/iam/seat/nobody", "r-1", "hello")
	require.Equal(t, http.StatusNotFound, status, "%v", missing)
	status, out := h.say("bob", seat, "r-2", "hello")
	assert.Equal(t, http.StatusNotFound, status, "%v", out)
	delete(missing, "instance")
	delete(out, "instance")
	assert.Equal(t, missing, out, "it is answered as one that is not there")
	status, out = h.talk("bob", seat)
	assert.Equal(t, http.StatusNotFound, status, "%v", out)
	_, found, _ := h.recipients("bob", "")
	assert.Equal(t, []string{adaAt, carolAt}, recipientIDs(found))

	// Who wrote with it keeps what was said, and is told no more of it.
	status, out = h.talk("carol", seat)
	require.Equal(t, http.StatusOK, status, "%v", out)
	assert.Equal(t, []string{"before"}, bodiesOf(out))
	assert.Equal(t, false, out["canSend"])
	assert.NotContains(t, out["with"], "name")
	assert.Equal(t, 1, h.mailKept())
}

func TestDirectMessage_ListsWhomToWriteToTheLatestFirst(t *testing.T) {
	h := newDirectHTTP(t)
	_, seat := h.adasBot()

	status, found, out := h.recipients("ada", "")
	require.Equal(t, http.StatusOK, status, "%v", out)
	// Not the caller, and nobody of another organization.
	assert.Equal(t, []string{bobAt, carolAt, seat}, recipientIDs(found))
	assert.Equal(t, "acme", found[0]["org"])
	assert.Equal(t, "person", found[0]["kind"])
	assert.Equal(t, "bot", found[2]["kind"])
	assert.Nil(t, found[0]["lastAt"])

	status, _ = h.say("ada", carolAt, "r-1", "x")
	require.Equal(t, http.StatusCreated, status)
	status, _ = h.say("ada", seat, "r-2", "x")
	require.Equal(t, http.StatusCreated, status)
	_, found, _ = h.recipients("ada", "")
	assert.Equal(t, []string{seat, carolAt, bobAt}, recipientIDs(found))
	assert.NotNil(t, found[0]["lastAt"])

	var paged []string
	query := "?pageSize=1"
	for range 4 {
		_, page, body := h.recipients("ada", query)
		paged = append(paged, recipientIDs(page)...)
		next, more := body["nextPageToken"].(string)
		if !more {
			break
		}
		query = "?pageSize=1&pageToken=" + next
	}
	assert.Equal(t, []string{seat, carolAt, bobAt}, paged)

	_, found, _ = h.recipients("ada", "?q=CAR")
	assert.Equal(t, []string{carolAt}, recipientIDs(found))
	status, _, _ = h.recipients("ada", "?q="+strings.Repeat("a", 101))
	assert.Equal(t, http.StatusBadRequest, status)

	// Where a send would be refused, nobody is offered.
	h.decisions.forbid(personGRN("ada"), "iam:message.send")
	_, found, _ = h.recipients("ada", "")
	assert.Equal(t, []string{seat}, recipientIDs(found))
}
