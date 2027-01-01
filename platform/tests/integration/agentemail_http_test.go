package integration_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/memory"
	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	"github.com/garamsh/garam-server/platform/internal/api"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/registration"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
)

// emailHTTP is the browser API with acme's email: ada an owner, bob and
// mo plain members, eve of another organization, and a cluster's bot.
type emailHTTP struct {
	*coworkHTTP
	service *agentemail.Service
	domains *memory.Domains
	dns     *dns
	now     time.Time
	// p reaches the same database without emptying it, as pool does.
	p *pgxpool.Pool
}

const (
	botEmailPath = "/v1/orgs/acme/bots/support/email"
	domainsPath  = "/v1/orgs/acme/email-domains"
)

func newEmailHTTP(t *testing.T) *emailHTTP {
	t.Helper()
	h := &emailHTTP{
		coworkHTTP: newCoworkHTTP(t), domains: memory.New(), now: time.Now(),
		dns: &dns{txt: map[string][]string{}, cnames: map[string]string{}, mx: map[string]string{}},
	}
	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.PrepareConn = orgchange.Prepare })
	h.p = p
	h.service = agentemail.NewService(agentemailpg.New(p), h.domains, h.dns,
		agentemail.Config{Own: "garam.test", MaxPending: 5}, func() time.Time { return h.now })
	h.api.WithAgentEmail(agentemail.NewRecipients(agentemailpg.NewMailboxes(p, keySpace(t, p))), h.service).
		WithRegistrations(registrationpg.New(p, keySpace(t, p))).
		WithBotRuns(botrunpg.New(p)).
		WithBotRecords(botrecordpg.New(p), botpg.New(p, keySpace(t, p)))
	execSQL(t, p, `UPDATE org_members SET role = 'member' WHERE user_grn = 'grn:root/iam/user/bob'`)
	execSQL(t, p, `INSERT INTO bots (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at)
		VALUES ('grn:acme/iam/bot/support', $1, 'ready', 'unknown', now(), now())`, h.acme.String())
	// As the server serves them, with the request's operation recorded.
	served := httptest.NewServer(apigen.HandlerWithOptions(h.api, apigen.StdHTTPServerOptions{
		ErrorHandlerFunc: api.BindingError,
		Middlewares:      []apigen.MiddlewareFunc{api.Deprecations, api.RecordChanges},
	}))
	t.Cleanup(served.Close)
	h.server = served
	return h
}

// connected connects name through the routes and looks until it is
// connected.
func (h *emailHTTP) connected(name string) string {
	h.t.Helper()
	status, _, made := h.do("ada", http.MethodPost, domainsPath, map[string]any{"name": name, "receives": true})
	require.Equal(h.t, http.StatusCreated, status, made)
	id := made["id"].(string)
	d, err := h.service.List(h.t.Context(), h.acme, uuid.Nil, 50)
	require.NoError(h.t, err)
	h.dns.write(d[0])
	h.dns.mx[name] = "inbound.mail.test"
	h.domains.See(name)
	require.NoError(h.t, h.service.Sweep(h.t.Context()))
	return id
}

func turnOnBody(domain string, version int) map[string]any {
	return map[string]any{
		"on": true, "value": "ask", "version": version, "responsible": "grn:root/iam/user/ada",
		"address": map[string]any{"name": "support", "domain": domain},
	}
}

func TestAgentEmailHTTP_DomainsAreAnAdministrators(t *testing.T) {
	h := newEmailHTTP(t)
	id := h.connected("acme.example")
	for _, who := range []string{"bob", "eve"} {
		for _, c := range []struct {
			method, path string
			body         any
		}{
			{http.MethodGet, domainsPath, nil},
			{http.MethodPost, domainsPath, map[string]any{"name": "bob.example", "receives": true}},
			{http.MethodGet, domainsPath + "/" + id, nil},
			{http.MethodDelete, domainsPath + "/" + id, nil},
			{http.MethodPost, domainsPath + "/" + id + "/check", nil},
			{http.MethodGet, "/v1/orgs/acme/unowned-email", nil},
			{http.MethodPut, botEmailPath + "/responsible", map[string]any{"responsible": "grn:root/iam/user/bob"}},
		} {
			status, _, out := h.do(who, c.method, c.path, c.body)
			assert.Equal(t, http.StatusForbidden, status, "%s %s %s: %v", who, c.method, c.path, out)
		}
	}

	status, _, got := h.do("ada", http.MethodGet, domainsPath+"/"+id, nil)
	require.Equal(t, http.StatusOK, status, got)
	assert.Equal(t, "connected", got["state"])
	assert.NotEmpty(t, got["records"])
	status, _, listed := h.do("ada", http.MethodGet, domainsPath, nil)
	require.Equal(t, http.StatusOK, status, listed)
	assert.Len(t, listed["domains"], 1)
	status, _, _ = h.do("ada", http.MethodDelete, "/v1/orgs/other/email-domains/"+id, nil)
	assert.Equal(t, http.StatusForbidden, status)
	status, _, _ = h.do("eve", http.MethodGet, "/v1/orgs/other/email-domains/"+id, nil)
	assert.Equal(t, http.StatusNotFound, status, "another organization's domain is not found")

	status, _, _ = h.do("ada", http.MethodPost, domainsPath+"/"+id+"/check", nil)
	require.Equal(t, http.StatusOK, status)
	status, header, again := h.do("ada", http.MethodPost, domainsPath+"/"+id+"/check", nil)
	assert.Equal(t, http.StatusTooManyRequests, status, again)
	assert.NotEmpty(t, header.Get("Retry-After"))

	status, _, _ = h.do("ada", http.MethodDelete, domainsPath+"/"+id, nil)
	require.Equal(t, http.StatusNoContent, status)
	status, _, got = h.do("ada", http.MethodGet, domainsPath+"/"+id, nil)
	require.Equal(t, http.StatusOK, status, got)
	assert.Equal(t, "ended", got["state"])
}

func TestAgentEmailHTTP_ABotsEmailIsSeenAsFarAsOnesPartInIt(t *testing.T) {
	h := newEmailHTTP(t)
	domain := h.connected("acme.example")

	status, _, off := h.do("ada", http.MethodGet, botEmailPath, nil)
	require.Equal(t, http.StatusOK, status, off)
	assert.Equal(t, true, off["available"])
	assert.Len(t, off["domains"], 1)

	status, _, out := h.do("bob", http.MethodPut, botEmailPath, turnOnBody(domain, 0))
	assert.Equal(t, http.StatusForbidden, status, "one who does not configure the bot: %v", out)
	status, _, on := h.do("ada", http.MethodPut, botEmailPath, turnOnBody(domain, 0))
	require.Equal(t, http.StatusOK, status, on)
	assert.Equal(t, "grn:root/iam/user/ada", on["responsible"].(map[string]any)["grn"])
	assert.Equal(t, "ada", on["responsible"].(map[string]any)["name"])
	assert.Equal(t, true, on["mayRead"])

	status, _, seen := h.do("bob", http.MethodGet, botEmailPath, nil)
	require.Equal(t, http.StatusOK, status, seen)
	assert.Equal(t, true, seen["on"])
	assert.NotNil(t, seen["responsible"])
	for _, kept := range []string{"addresses", "readers", "domains", "version", "value"} {
		assert.NotContains(t, seen, kept, "a member who neither reads nor configures")
	}
	status, _, _ = h.do("eve", http.MethodGet, botEmailPath, nil)
	assert.Equal(t, http.StatusForbidden, status)
	status, _, _ = h.do("ada", http.MethodGet, "/v1/orgs/acme/bots/nobody/email", nil)
	assert.Equal(t, http.StatusNotFound, status)

	// The one who answers for it is gone: an administrator names another.
	execSQL(t, h.p, `DELETE FROM bot_answerers`)
	status, _, unowned := h.do("ada", http.MethodGet, "/v1/orgs/acme/unowned-email", nil)
	require.Equal(t, http.StatusOK, status, unowned)
	require.Len(t, unowned["bots"], 1)
	status, _, named := h.do("ada", http.MethodPut, botEmailPath+"/responsible", map[string]any{"responsible": "grn:root/iam/user/bob"})
	require.Equal(t, http.StatusOK, status, named)
	status, _, again := h.do("ada", http.MethodPut, botEmailPath+"/responsible", map[string]any{"responsible": "grn:root/iam/user/ada"})
	assert.Equal(t, http.StatusConflict, status, "somebody answers already: %v", again)
}

func TestAgentEmailHTTP_ABotReadsItsOwnAndChangesNothing(t *testing.T) {
	h := newEmailHTTP(t)
	domain := h.connected("acme.example")
	status, _, on := h.do("ada", http.MethodPut, botEmailPath, turnOnBody(domain, 0))
	require.Equal(t, http.StatusOK, status, on)

	p := h.p
	private := registration.NewBotGRN(h.acme, "private")
	execSQL(t, p, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version)
		VALUES ($1, $2, 'grn:root/iam/user/ada', 'Reviewer', 'active', 'on_this_pc', 'Reads.', 1)`, private.String(), h.acme.String())
	credential, err := registration.NewCredential()
	require.NoError(t, err)
	require.NoError(t, registrationpg.New(p, keySpace(t, p)).IssueCredential(context.Background(), private, credential.Hash))
	h.tokens["bot"] = credential.Token

	status, _, own := h.do("bot", http.MethodGet, "/v1/orgs/acme/bots/private/email", nil)
	require.Equal(t, http.StatusOK, status, own)
	assert.Equal(t, false, own["on"])
	assert.Equal(t, true, own["available"])
	for _, kept := range []string{"readers", "domains", "version", "responsible"} {
		assert.NotContains(t, own, kept)
	}
	status, _, other := h.do("bot", http.MethodGet, botEmailPath, nil)
	assert.Equal(t, http.StatusNotFound, status, "another bot's: %v", other)
	for _, c := range []struct{ method, path string }{
		{http.MethodPut, "/v1/orgs/acme/bots/private/email"},
		{http.MethodPut, botEmailPath},
		{http.MethodPost, domainsPath},
		{http.MethodGet, domainsPath},
	} {
		status, _, out := h.do("bot", c.method, c.path, turnOnBody(domain, 0))
		assert.Equal(t, http.StatusUnauthorized, status, "%s %s: %v", c.method, c.path, out)
	}
}
