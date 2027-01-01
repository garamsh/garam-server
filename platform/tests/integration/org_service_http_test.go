package integration_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	orgservicepg "github.com/garamsh/garam-server/platform/internal/orgservice/postgres"
	"github.com/garamsh/garam-server/platform/internal/registration"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/spectest"
	"github.com/garamsh/garam-server/platform/internal/user"
	garamapi "github.com/garamsh/garam/api"
	"github.com/garamsh/garam/lib/grn"
)

const acmeServices = "/v1/orgs/acme/services"

// newServiceHTTP is a Cowork harness that keeps the services' switches.
func newServiceHTTP(t *testing.T) *coworkHTTP {
	t.Helper()
	h := newCoworkHTTP(t)
	// The pool the served program has tells the database who acts.
	acting := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.PrepareConn = orgchange.Prepare })
	h.api.WithServices(orgservicepg.New(acting)).
		WithLive(h.store, documentpg.NewFeed(h.db, spaceKeys(t)))
	// What changes an organization is recorded, as the served API has
	// it.
	h.server.Config.Handler = apigen.HandlerWithOptions(h.api, apigen.StdHTTPServerOptions{
		ErrorHandlerFunc: api.BindingError,
		Middlewares:      []apigen.MiddlewareFunc{api.RecordChanges},
	})
	return h
}

// serviceBot is a bot of ada's in acme that asks as "bot".
func (h *coworkHTTP) serviceBot() grn.GRN {
	h.t.Helper()
	bot, _ := h.botOfAda()
	h.api.WithBotRecords(botrecordpg.New(h.db), botpg.New(h.db, keySpace(h.t, h.db))).WithBotRuns(botrunpg.New(h.db))
	credential, err := registration.NewCredential()
	require.NoError(h.t, err)
	require.NoError(h.t, registrationpg.New(h.db, keySpace(h.t, h.db)).IssueCredential(context.Background(), bot, credential.Hash))
	h.tokens["bot"] = credential.Token
	return bot
}

// turnCowork turns acme's Cowork on or off as ada.
func (h *coworkHTTP) turnCowork(on bool) map[string]any {
	h.t.Helper()
	status, _, body := h.do("ada", http.MethodPut, acmeServices, map[string]any{"name": "cowork", "on": on})
	require.Equal(h.t, http.StatusOK, status, body)
	return body["services"].([]any)[0].(map[string]any)
}

func TestOrgService_IsSetByWhoMayUpdateTheOrganizationOnceItsTasksAreMoved(t *testing.T) {
	h := newServiceHTTP(t)
	list := func(who string) map[string]any {
		t.Helper()
		status, _, body := h.do(who, http.MethodGet, acmeServices, nil)
		require.Equal(t, http.StatusOK, status, body)
		return body["services"].([]any)[0].(map[string]any)
	}
	assert.Equal(t, map[string]any{"name": "cowork", "on": true}, list("bob"), "one nobody changed is on")

	off := map[string]any{"name": "cowork", "on": false}
	status, _, body := h.do("ada", http.MethodPut, acmeServices, off)
	assert.Equal(t, http.StatusConflict, status, body)
	assert.Equal(t, "org.tasks_not_moved", body["reason"], body)
	h.moveTasks(true)

	bob := grn.New(grn.RootOwner, user.ServiceType, "bob")
	h.decisions.forbid(bob, org.ActionOrgUpdate)
	status, _, body = h.do("bob", http.MethodPut, acmeServices, off)
	assert.Equal(t, http.StatusForbidden, status, body)
	status, _, body = h.do("eve", http.MethodGet, acmeServices, nil)
	assert.Equal(t, http.StatusForbidden, status, body)
	status, _, body = h.do("ada", http.MethodPut, acmeServices, map[string]any{"name": "mail", "on": false})
	assert.Equal(t, http.StatusBadRequest, status, body)

	said := h.turnCowork(false)
	assert.Equal(t, false, said["on"])
	assert.Equal(t, h.user("ada"), said["changedBy"].(map[string]any)["id"])
	assert.NotEmpty(t, said["changedAt"])
	assert.Equal(t, said, list("bob"))
	var recorded int
	require.NoError(t, h.db.QueryRow(context.Background(),
		`SELECT count(*) FROM org_changes WHERE operation = 'setOrgService' AND actor_grn = $1`,
		h.user("ada")).Scan(&recorded))
	assert.Equal(t, 1, recorded, "the change is recorded")
	// Saying what holds changes nothing.
	assert.Equal(t, said, h.turnCowork(false))
	assert.Equal(t, true, h.turnCowork(true)["on"])
}

// coworkRoutes are the operations of acme's Cowork that answer
// `service.off` while it is off, and those of it that go on.
func coworkRoutes(t *testing.T, bot string) (shut, served []spectest.Operation) {
	t.Helper()
	for _, op := range spectest.Operations(t, garamapi.OpenAPI, map[string]string{"org": "acme", "bot": bot}) {
		path, _, _ := strings.Cut(op.Path, "?")
		rest, ok := strings.CutPrefix(path, "/v1/orgs/acme/")
		if !ok {
			continue
		}
		rest = strings.TrimPrefix(rest, "registered-bots/"+bot+"/")
		rest, ok = strings.CutPrefix(rest, "cowork/")
		if !ok {
			continue
		}
		if strings.HasPrefix(rest, "memory/") || rest == "memory" || strings.HasPrefix(rest, "memory-pages") {
			served = append(served, op)
		} else {
			shut = append(shut, op)
		}
	}
	return shut, served
}

// unserved are the operations this build leaves out of the API.
func unserved(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "api", "oapi-codegen.yaml"))
	require.NoError(t, err)
	var config struct {
		Output struct {
			Exclude []string `yaml:"exclude-operation-ids"`
		} `yaml:"output-options"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &config))
	return config.Output.Exclude
}

// The past of a page of a bot's memory, and its blocks, are served
// while Cowork is off, and those of any other page are not.
func TestOrgService_TheBotsMemoryKeepsItsPastWhileCoworkIsOff(t *testing.T) {
	ctx := context.Background()
	h := newServiceHTTP(t)
	bot := h.serviceBot()
	h.moveTasks(true)
	was, now := "prefers mornings\n", "prefers evenings\n"
	memory, err := h.store.Remember(ctx, h.acme, bot, document.NodeDraft{Title: "Lesson", Body: &was})
	require.NoError(t, err)
	_, err = h.store.ChangeMemory(ctx, h.acme, bot, memory.ID, document.NodeChange{Body: &now, Version: 1})
	require.NoError(t, err)
	page := h.page("Menu", "page")["id"].(string)

	h.turnCowork(false)
	at := "/v1/orgs/acme/cowork/pages/"
	for _, route := range []string{"/blocks", "/versions"} {
		status, _, body := h.do("ada", http.MethodGet, at+memory.ID+route, nil)
		assert.Equal(t, http.StatusOK, status, "%s %v", route, body)
		status, _, body = h.do("ada", http.MethodGet, at+page+route, nil)
		assert.Equal(t, http.StatusForbidden, status, "%s %v", route, body)
		assert.Equal(t, "service.off", body["reason"], route)
		status, _, body = h.do("ada", http.MethodGet, at+uuid.NewString()+route, nil)
		assert.Equal(t, "service.off", body["reason"], "%s of no page: %d", route, status)
	}
	status, _, body := h.do("ada", http.MethodPost, at+memory.ID+"/revert", map[string]any{"version": 1})
	assert.NotEqual(t, "service.off", body["reason"], "%d %v", status, body)
}

func TestOrgService_EveryRouteOfCoworkIsShutWhileItIsOff(t *testing.T) {
	h := newServiceHTTP(t)
	bot := h.serviceBot()
	h.moveTasks(true)
	shut, served := coworkRoutes(t, bot.Identifier)
	require.Greater(t, len(shut), 30)
	require.NotEmpty(t, served)

	call := func(who string, op spectest.Operation) (int, any) {
		t.Helper()
		var body any
		if op.Method != http.MethodGet && op.Method != http.MethodDelete {
			body = map[string]any{}
		}
		status, _, said := h.do(who, op.Method, op.Path, body)
		return status, said["reason"]
	}
	// Who asks: a person, and where a route takes none, the bot.
	asked := func(op spectest.Operation) (int, any) {
		t.Helper()
		status, reason := call("ada", op)
		if status == http.StatusUnauthorized {
			status, reason = call("bot", op)
		}
		return status, reason
	}

	// What answers nothing is one this build does not serve, by name.
	unbuilt := unserved(t)
	h.turnCowork(false)
	for _, op := range shut {
		status, reason := asked(op)
		if slices.Contains(unbuilt, op.ID) {
			assert.Contains(t, []int{http.StatusNotFound, http.StatusMethodNotAllowed}, status, op.ID)
			continue
		}
		assert.Equal(t, "service.off", reason, "%s answered %d", op.ID, status)
		// The bot gets nothing from it either, whoever the route takes.
		status, _ = call("bot", op)
		assert.GreaterOrEqual(t, status, 300, "the bot was answered by %s", op.ID)
	}
	for _, op := range served {
		_, reason := asked(op)
		assert.NotEqual(t, "service.off", reason, op.ID)
	}
	// Who is not of the organization is not told that it is off.
	status, _, body := h.do("eve", http.MethodGet, "/v1/orgs/acme/cowork/pages", nil)
	assert.Equal(t, http.StatusForbidden, status, body)
	assert.NotEqual(t, "service.off", body["reason"])
	// Tasks go on.
	assert.NotEmpty(t, h.task("ada", "Count", "bob")["id"])

	h.turnCowork(true)
	for _, op := range shut {
		if op.Method != http.MethodGet {
			continue
		}
		_, reason := asked(op)
		assert.NotEqual(t, "service.off", reason, op.ID)
	}
}

func TestOrgService_APublicLinkLeadsNowhereWhileCoworkIsOff(t *testing.T) {
	ctx := context.Background()
	h := newServiceHTTP(t)
	h.moveTasks(true)
	status, _, page := h.do("ada", http.MethodPost, "/v1/orgs/acme/cowork/pages", map[string]any{
		"id": uuid.NewString(), "title": "Menu", "kind": "page", "body": "Soup",
	})
	require.Equal(t, http.StatusCreated, status, page)
	status, _, shared := h.do("ada", http.MethodPut, "/v1/orgs/acme/cowork/nodes/"+page["id"].(string)+"/publication", map[string]any{})
	require.Equal(t, http.StatusOK, status, shared)
	var token string
	require.NoError(t, h.db.QueryRow(ctx, `SELECT token FROM cowork_publications`).Scan(&token))
	link := "/v1/published/" + token

	status, _, body := h.do("ada", http.MethodGet, link, nil)
	require.Equal(t, http.StatusOK, status, body)
	h.turnCowork(false)
	status, _, body = h.do("ada", http.MethodGet, link, nil)
	assert.Equal(t, http.StatusNotFound, status, body)
	h.turnCowork(true)
	status, _, body = h.do("ada", http.MethodGet, link, nil)
	assert.Equal(t, http.StatusOK, status, body)
}

func TestOrgService_WhatIsSharedAndListedUnderMeLeavesAnOffOrganizationOut(t *testing.T) {
	h := newServiceHTTP(t)
	h.moveTasks(true)
	page := h.page("Menu", "page")["id"].(string)
	node := "/v1/orgs/acme/cowork/nodes/" + page
	status, _, body := h.do("ada", http.MethodPut, node+"/sharing", map[string]any{
		"shares": []map[string]any{{"recipient": h.user("bob"), "role": "edit"}},
	})
	require.Equal(t, http.StatusOK, status, body)
	status, _, body = h.do("ada", http.MethodPost, "/v1/orgs/acme/cowork/tasks", map[string]any{
		"title": "Sweep", "assignee": h.user("bob"),
	})
	require.Equal(t, http.StatusCreated, status, body)
	status, _, said := h.do("bob", http.MethodPost, node+"/comments", map[string]any{"body": "when?"})
	require.Equal(t, http.StatusCreated, status, said)
	status, _, body = h.do("ada", http.MethodPost, node+"/comments", map[string]any{"body": "now", "thread": said["id"]})
	require.Equal(t, http.StatusCreated, status, body)

	listed := func(path, key string) int {
		t.Helper()
		status, _, body := h.do("bob", http.MethodGet, path, nil)
		require.Equal(t, http.StatusOK, status, body)
		return len(body[key].([]any))
	}
	lists := [][2]string{
		{"/v1/me/cowork/shared", "pages"},
		{"/v1/me/cowork/tasks", "tasks"},
		{"/v1/me/cowork/notices", "notices"},
	}
	for _, l := range lists {
		require.NotZero(t, listed(l[0], l[1]), l[0])
	}
	_, _, body = h.do("bob", http.MethodGet, "/v1/me/cowork/shared", nil)
	shared := "/v1/me/cowork/shared/" + body["pages"].([]any)[0].(map[string]any)["share"].(string)
	opens := []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, shared, nil},
		{http.MethodGet, shared + "/export?format=md", nil},
		{http.MethodPatch, shared, map[string]any{"version": 1, "body": "x"}},
		{http.MethodGet, shared + "/comments", nil},
		{http.MethodPost, shared + "/comments", map[string]any{"body": "noted"}},
	}

	_, _, body = h.do("bob", http.MethodGet, "/v1/me/cowork/notices", nil)
	newest := body["notices"].([]any)[0].(map[string]any)["id"].(string)
	unread := func() float64 {
		t.Helper()
		status, _, body := h.do("bob", http.MethodGet, "/v1/me/cowork/notices", nil)
		require.Equal(t, http.StatusOK, status, body)
		return body["unread"].(float64)
	}
	require.NotZero(t, unread())
	before := unread()

	h.turnCowork(false)
	for _, l := range lists {
		assert.Zero(t, listed(l[0], l[1]), l[0])
	}
	// A mark up to a notice reads nothing bob is not shown.
	status, _, body = h.do("bob", http.MethodPost, "/v1/me/cowork/notices/read", map[string]any{"upTo": newest})
	require.Less(t, status, 300, body)
	for _, o := range opens {
		status, _, body := h.do("bob", o.method, o.path, o.body)
		assert.Equal(t, http.StatusForbidden, status, "%s %s", o.method, o.path)
		assert.Equal(t, "service.off", body["reason"], "%s %s", o.method, o.path)
	}

	h.turnCowork(true)
	for _, l := range lists {
		assert.NotZero(t, listed(l[0], l[1]), l[0])
	}
	assert.Equal(t, before, unread())
	status, _, body = h.do("bob", http.MethodPost, "/v1/me/cowork/notices/read", map[string]any{"upTo": newest})
	require.Less(t, status, 300, body)
	assert.Zero(t, unread(), "the control: it reads them where Cowork is on")
}
