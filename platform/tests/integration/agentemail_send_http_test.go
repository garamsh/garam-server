package integration_test

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/garamsh/garam-server/platform/internal/seal"
	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
	"github.com/garamsh/garam-server/platform/internal/task"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	outboxmemory "github.com/garamsh/garam-server/platform/internal/agentemail/outbox/memory"
	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	"github.com/garamsh/garam-server/platform/internal/registration"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam/lib/grn"
)

const privateSends = "/v1/orgs/acme/bots/private/email/sends"

// privateBot gives the bot "private" an address, ada answering for it,
// and a credential that is the token "bot". It answers the address's ID
// and a send from it.
func (h *emailHTTP) privateBot(value string, readers []string) (string, func(...string) map[string]any) {
	t := h.t
	domain := h.connected("acme.example")
	private := registration.NewBotGRN(h.acme, "private")
	execSQL(t, h.p, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version)
		VALUES ($1, $2, 'grn:root/iam/user/ada', 'Reviewer', 'active', 'on_this_pc', 'Reads.', 1)`, private.String(), h.acme.String())
	status, _, on := h.do("ada", http.MethodPut, "/v1/orgs/acme/bots/private/email", map[string]any{
		"on": true, "value": value, "version": 0, "responsible": "grn:root/iam/user/ada", "readers": readers,
		"address": map[string]any{"name": "reviews", "domain": domain},
	})
	require.Equal(t, http.StatusOK, status, on)
	from := on["addresses"].([]any)[0].(map[string]any)["id"].(string)
	credential, err := registration.NewCredential()
	require.NoError(t, err)
	require.NoError(t, registrationpg.New(h.p, keySpace(t, h.p)).IssueCredential(context.Background(), private, credential.Hash))
	h.tokens["bot"] = credential.Token
	return from, func(to ...string) map[string]any {
		return map[string]any{"id": uuid.NewString(), "from": from, "to": to, "subject": "Hello", "text": "in plain words"}
	}
}

func TestAgentEmailHTTP_ABotsOwnCredentialNamesNoRunSoItsSendWaits(t *testing.T) {
	h := newEmailHTTP(t)
	outbox := outboxmemory.New()
	h.api.WithEmailSends(&agentemail.Outbound{
		Sends: agentemailpg.NewSends(h.p, keySpace(t, h.p),
			agentemail.SendLimits{Bot: 1, Org: 100, Deployment: 100}, stopAt, time.Now),
		Outbox: outbox, Logger: slog.New(slog.DiscardHandler),
	})
	_, body := h.privateBot("allow", nil)

	status, _, sent := h.do("bot", http.MethodPost, privateSends, body("kim@elsewhere.test"))
	require.Equal(t, http.StatusCreated, status, sent)
	assert.Equal(t, "waiting", sent["state"])
	assert.NotEmpty(t, sent["why"])
	assert.NotEmpty(t, sent["lapsesAt"])
	assert.Equal(t, "Reviewer - acme", sent["fromName"])
	assert.Empty(t, outbox.Sent())

	status, headers, over := h.do("bot", http.MethodPost, privateSends, body("kim@elsewhere.test", "lee@elsewhere.test"))
	assert.Equal(t, http.StatusTooManyRequests, status, over)
	assert.Equal(t, "email.send_limit", over["reason"])
	assert.NotEmpty(t, headers.Get("Retry-After"))

	answering := body("kim@elsewhere.test")
	answering["answers"] = uuid.NewString()
	status, _, none := h.do("bot", http.MethodPost, privateSends, answering)
	assert.Equal(t, http.StatusNotFound, status, "no run was given an email: %v", none)

	status, _, other := h.do("bot", http.MethodPost, "/v1/orgs/acme/bots/support/email/sends", body("kim@elsewhere.test"))
	assert.Equal(t, http.StatusNotFound, status, "another bot's: %v", other)
	status, _, person := h.do("ada", http.MethodPost, privateSends, body("kim@elsewhere.test"))
	assert.Equal(t, http.StatusUnauthorized, status, "no person sends as a bot: %v", person)

	// The responsible person reads what waits, as it was asked.
	status, _, later := h.do("bot", http.MethodPost, privateSends, body("lee@elsewhere.test"))
	require.Equal(t, http.StatusCreated, status, later)
	status, _, first := h.do("ada", http.MethodGet, privateSends+"?pageSize=1", nil)
	require.Equal(t, http.StatusOK, status, first)
	require.Len(t, first["sends"], 1)
	assert.Equal(t, later["id"], first["sends"].([]any)[0].(map[string]any)["id"], "the newest first")
	status, _, second := h.do("ada", http.MethodGet,
		privateSends+"?pageSize=1&pageToken="+first["nextPageToken"].(string), nil)
	require.Equal(t, http.StatusOK, status, second)
	assert.Equal(t, sent["id"], second["sends"].([]any)[0].(map[string]any)["id"])
	assert.Nil(t, second["nextPageToken"])
	status, _, filtered := h.do("ada", http.MethodGet, privateSends+"?state=sent", nil)
	require.Equal(t, http.StatusOK, status, filtered)
	assert.Empty(t, filtered["sends"])
	status, _, threaded := h.do("ada", http.MethodGet, privateSends+"?thread="+sent["thread"].(string), nil)
	require.Equal(t, http.StatusOK, status, threaded)
	require.Len(t, threaded["sends"], 1)
	one := privateSends + "/" + sent["id"].(string)
	status, _, read := h.do("ada", http.MethodGet, one, nil)
	require.Equal(t, http.StatusOK, status, read)
	assert.Equal(t, sent["text"], read["text"])
	assert.Equal(t, sent["to"], read["to"])

	// Nobody else does, whatever their role, and the bot's token neither.
	for _, who := range []string{"bob", "bot"} {
		for _, path := range []string{privateSends, one} {
			status, _, hidden := h.do(who, http.MethodGet, path, nil)
			assert.NotEqual(t, http.StatusOK, status, "%s reads %s: %v", who, path, hidden)
		}
	}
	status, _, hidden := h.do("bob", http.MethodGet, one, nil)
	assert.Equal(t, http.StatusNotFound, status, hidden)
}

func TestAgentEmailHTTP_TheResponsiblePersonAloneAnswersASend(t *testing.T) {
	h := newEmailHTTP(t)
	outbox := outboxmemory.New()
	h.api.WithEmailSends(&agentemail.Outbound{
		Sends: agentemailpg.NewSends(h.p, keySpace(t, h.p),
			agentemail.SendLimits{Bot: 100, Org: 100, Deployment: 100}, stopAt, time.Now),
		Outbox: outbox, Logger: slog.New(slog.DiscardHandler),
	})
	_, body := h.privateBot("allow", []string{"grn:root/iam/user/bob"})
	ask := func() map[string]any {
		status, _, sent := h.do("bot", http.MethodPost, privateSends, body("kim@elsewhere.test"))
		require.Equal(t, http.StatusCreated, status, sent)
		require.Equal(t, "waiting", sent["state"])
		return sent
	}
	press := func(who string, send map[string]any, answer string, revision int) (int, map[string]any) {
		status, _, got := h.do(who, http.MethodPost, privateSends+"/"+send["id"].(string)+"/answer",
			map[string]any{"answer": answer, "revision": revision})
		return status, got
	}
	waitingRows := func() int {
		var n int
		require.NoError(t, h.p.QueryRow(context.Background(),
			`SELECT count(*) FROM inbox_rows WHERE of_type = 'email_send' AND kind = 'request'`).Scan(&n))
		return n
	}

	first := ask()
	require.Equal(t, 1, waitingRows())
	status, got := press("bob", first, "send", 1)
	assert.Equal(t, http.StatusForbidden, status, "a reader reads and presses nothing: %v", got)
	status, got = press("bot", first, "send", 1)
	assert.Equal(t, http.StatusUnauthorized, status, "a bot answers nothing: %v", got)
	status, got = press("ada", first, "send", 2)
	assert.Equal(t, http.StatusConflict, status, got)
	assert.Equal(t, "email.send_changed", got["reason"])
	status, got = press("ada", first, "end", 1)
	assert.Equal(t, http.StatusConflict, status, got)
	assert.Equal(t, "email.send_state", got["reason"])
	assert.Empty(t, outbox.Sent())

	status, got = press("ada", first, "send", 1)
	require.Equal(t, http.StatusOK, status, got)
	assert.Equal(t, "sent", got["state"])
	require.Len(t, outbox.Sent(), 1)
	assert.Equal(t, first["text"], outbox.Sent()[0].Mail.Text, "what was shown is what goes")
	assert.False(t, outbox.Sent()[0].Mail.Automatic, "a person pressed it")
	assert.Zero(t, waitingRows())
	status, got = press("ada", first, "send", 1)
	assert.Equal(t, http.StatusConflict, status, "a second press: %v", got)
	assert.Len(t, outbox.Sent(), 1)

	second := ask()
	status, got = press("ada", second, "refuse", 1)
	require.Equal(t, http.StatusOK, status, got)
	assert.Equal(t, "refused", got["state"])
	assert.Zero(t, waitingRows())
	assert.Len(t, outbox.Sent(), 1)

	outbox.Fail = agentemail.ErrUnclear
	third := ask()
	status, got = press("ada", third, "send", 1)
	require.Equal(t, http.StatusOK, status, got)
	require.Equal(t, "unclear", got["state"])
	outbox.Fail = nil
	status, made := press("ada", third, "send_again", 1)
	require.Equal(t, http.StatusOK, status, made)
	assert.Equal(t, "sent", made["state"])
	assert.NotEqual(t, third["id"], made["id"])
	assert.Equal(t, third["thread"], made["thread"])
	status, _, old := h.do("ada", http.MethodGet, privateSends+"/"+third["id"].(string), nil)
	require.Equal(t, http.StatusOK, status, old)
	assert.Equal(t, "ended", old["state"])
	assert.Equal(t, made["id"], old["again"])
	status, got = press("ada", third, "send_again", 1)
	assert.Equal(t, http.StatusConflict, status, got)
	assert.Len(t, outbox.Sent(), 3)

	var logged int
	require.NoError(t, h.p.QueryRow(context.Background(), `SELECT count(*) FROM org_changes
		WHERE after ? 'send' AND actor_grn = 'grn:root/iam/user/ada'`).Scan(&logged))
	assert.Equal(t, 4, logged, "each press is a line of the access log")

	// One that has waited its 7 days is pressed no more.
	late := ask()
	execSQL(t, h.p, `UPDATE email_sends SET created_at = now() - interval '8 days' WHERE id = $1`, late["id"])
	status, got = press("ada", late, "send", 1)
	assert.Equal(t, http.StatusConflict, status, got)
	assert.Len(t, outbox.Sent(), 3)
}

func TestAgentEmailHTTP_TheSweepDoesWhatIsDueOfSends(t *testing.T) {
	h := newEmailHTTP(t)
	outbox := outboxmemory.New()
	out := &agentemail.Outbound{
		Sends: agentemailpg.NewSends(h.p, keySpace(t, h.p),
			agentemail.SendLimits{Bot: 100, Org: 100, Deployment: 100}, stopAt, time.Now),
		Outbox: outbox, Logger: slog.New(slog.DiscardHandler),
	}
	h.api.WithEmailSends(out)
	_, body := h.privateBot("allow", nil)
	ask := func() string {
		status, _, sent := h.do("bot", http.MethodPost, privateSends, body("kim@elsewhere.test"))
		require.Equal(t, http.StatusCreated, status, sent)
		return sent["id"].(string)
	}
	press := func(id string) map[string]any {
		status, _, got := h.do("ada", http.MethodPost, privateSends+"/"+id+"/answer",
			map[string]any{"answer": "send", "revision": 1})
		require.Equal(t, http.StatusOK, status, got)
		return got
	}
	state := func(id string) string {
		var got string
		require.NoError(t, h.p.QueryRow(context.Background(),
			`SELECT state FROM email_sends WHERE id = $1`, id).Scan(&got))
		return got
	}
	rows := func(kind string) int {
		var n int
		require.NoError(t, h.p.QueryRow(context.Background(),
			`SELECT count(*) FROM inbox_rows WHERE of_type = 'email_send' AND kind = $1`, kind).Scan(&n))
		return n
	}
	domain := func(to string) { execSQL(t, h.p, `UPDATE email_domains SET state = $1`, to) }
	sweep := func() {
		due, err := out.Sends.Due(context.Background())
		require.NoError(t, err)
		for _, one := range due {
			if one.Delayed {
				one.Permit = agentemail.PermitAllowed
			}
			send, handOver, err := out.Sends.Advance(context.Background(), one)
			require.NoError(t, err)
			if handOver {
				_, err = out.HandOver(context.Background(), one.Org, send)
				require.NoError(t, err)
			}
		}
	}

	// Nothing is due of what only just began to wait.
	fresh := ask()
	sweep()
	assert.Equal(t, "waiting", state(fresh))
	assert.Equal(t, 1, rows("request"))
	// No list shows the row of a send yet, so it is not counted.
	inbox := taskpg.New(sealpg.NewKeySpace(h.p, spaceKeys(t)).Scoped(seal.Tasks))
	page, err := inbox.Inbox(t.Context(), h.acme, task.InboxListing{Who: "grn:root/iam/user/ada", Max: 10, PerTask: 10})
	require.NoError(t, err)
	assert.Zero(t, page.Unread)

	execSQL(t, h.p, `UPDATE email_sends SET created_at = now() - interval '8 days' WHERE id = $1`, fresh)
	sweep()
	assert.Equal(t, "lapsed", state(fresh))
	assert.Zero(t, rows("request"))

	// What was pressed on a doubted domain waits for the next look.
	domain("doubted")
	delayed := ask()
	assert.Equal(t, "delayed", press(delayed)["state"])
	sweep()
	assert.Equal(t, "delayed", state(delayed))
	assert.Empty(t, outbox.Sent())
	domain("connected")
	sweep()
	assert.Equal(t, "sent", state(delayed))
	require.Len(t, outbox.Sent(), 1)
	sweep()
	assert.Len(t, outbox.Sent(), 1)

	// A domain that was not looked at lately holds a send as a doubted one
	// does, until a look is made.
	execSQL(t, h.p, `UPDATE email_domains SET looked_at = now() - interval '4 hours'`)
	stale := ask()
	assert.Equal(t, "delayed", press(stale)["state"])
	sweep()
	assert.Equal(t, "delayed", state(stale))
	require.Len(t, outbox.Sent(), 1)
	due, err := out.Sends.Due(context.Background())
	require.NoError(t, err)
	assert.Empty(t, due, "nothing is to be done to it until the look")
	execSQL(t, h.p, `UPDATE email_domains SET looked_at = now()`)
	sweep()
	assert.Equal(t, "sent", state(stale))
	require.Len(t, outbox.Sent(), 2)

	// A domain that stops refuses what waits and what is delayed.
	domain("doubted")
	held, waiting := ask(), ask()
	press(held)
	domain("stopped")
	sweep()
	assert.Equal(t, "refused", state(held))
	assert.Equal(t, "refused", state(waiting))
	assert.Zero(t, rows("request"))
	assert.Len(t, outbox.Sent(), 2)

	// What was being handed over by a server that is gone is unclear, and
	// the responsible person is told.
	domain("connected")
	lost := ask()
	execSQL(t, h.p, `UPDATE email_sends SET state = 'sending', state_at = now() - interval '1 hour' WHERE id = $1`, lost)
	sweep()
	assert.Equal(t, "unclear", state(lost))
	assert.Equal(t, 1, rows("request"), "the person decides what becomes of it")
	assert.Equal(t, 7, rows("event"),
		"each that waited told the bot how it ended, and the person of the delayed one its domain stopped")
	assert.Len(t, outbox.Sent(), 2, "nothing is handed over again")

	// So is what the service leaves unknown.
	outbox.Fail = agentemail.ErrUnclear
	unknown := ask()
	press(unknown)
	assert.Equal(t, "unclear", state(unknown))
	assert.Equal(t, 2, rows("request"))
	assert.Equal(t, 8, rows("event"))
}

func TestAgentEmailHTTP_AnAdministratorTakesABounceOffAndSeesAStop(t *testing.T) {
	h := newEmailHTTP(t)
	sends := agentemailpg.NewSends(h.p, keySpace(t, h.p),
		agentemail.SendLimits{Bot: 100, Org: 100, Deployment: 100}, stopAt, time.Now)
	h.api.WithEmailSends(&agentemail.Outbound{
		Sends: sends, Standing: sends, Outbox: outboxmemory.New(), Logger: slog.New(slog.DiscardHandler),
	})
	const removal, domains = "/v1/orgs/acme/email-returns/removal", "/v1/orgs/acme/email-domains"
	h.privateBot("allow", nil)
	remove := func(who string) (int, map[string]any) {
		status, _, got := h.do(who, http.MethodPost, removal, map[string]any{"address": "kim@elsewhere.test"})
		return status, got
	}

	status, got := remove("bob")
	assert.Equal(t, http.StatusForbidden, status, got)
	status, got = remove("bot")
	assert.Equal(t, http.StatusUnauthorized, status, got)
	status, got = remove("ada")
	assert.Equal(t, http.StatusNoContent, status, "one that never came back: %v", got)

	status, _, listed := h.do("ada", http.MethodGet, domains, nil)
	require.Equal(t, http.StatusOK, status, listed)
	assert.NotContains(t, listed, "sendingStopped")
	acme, err := grn.Parse("grn:root/iam/org/acme")
	require.NoError(t, err)
	require.NoError(t, sends.Stop(t.Context(), acme))
	status, _, listed = h.do("ada", http.MethodGet, domains, nil)
	require.Equal(t, http.StatusOK, status, listed)
	assert.Equal(t, true, listed["sendingStopped"])
	for _, who := range []string{"ada", "bot"} {
		status, _, bot := h.do(who, http.MethodGet, strings.TrimSuffix(privateSends, "/sends"), nil)
		require.Equal(t, http.StatusOK, status, bot)
		assert.Equal(t, true, bot["sendingStopped"], who)
	}
}
