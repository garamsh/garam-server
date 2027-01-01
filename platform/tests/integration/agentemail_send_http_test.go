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

func TestAgentEmailHTTP_ABotsOwnCredentialNamesNoRunSoItsSendWaits(t *testing.T) {
	h := newEmailHTTP(t)
	outbox := outboxmemory.New()
	h.api.WithEmailSends(&agentemail.Outbound{
		Sends: agentemailpg.NewSends(h.p, keySpace(t, h.p),
			agentemail.SendLimits{Bot: 1, Org: 100, Deployment: 100}, time.Now),
		Outbox: outbox, Logger: slog.New(slog.DiscardHandler),
	})
	domain := h.connected("acme.example")
	private := registration.NewBotGRN(h.acme, "private")
	execSQL(t, h.p, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version)
		VALUES ($1, $2, 'grn:root/iam/user/ada', 'Reviewer', 'active', 'on_this_pc', 'Reads.', 1)`, private.String(), h.acme.String())
	status, _, on := h.do("ada", http.MethodPut, "/v1/orgs/acme/bots/private/email", map[string]any{
		"on": true, "value": "allow", "version": 0, "responsible": "grn:root/iam/user/ada",
		"address": map[string]any{"name": "reviews", "domain": domain},
	})
	require.Equal(t, http.StatusOK, status, on)
	from := on["addresses"].([]any)[0].(map[string]any)["id"]
	credential, err := registration.NewCredential()
	require.NoError(t, err)
	require.NoError(t, registrationpg.New(h.p, keySpace(t, h.p)).IssueCredential(context.Background(), private, credential.Hash))
	h.tokens["bot"] = credential.Token
	body := func(to ...string) map[string]any {
		return map[string]any{"id": uuid.NewString(), "from": from, "to": to, "subject": "Hello", "text": "in plain words"}
	}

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
