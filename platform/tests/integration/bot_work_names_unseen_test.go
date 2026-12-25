package integration_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	auditpg "github.com/garamsh/garam-server/platform/internal/audit/postgres"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/botwork"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/document/seal"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/presence"
	presencepg "github.com/garamsh/garam-server/platform/internal/presence/postgres"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// routes keeps the patterns a handler registers.
type routes struct {
	*http.ServeMux
	patterns []string
}

func (r *routes) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	r.patterns = append(r.patterns, pattern)
	r.ServeMux.HandleFunc(pattern, h)
}

var pathMember = regexp.MustCompile(`\{[^}]*\}`)

// TestBotWorkNames_AreInNoOtherRoutesAnswer holds ADR-0418 decision 11:
// a name is in no answer or error a teammate or an admin of the
// organization is given by any read of the browser API, the streams
// among them, nor in the log, the traces, or a row of any table, the
// audit records among them.
func TestBotWorkNames_AreInNoOtherRoutesAnswer(t *testing.T) {
	ctx := context.Background()
	logged := &lockedBuffer{}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	w := newNamesWorld(t, "namesunseen")
	orgs, registrations := orgpg.New(w.pool), registrationpg.New(w.pool, keySpace(t, w.pool))
	acme := orgRootGRN("namesunseen-org")
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(acme, "namesunseen-org")))
	owner := createPerson(t, w.users, "namesunseen-owner")
	mate := createPerson(t, w.users, "namesunseen-mate")
	admin := createPerson(t, w.users, "namesunseen-admin")
	for who, role := range map[grn.GRN]org.Role{owner: org.RoleMember, mate: org.RoleMember, admin: org.RoleAdmin} {
		require.NoError(t, orgs.AddMember(ctx, org.NewMembership(acme, who, role)))
	}
	asked, err := registrations.Request(ctx, acme, owner, offer)
	require.NoError(t, err)
	_, err = registrations.Approve(ctx, asked.GRN, asked.SoulVersion)
	require.NoError(t, err)

	// The bot's owner sends a name for it and for one of their own.
	sessions := authnpg.NewSessionStore(w.pool)
	tokens := map[grn.GRN]string{}
	for _, who := range []grn.GRN{owner, mate, admin} {
		token, err := authn.NewToken()
		require.NoError(t, err)
		require.NoError(t, sessions.Create(ctx, token, authn.NewSession(who, time.Hour)))
		tokens[who] = token
	}
	held, err := sessions.Get(ctx, tokens[owner])
	require.NoError(t, err)
	w.owner, w.session = owner, held.ID
	own := declarePersonal(t, botrecordpg.New(w.pool), owner, "Helper").GRN
	now := time.Now().UTC()
	first, second := w.named(workOne, botwork.Running), w.named(workTwo, botwork.Running)
	first.Bot, second.Bot = asked.GRN, own
	require.Empty(t, w.say(now, true, nil, first, second))
	require.Equal(t, 2, w.rows())

	mux := &routes{ServeMux: http.NewServeMux()}
	decisions := newCurrentDecisions(w.pool)
	bots := botpg.New(w.pool)
	presences := presencepg.New(w.pool)
	srv := api.NewServer(w.users, orgs, botpg.NewExecutionStore(w.pool), operatorpg.New(w.pool), nil,
		sessions, nil, authnpg.NewPasswordCredentialStore(w.pool), nil, nil, decisions,
		cli.NewAuthorityService(w.pool, decisions),
		api.Config{SessionTTL: time.Hour, TokenURL: "https://machine.garam.test/oauth/token"}).
		WithPolicyRelay(&listedPolicies{}).
		WithCredentialAudit(auditpg.NewCredentialStore(w.pool)).
		WithEventAudit(auditpg.NewEventStore(w.pool)).
		WithRegistrations(registrations).
		WithSeats(seatpg.New(w.pool, keySpace(t, w.pool))).
		WithBotRecords(botrecordpg.New(w.pool), bots).
		WithChat(chatpg.New(w.pool, keySpace(t, w.pool))).
		WithChatWorks(chatpg.NewWorks(w.docs.Scoped(seal.Conversations), slog.Default()),
			10*time.Millisecond, time.Hour, time.Hour).
		WithWorkNames(w.store).
		WithPresence(presences).
		WithPresenceStream(presence.NewBoard(presences, presencepg.NewFeed(w.pool), 10*time.Millisecond), time.Hour, time.Hour).
		WithCowork(w.docs)
	exporter := tracetest.NewInMemoryExporter()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })
	handler := otelhttp.NewHandler(apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{
		BaseRouter: mux, ErrorHandlerFunc: api.BindingError,
	}), "api", otelhttp.WithTracerProvider(provider))

	// read is who's answer to path, a stream's as far as it came.
	read := func(who grn.GRN, path string) (status int, body string) {
		within, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()
		req := httptest.NewRequest(http.MethodGet, path, nil).WithContext(within)
		req.Header.Set("Authorization", "Bearer "+tokens[who])
		rec := httptest.NewRecorder()
		defer func() {
			// A route of a part this server is not given panics.
			if p := recover(); p != nil {
				status, body = http.StatusInternalServerError, fmt.Sprint(p)
			}
		}()
		handler.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}

	answered := map[string]bool{}
	for _, pattern := range mux.patterns {
		method, path, found := strings.Cut(pattern, " ")
		if !found || method != http.MethodGet {
			continue
		}
		for _, bot := range []grn.GRN{asked.GRN, own} {
			filled := pathMember.ReplaceAllStringFunc(path, func(member string) string {
				if member == "{org}" {
					return acme.Identifier
				}
				return bot.Identifier
			}) + "?with=" + bot.String() + "&bot=" + bot.String()
			for _, who := range []grn.GRN{mate, admin} {
				status, body := read(who, filled)
				assert.NotContains(t, body, "CANARY", "%s as %s", filled, who)
				if status == http.StatusOK {
					answered[path] = true
				}
			}
		}
	}
	// The reads that tell of a bot answered, so the search saw them.
	for _, path := range []string{
		"/v1/orgs/{org}/bot-registrations", "/v1/orgs/{org}/bots", "/v1/orgs/{org}/registered-bots",
		"/v1/orgs/{org}/registered-bots/{bot}", "/v1/orgs/{org}/chat", "/v1/orgs/{org}/chat/bots",
		"/v1/orgs/{org}/presence", "/v1/orgs/{org}/presence/stream", "/v1/orgs/{org}/change-events",
	} {
		assert.True(t, answered[path], "%s answered no one", path)
	}

	// The owner's read is the one that answers it.
	status, body := read(owner, "/v1/me/work-names")
	require.Equal(t, http.StatusOK, status, body)
	require.Contains(t, body, workMarked)

	spans := exporter.GetSpans()
	require.NotEmpty(t, spans)
	assert.NotContains(t, fmt.Sprintf("%+v", spans), "CANARY")
	assert.NotContains(t, logged.String(), "CANARY")
	assert.NotContains(t, w.log.String(), "CANARY", "the store's own log")
	assert.Empty(t, found(t, w.pool, workMarked), "no table holds the name, an audit record's among them")
}
