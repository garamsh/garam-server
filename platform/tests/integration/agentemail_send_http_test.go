package integration_test

import (
	"context"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	outboxmemory "github.com/garamsh/garam-server/platform/internal/agentemail/outbox/memory"
	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	"github.com/garamsh/garam-server/platform/internal/registration"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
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
			agentemail.SendLimits{Bot: 1, Org: 100, Deployment: 100}, time.Now),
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
			agentemail.SendLimits{Bot: 100, Org: 100, Deployment: 100}, time.Now),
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
			`SELECT count(*) FROM inbox_rows WHERE of_type = 'email_send'`).Scan(&n))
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
