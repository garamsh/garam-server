package integration_test

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/orgchange"
)

// A line of an update holds what doing it backwards needs, of the
// settings and of a team's role at a place, and a line that makes or
// removes a row holds none of it (ADR-0473 decision 10).
func TestOrgChanges_AnUpdateSaysWhatUndoingItNeeds(t *testing.T) {
	ctx := context.Background()
	pool(t)
	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.PrepareConn = orgchange.Prepare })
	requests := 0
	// write is one request's write of table, and answers its line.
	write := func(table, sql string, args ...any) string {
		t.Helper()
		requests++
		id := fmt.Sprintf("values-%d", requests)
		rctx := orgchange.With(ctx, orgchange.Act{Operation: "write", Kind: "organization",
			Tables: []string{table}, Org: "grn:values", Request: id})
		orgchange.By(rctx, orgchange.Person, "grn:someone", "")
		_, err := p.Exec(rctx, sql, args...)
		require.NoError(t, err)
		var line string
		require.NoError(t, p.QueryRow(ctx, `SELECT concat_ws(' > ', coalesce(before::text, '-'), coalesce(after::text, '-'))
			FROM org_changes WHERE request_id = $1`, id).Scan(&line))
		return line
	}
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('grn:values', 'values', now(), now())`)

	assert.Equal(t, `{"errands": true, "documentsDefaultRole": "edit"} > {"errands": false, "documentsDefaultRole": "view"}`,
		write("orgs", `UPDATE orgs SET errands = false, cowork_default_role = 'view', updated_at = now() WHERE grn = 'grn:values'`))
	assert.Equal(t, `- > {"ordersPerMonth": 5, "botHoursPerMonth": 7, "ordersPerPersonPerDay": 6}`,
		write("orgs", `UPDATE orgs SET orders_per_month = 5, orders_per_person_day = 6, bot_hours_per_month = 7 WHERE grn = 'grn:values'`))

	assert.Equal(t, `- > {"name": "Support", "roles": []}`, write("groups", `INSERT INTO groups
		(grn, org_grn, name, contact_grn, roles, policies, created_at, updated_at)
		VALUES ('grn:values/team', 'grn:values', 'Support', 'grn:first', '{}', '{}', now(), now())`))
	assert.Equal(t, `{"contact": "grn:first"} > {"contact": "grn:second"}`,
		write("groups", `UPDATE groups SET contact_grn = 'grn:second' WHERE grn = 'grn:values/team'`))

	assert.Equal(t, `- > {"role": "member", "place": "grn:values"}`, write("group_grants", `INSERT INTO group_grants
		(group_grn, resource_grn, role, granted_by, granted_at)
		VALUES ('grn:values/team', 'grn:values', 'member', 'grn:someone', now())`))
	assert.Equal(t, `{"role": "member", "place": "grn:values"} > {"role": "admin", "place": "grn:values"}`,
		write("group_grants", `UPDATE group_grants SET role = 'admin' WHERE group_grn = 'grn:values/team'`))

	assert.Equal(t, `- > {"name": "Widget"}`, write("products", `INSERT INTO products (id, org_grn, name, manager_grn)
		VALUES ('00000000-0000-0000-0000-00000000000a', 'grn:values', 'Widget', 'grn:someone')`))
	assert.Equal(t, `{"published": false} > {"published": true}`,
		write("products", `UPDATE products SET published = true WHERE org_grn = 'grn:values'`))
	// What a person wrote is not kept.
	assert.Equal(t, `- > -`, write("products", `UPDATE products SET promotion_summary = 'Says what it does.' WHERE org_grn = 'grn:values'`))
}
