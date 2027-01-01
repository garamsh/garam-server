package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/blob/memory"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	feedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// coworkHTTP is the browser API over the real Cowork store, composed as
// serve composes it, with three people: ada and bob, members of acme,
// and eve, a member of another organization and of none of acme.
type coworkHTTP struct {
	acme    grn.GRN
	t       *testing.T
	server  *httptest.Server
	tokens  map[string]string
	version map[string]int
	store   *documentpg.Store
	// decisions answer what the server asks, so a test says what a
	// person may not do, and orgs keeps the organizations.
	decisions *currentDecisions
	orgs      *orgpg.Store
	// api is the server, for a route a test configures.
	api *api.Server
	// db is the database, for a row no route writes.
	db *pgxpool.Pool
}

func newCoworkHTTP(t *testing.T) *coworkHTTP {
	t.Helper()
	return newCoworkHTTPOver(t, spaceKeys(t))
}

// newCoworkHTTPOver is newCoworkHTTP with its pages sealed by keys.
func newCoworkHTTPOver(t *testing.T, keys *seal.Keyring) *coworkHTTP {
	t.Helper()
	ctx := context.Background()
	p := pool(t)
	truncate(t, p)
	orgs, users := orgpg.New(p), userpg.New(p)
	sessions := authnpg.NewSessionStore(p)
	acme, other := orgRootGRN("acme"), orgRootGRN("other")
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(acme, "acme")))
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(other, "other")))
	asBeforeTheMove(t, p)
	h := &coworkHTTP{t: t, acme: acme, tokens: map[string]string{}, store: documentpg.New(p, yjsEngine(t), keys).WithFiles(filesIn(memory.New()))}
	for name, in := range map[string]grn.GRN{"ada": acme, "bob": acme, "eve": other} {
		who := grn.New(grn.RootOwner, user.ServiceType, name)
		require.NoError(t, users.Create(ctx, user.New(who, name)))
		require.NoError(t, orgs.AddMember(ctx, org.NewMembership(in, who, org.RoleOwner)))
		token, err := authn.NewToken()
		require.NoError(t, err)
		require.NoError(t, sessions.Create(ctx, token, authn.NewSession(who, time.Hour)))
		h.tokens[name] = token
	}
	h.decisions, h.orgs, h.db = newCurrentDecisions(p), orgs, p
	h.api = api.NewServer(users, orgs, botpg.NewExecutionStore(p), operatorpg.New(p), nil,
		sessions, nil, nil, nil, nil, h.decisions,
		cli.NewAuthorityService(p, newCurrentDecisions(p)),
		api.Config{SessionTTL: time.Hour, TokenURL: "https://machine.garam.test/oauth/token"}).
		WithPolicyRelay(&listedPolicies{}).
		WithMemberships(feedpg.NewStore(p)).
		WithCowork(h.store).
		WithSkills(h.store).
		WithService(orgservice.Cowork, h.store).
		WithSeats(seatpg.New(p, keySpace(t, p))).
		WithTasks(taskpg.New(keySpace(t, p).Scoped(seal.Tasks)))
	moves := taskpg.New(keySpace(t, p).Scoped(seal.Tasks))
	h.store.WithNotices(moves).WithTaskMoves(moves)
	handler := apigen.HandlerWithOptions(h.api, apigen.StdHTTPServerOptions{
		ErrorHandlerFunc: api.BindingError,
		Middlewares:      []apigen.MiddlewareFunc{api.WithOutsideWords, api.Deprecations},
	})
	h.server = httptest.NewServer(handler)
	t.Cleanup(h.server.Close)
	return h
}

// do sends body as who and answers the status, the headers and the
// JSON the answer holds.
func (h *coworkHTTP) do(who, method, path string, body any) (int, http.Header, map[string]any) {
	h.t.Helper()
	var in io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		in = bytes.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		require.NoError(h.t, err)
		in = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, h.server.URL+path, in)
	require.NoError(h.t, err)
	req.Header.Set("Authorization", "Bearer "+h.tokens[who])
	if _, bytesBody := body.([]byte); bytesBody {
		req.Header.Set("Content-Type", "application/octet-stream")
	} else if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(h.t, err)
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	require.NoError(h.t, err)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, res.Header, out
}

// page makes a page of kind under the top as ada and answers it.
func (h *coworkHTTP) page(title, kind string) map[string]any {
	h.t.Helper()
	status, _, p := h.do("ada", http.MethodPost, "/v1/orgs/acme/cowork/pages", map[string]any{"title": title, "kind": kind})
	require.Equal(h.t, http.StatusCreated, status, p)
	return p
}

func versionOf(p map[string]any) int {
	v, _ := p["version"].(float64)
	return int(v)
}

// TestCoworkHTTP_NobodyOutsideTheOrganizationReachesAPage holds ADR-0363
// at the HTTP level: a person of no membership of acme, and a member of
// another organization asking with a page of acme, are refused by every
// family of the page operations, and the page is left as it was.
func TestCoworkHTTP_NobodyOutsideTheOrganizationReachesAPage(t *testing.T) {
	h := newCoworkHTTP(t)
	page := h.page("Plans", "page")
	id := page["id"].(string)
	base := "/v1/orgs/acme/cowork/pages"
	calls := []struct {
		name, method, path string
		body               any
	}{
		{"list", http.MethodGet, base, nil},
		{"create", http.MethodPost, base, map[string]any{"title": "Mine"}},
		{"read", http.MethodGet, base + "/" + id, nil},
		{"change", http.MethodPatch, base + "/" + id, map[string]any{"version": 1, "title": "Taken"}},
		{"properties", http.MethodPatch, base + "/" + id + "/properties", map[string]any{"version": 1, "properties": map[string]any{"status": "done"}}},
		{"sheet", http.MethodPut, base + "/" + id + "/sheet", map[string]any{"version": 1, "sheet": map[string]any{"properties": []any{}, "views": []any{}}}},
		{"move", http.MethodPost, base + "/" + id + "/move", map[string]any{}},
		{"trash", http.MethodDelete, base + "/" + id, nil},
		{"restore", http.MethodPost, base + "/" + id + "/restore", nil},
		{"versions", http.MethodGet, base + "/" + id + "/versions", nil},
		{"backlinks", http.MethodGet, base + "/" + id + "/backlinks", nil},
		{"file", http.MethodPut, base + "/" + id + "/file?version=1", []byte("x")},
		{"tree", http.MethodGet, "/v1/orgs/acme/cowork/tree", nil},
		{"legacy read", http.MethodGet, "/v1/orgs/acme/cowork/nodes/" + id, nil},
		{"legacy change", http.MethodPatch, "/v1/orgs/acme/cowork/nodes/" + id, map[string]any{"body": "x"}},
	}
	for _, c := range calls {
		status, _, _ := h.do("eve", c.method, c.path, c.body)
		assert.Equal(t, http.StatusForbidden, status, "an outsider is refused: %s", c.name)
		// Eve asks her own organization about a page of acme.
		other := strings.Replace(c.path, "/orgs/acme/", "/orgs/other/", 1)
		if c.name == "list" || c.name == "create" || c.name == "tree" {
			continue
		}
		status, _, _ = h.do("eve", c.method, other, c.body)
		assert.Equal(t, http.StatusNotFound, status, "another organization's page is not found: %s", c.name)
	}

	status, _, read := h.do("ada", http.MethodGet, base+"/"+id, nil)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, "Plans", read["title"], "nothing an outsider sent changed it")
	assert.Equal(t, versionOf(page), versionOf(read))
}

// TestCoworkHTTP_TwoEditorsFromOneVersionTheSecondIsRefused holds the
// lost-update rule at the HTTP level: a title, values and a file are
// replaced whole, so a write over a version that is not the latest is
// 409, and one that names no version is 400.
func TestCoworkHTTP_TwoEditorsFromOneVersionTheSecondIsRefused(t *testing.T) {
	h := newCoworkHTTP(t)
	base := "/v1/orgs/acme/cowork/pages/"

	page := h.page("Plans", "page")
	id := page["id"].(string)
	v := versionOf(page)
	status, _, first := h.do("ada", http.MethodPatch, base+id, map[string]any{"version": v, "title": "Ada's plans"})
	require.Equal(t, http.StatusOK, status, first)
	status, _, second := h.do("bob", http.MethodPatch, base+id, map[string]any{"version": v, "title": "Bob's plans"})
	assert.Equal(t, http.StatusConflict, status, second)
	status, _, none := h.do("bob", http.MethodPatch, base+id, map[string]any{"title": "Bob's plans"})
	assert.Equal(t, http.StatusBadRequest, status, "a write that names no version: %v", none)
	_, _, read := h.do("ada", http.MethodGet, base+id, nil)
	assert.Equal(t, "Ada's plans", read["title"])

	v = versionOf(read)
	status, _, set := h.do("ada", http.MethodPatch, base+id+"/properties", map[string]any{"version": v, "properties": map[string]any{"status": "done"}})
	require.Equal(t, http.StatusOK, status, set)
	status, _, stale := h.do("bob", http.MethodPatch, base+id+"/properties", map[string]any{"version": v, "properties": map[string]any{"status": "planned"}})
	assert.Equal(t, http.StatusConflict, status, stale)
	status, _, none = h.do("bob", http.MethodPatch, base+id+"/properties", map[string]any{"properties": map[string]any{"status": "planned"}})
	assert.Equal(t, http.StatusBadRequest, status, none)

	file := h.page("notes.txt", "file")
	fv := versionOf(file)
	put := base + file["id"].(string) + "/file?version="
	status, _, stored := h.do("ada", http.MethodPut, put+strconv.Itoa(fv), []byte("one"))
	require.Equal(t, http.StatusOK, status, stored)
	status, _, stale = h.do("bob", http.MethodPut, put+strconv.Itoa(fv), []byte("two"))
	assert.Equal(t, http.StatusConflict, status, stale)
	status, _, none = h.do("bob", http.MethodPut, strings.TrimSuffix(put, "?version="), []byte("two"))
	assert.Equal(t, http.StatusBadRequest, status, none)
}

// TestCoworkHTTP_ADeprecatedNodeAnswersWithItsSunsetAndADrawerSurvivesAnUnchangedPatch
// holds ADR-0363 for the deprecated node operations: each answer carries
// the Deprecation and Sunset headers, and a change that sends back the
// drawer it read keeps the fields, their values and the views the
// drawer cannot say.
func TestCoworkHTTP_ADeprecatedNodeAnswersWithItsSunsetAndADrawerSurvivesAnUnchangedPatch(t *testing.T) {
	h := newCoworkHTTP(t)
	nodes := "/v1/orgs/acme/cowork/nodes"

	status, header, parent := h.do("ada", http.MethodPost, nodes, map[string]any{
		"name": "Tasks", "type": "drawer",
		"drawer": map[string]any{"fields": []any{
			map[string]any{"name": "Owner", "kind": "text"},
			map[string]any{"name": "Size", "kind": "select", "options": []any{"S", "M"}},
		}},
	})
	require.Equal(t, http.StatusCreated, status, parent)
	assert.NotEmpty(t, header.Get("Deprecation"))
	assert.NotEmpty(t, header.Get("Sunset"))
	pid := parent["id"].(string)

	status, _, child := h.do("ada", http.MethodPost, nodes, map[string]any{
		"name": "Write", "parent": "Tasks",
		"properties": map[string]any{"Owner": "ada", "Size": "M"},
	})
	require.Equal(t, http.StatusCreated, status, child)

	_, _, before := h.do("ada", http.MethodGet, "/v1/orgs/acme/cowork/pages/"+pid, nil)
	_, header, read := h.do("ada", http.MethodGet, nodes+"/"+pid, nil)
	assert.NotEmpty(t, header.Get("Deprecation"), "a read of a node is deprecated too")
	assert.NotEmpty(t, header.Get("Sunset"))

	// A change that carries only the drawer it read changes nothing,
	// and is no error.
	status, _, same := h.do("ada", http.MethodPatch, nodes+"/"+pid, map[string]any{
		"drawer": read["drawer"], "version": versionOf(read),
	})
	assert.Equal(t, http.StatusBadRequest, status, "a change that changes nothing is refused: %v", same)

	// One that adds a field keeps the others' IDs, the options and the
	// children's values.
	drawer := read["drawer"].(map[string]any)
	fields := append(drawer["fields"].([]any), map[string]any{"name": "Done", "kind": "checkbox"})
	status, _, changed := h.do("ada", http.MethodPatch, nodes+"/"+pid, map[string]any{
		"drawer": map[string]any{"fields": fields, "view": drawer["view"]}, "version": versionOf(read),
	})
	require.Equal(t, http.StatusOK, status, changed)

	_, _, after := h.do("ada", http.MethodGet, "/v1/orgs/acme/cowork/pages/"+pid, nil)
	was := before["sheet"].(map[string]any)
	now := after["sheet"].(map[string]any)
	assert.Equal(t, was["views"], now["views"], "the views stay as they were")
	for i, p := range was["properties"].([]any) {
		assert.Equal(t, p, now["properties"].([]any)[i], "a field that was there keeps its ID and options")
	}
	assert.Len(t, now["properties"], len(was["properties"].([]any))+1)

	_, _, kept := h.do("ada", http.MethodGet, nodes+"/"+child["id"].(string), nil)
	assert.Equal(t, "ada", kept["properties"].(map[string]any)["Owner"], "the children's values stay")
	assert.Equal(t, "M", kept["properties"].(map[string]any)["Size"])

	// A client that read an older version is refused, whole.
	status, _, stale := h.do("ada", http.MethodPatch, nodes+"/"+pid, map[string]any{
		"drawer": map[string]any{"fields": fields}, "version": versionOf(read),
	})
	assert.Equal(t, http.StatusConflict, status, stale)
}
