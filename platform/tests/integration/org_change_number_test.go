package integration_test

import (
	"context"
	"os"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/orgchange"
)

// A number drawn before a request's change is written is the number of
// the row that change is then, whether a table's trigger or the server
// records it, so that what names the number names the row (ADR-0473
// decision 9).
func TestOrgChangeNumbers_WhatIsDrawnIsTheRowWrittenNext(t *testing.T) {
	ctx := context.Background()
	pool(t)
	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.PrepareConn = orgchange.Prepare })
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('grn:acme', 'acme', now(), now())`)
	numbers, record := orgchange.Numbers(p), orgchange.Recorder(p)

	request := func(id string) context.Context {
		rctx := orgchange.With(ctx, orgchange.Act{Operation: "createGroup", Org: "grn:acme", Kind: "teams", Tables: []string{"groups"}, Request: id})
		orgchange.By(rctx, orgchange.Person, "grn:someone", "")
		return rctx
	}
	group := func(rctx context.Context, slug string) {
		t.Helper()
		_, err := p.Exec(rctx, `INSERT INTO groups (grn, org_grn, name, roles, policies, created_at, updated_at)
			VALUES ($1, 'grn:acme', $2, '{}', '{}', now(), now())`, "grn:acme/"+slug, slug)
		require.NoError(t, err)
	}
	row := func(rctx context.Context, item string) string {
		t.Helper()
		var id int64
		require.NoError(t, p.QueryRow(rctx, "SELECT id FROM org_changes WHERE item = $1 AND event IS NULL", item).Scan(&id))
		return strconv.FormatInt(id, 10)
	}
	standing := func(rctx context.Context) string {
		t.Helper()
		n, err := numbers.Standing(rctx, "grn:acme")
		require.NoError(t, err)
		return n
	}
	taken := func(rctx context.Context) string {
		t.Helper()
		n, err := numbers.Taken(rctx, "grn:acme")
		require.NoError(t, err)
		return n
	}

	// A table's trigger writes the row.
	byTable := request("r1")
	assert.Empty(t, standing(byTable), "no row yet")
	drawn := taken(byTable)
	require.NotEmpty(t, drawn)
	assert.Equal(t, drawn, taken(byTable), "drawn once")
	// Another row written meanwhile does not get it.
	group(request("other"), "other")
	// Nor does an event of the request's own, which is another line.
	_, err := p.Exec(byTable, `INSERT INTO org_changes (org_grn, event, kind, item, actor_kind)
		VALUES ('grn:acme', 'disconnected', 'connectors', 'mail', 'person')`)
	require.NoError(t, err)
	group(byTable, "first")
	group(byTable, "second")
	assert.Equal(t, drawn, row(byTable, "grn:acme/first"))
	assert.NotEqual(t, drawn, row(byTable, "grn:acme/second"), "the request's next row has a number of its own")
	assert.Equal(t, drawn, standing(byTable))
	assert.Equal(t, drawn, taken(byTable))

	// The server writes the row.
	byServer := request("r2")
	drawn = taken(byServer)
	require.NoError(t, record(byServer, "grn:acme", "apps", "grn:acme/installation"))
	assert.Equal(t, drawn, row(byServer, "grn:acme/installation"))

	// A change that stands is the one named, and none is drawn.
	after := request("r3")
	group(after, "third")
	assert.Equal(t, row(after, "grn:acme/third"), standing(after))
	assert.Equal(t, row(after, "grn:acme/third"), taken(after))

	// A number names a row of one organization's log, so none is
	// answered for what is written in another, standing or drawn.
	elsewhere := func(rctx context.Context) {
		t.Helper()
		for _, ask := range []func(context.Context, string) (string, error){numbers.Standing, numbers.Taken} {
			n, err := ask(rctx, "grn:globex")
			require.NoError(t, err)
			assert.Empty(t, n)
		}
	}
	elsewhere(after)
	unwritten := request("r4")
	elsewhere(unwritten)
	require.NotEmpty(t, taken(unwritten))
	elsewhere(unwritten)

	// garam's own work serves no request and names none.
	assert.Empty(t, taken(orgchange.ByGaram(ctx)))
	assert.Empty(t, standing(ctx))
}
