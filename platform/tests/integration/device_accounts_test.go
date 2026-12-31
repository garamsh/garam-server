//go:build integration

package integration_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/garamsh/garam-server/platform/internal/api"
	garamapi "github.com/garamsh/garam/api"
	"github.com/garamsh/garam/lib/grn"
)

// Every remote route of the specification is one of remoteRoutes, so
// that the walks over those reach all of them.
func TestDeviceRoutes_AreTheSpecificationsAll(t *testing.T) {
	var doc struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	require.NoError(t, yaml.Unmarshal(garamapi.OpenAPI, &doc))
	stated := 0
	for path, operations := range doc.Paths {
		if path != "/v1/me/remote" && !strings.HasPrefix(path, "/v1/me/remote/") &&
			!strings.HasPrefix(path, "/v1/remote/") {
			continue
		}
		for _, method := range []string{"get", "put", "post", "patch", "delete"} {
			if _, ok := operations[method]; ok {
				stated++
			}
		}
	}
	assert.Equal(t, stated, len(remoteRoutes("x")))
}

// remoteRows counts what the tables of the remote devices hold.
func remoteRows(t *testing.T, r *readerStack) map[string]int {
	t.Helper()
	rows, err := r.s.pool.Query(t.Context(),
		`SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tablename LIKE 'remote\_%'`)
	require.NoError(t, err)
	var tables []string
	for rows.Next() {
		var table string
		require.NoError(t, rows.Scan(&table))
		tables = append(tables, table)
	}
	require.NoError(t, rows.Err())
	require.NotEmpty(t, tables)
	counted := map[string]int{}
	for _, table := range tables {
		counted[table] = countRows(t, r.s.pool, `SELECT count(*) FROM `+table)
	}
	return counted
}

// To an account the routes are not served to they are no routes, even
// where it used them before, and nothing of what it sends is kept.
func TestDeviceRoutes_ToAnAccountNotNamedTheyAreNoRoutes(t *testing.T) {
	r := newReaderStack(t)
	token := r.open(t)
	r.send(t, true)
	eve := grn.New(grn.RootOwner, "user", "eve")
	// What a restart with another setting does.
	r.served.WithRemoteAccounts([]grn.GRN{eve})
	before := remoteRows(t, r)
	missing := func(method string, present func(*http.Request)) string {
		status, body := r.s.call(t, method, "/v1/nothing-here", nil, "", present)
		require.Equal(t, http.StatusNotFound, status)
		return body
	}

	sessions := map[string]person{"an app": r.atPC, "the chat": r.atWeb, "a browser": r.s.another(t),
		"a phone": r.atPhone}
	for _, route := range remoteRoutes(r.pc.object.ID().String()) {
		method, path, _ := strings.Cut(route, " ")
		if path == "/v1/remote/leavings" {
			continue
		}
		who := sessions
		if path == waitingPath {
			who = map[string]person{"a reader token": r.reader(token)}
		}
		for name, p := range who {
			status, body := r.s.call(t, method, path, strings.NewReader("{}"), "application/json", p.present)
			assert.Equal(t, http.StatusNotFound, status, "%s by %s", route, name)
			assert.Equal(t, missing(method, p.present), body, "%s by %s", route, name)
		}
	}
	// A query that cannot be read answers no differently.
	for _, query := range []string{
		"/v1/me/remote/devices?pageSize=x",
		r.entries() + "?after=x", r.entries() + "?pageSize=x",
	} {
		for name, p := range sessions {
			status, body := r.s.call(t, "GET", query, nil, "", p.present)
			assert.Equal(t, http.StatusNotFound, status, "%s by %s", query, name)
			assert.Equal(t, missing("GET", p.present), body, "%s by %s", query, name)
		}
	}
	assert.Equal(t, before, remoteRows(t, r))

	r.served.WithRemoteAccounts(nil)
	r.atPC.do(http.StatusNotFound, "GET", "/v1/me/remote", nil, nil)

	r.served.WithRemoteAccounts([]grn.GRN{eve, r.s.adaGRN})
	r.atWeb.do(http.StatusOK, "GET", "/v1/me/remote/devices", nil, nil)
	assert.Len(t, r.read(t, token), 1)
	r.eve.do(http.StatusOK, "GET", "/v1/me/remote", nil, nil)
	r.atWeb.do(http.StatusBadRequest, "GET", "/v1/me/remote/devices?pageSize=x", nil, nil)
}

// A leaving comes without a session, so one of an account not served
// answers as any does and is not taken.
func TestDeviceRoutes_ALeavingOfAnAccountNotNamedIsNotTaken(t *testing.T) {
	var served *api.Server
	r := newRemoteStackWith(t, func(p *pgxpool.Pool, srv *api.Server) {
		served = srv
		remoteOn(p, srv)
	})
	added, _ := r.list.Newest()
	leave := func() {
		person{t: t, s: r.s}.do(http.StatusNoContent, "POST", "/v1/remote/leavings",
			wireDocument(r.browser.leaving(t, added)), nil)
	}

	served.WithRemoteAccounts(nil)
	leave()
	served.WithRemoteAccounts([]grn.GRN{r.s.adaGRN})
	r.atWeb.do(http.StatusOK, "GET", "/v1/me/remote", nil, nil)

	// Served, the same leaving takes the browser out.
	leave()
	r.atWeb.do(http.StatusUnauthorized, "GET", "/v1/me/remote", nil, nil)
}
