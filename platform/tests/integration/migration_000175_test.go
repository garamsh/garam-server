package integration_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The IDs of the Cowork fixture of migration 000175, one per case.
const (
	mig175Org      = "grn:root/iam/org/mig175"
	mig175Ada      = "grn:mig175/iam/user/ada"
	mig175Bob      = "grn:mig175/iam/user/bob"
	mig175Memory   = "a0000000-0000-0000-0000-000000000001"
	mig175Trash    = "a0000000-0000-0000-0000-000000000002"
	mig175Projects = "a0000000-0000-0000-0000-000000000003"
	mig175Alpha    = "a0000000-0000-0000-0000-000000000004"
	mig175Sub      = "a0000000-0000-0000-0000-000000000005"
	mig175Deep     = "a0000000-0000-0000-0000-000000000006"
	mig175Standup  = "a0000000-0000-0000-0000-000000000007"
	mig175Ship     = "a0000000-0000-0000-0000-000000000008"
	mig175Plain    = "a0000000-0000-0000-0000-000000000009"
	mig175Room     = "a0000000-0000-0000-0000-00000000000a"
	mig175File     = "a0000000-0000-0000-0000-00000000000b"
	mig175Canvas   = "a0000000-0000-0000-0000-00000000000c"
	mig175Old      = "a0000000-0000-0000-0000-00000000000d"
	mig175Gone     = "a0000000-0000-0000-0000-00000000000e"
	mig175Inner    = "a0000000-0000-0000-0000-00000000000f"
	mig175BotPage  = "a0000000-0000-0000-0000-000000000010"
	mig175Orphan   = "a0000000-0000-0000-0000-000000000011"
	mig175Wake     = "a0000000-0000-0000-0000-000000000012"
)

// TestMigration000175_ReshapesCoworkIntoPagesAndBack applies 000175
// (ADR-0356 decision 11) over a Cowork holding a drawer with a field
// of every kind, a drawer per view, a schedule, to-dos with and
// without runs, the reserved drawers, a trash holding a page and a
// drawer with a page, versions, live state and a wake. Every page's
// parent, title, sheet, values and runs read as the ADR says, nothing
// is sealed, and the way down puts every old row back as it was.
func TestMigration000175_ReshapesCoworkIntoPagesAndBack(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000175_pages")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(171))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	seedMigration000175(t, p)

	nodesBefore, versionsBefore := snapshotCowork175(ctx, t, p)

	require.NoError(t, m.Migrate(175))
	assertReshaped175(ctx, t, p)

	require.NoError(t, m.Migrate(171), "000175 rolls back")
	nodesAfter, versionsAfter := snapshotCowork175(ctx, t, p)
	assert.Equal(t, nodesBefore, nodesAfter, "every node comes back as it was")
	assert.Equal(t, versionsBefore, versionsAfter, "every version comes back as it was")
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_nodes WHERE reserved = 'trash'`), ".trash is back")
	assert.Equal(t, "Old", textAt175(ctx, t, p, `SELECT path FROM cowork_node_versions WHERE node_id = $1 AND kind = 'trash'`, mig175Old),
		"a trash version keeps no place of its own")
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM pg_tables WHERE tablename = 'cowork_runs' AND schemaname = current_schema()`),
		"the runs table goes")
}

func TestMigration000175_DownRefusesWhileARowIsSealed(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000175_sealed")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(171))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	seedMigration000175(t, p)
	require.NoError(t, m.Migrate(175))

	execSQL(t, p, `UPDATE cowork_nodes SET key_version = 1, title = '', title_sealed = '\x01' WHERE id = $1`, mig175Alpha)
	err = m.Migrate(171)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "run garam-server cowork unseal")
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_nodes WHERE title_sealed IS NOT NULL`), "nothing was undone")
}

func seedMigration000175(t *testing.T, p *pgxpool.Pool) {
	t.Helper()
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'mig175', now(), now())`, mig175Org)

	empty := `{"fields": [], "defaultType": "page", "template": "", "view": "list"}`
	projects := `{"fields": [
		{"name": "Notes", "kind": "text"}, {"name": "Cost", "kind": "number"}, {"name": "Start", "kind": "date"},
		{"name": "Owner", "kind": "person"}, {"name": "Stage", "kind": "select", "options": ["Todo", "Doing", "Shipped"]},
		{"name": "Done", "kind": "checkbox"}], "defaultType": "todo", "template": "## Plan", "view": "board"}`
	node := func(id, path, parent, name, typ string, reserved any, body, props string, drawer any, schedule, todo, trashedFrom any, changed string) {
		execSQL(t, p, `INSERT INTO cowork_nodes (id, org_grn, path, parent, name, type, reserved, body, properties, drawer,
				schedule, todo, trashed_from, author_grn, editor_grn, version, size, created_at, changed_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10::jsonb, $11::jsonb, $12::jsonb, $13, $14, $15, 2, 0,
				$16::timestamptz - interval '1 day', $16::timestamptz)`,
			id, mig175Org, path, parent, name, typ, reserved, body, props, drawer, schedule, todo, trashedFrom, mig175Ada, mig175Bob, changed)
	}
	node(mig175Trash, ".trash", "", ".trash", "drawer", "trash", "", `{}`, empty, nil, nil, nil, "2026-12-01T10:00:00Z")
	node(mig175Memory, ".memory", "", ".memory", "drawer", "memory", "", `{}`, empty, nil, nil, nil, "2026-12-01T10:00:00Z")
	node(mig175BotPage, ".memory/Hal", ".memory", "Hal", "page", nil, "remembers", `{}`, nil, nil, nil, nil, "2026-12-01T10:00:00Z")
	node(mig175Projects, "Projects", "", "Projects", "drawer", nil, "", `{}`, projects, nil, nil, nil, "2026-12-02T10:00:00Z")
	node(mig175Alpha, "Projects/Alpha", "Projects", "Alpha", "page", nil, "see [Beta](node:"+mig175Ship+")",
		`{"Notes": "n", "Cost": 12.5, "Start": "2026-12-01", "Owner": "`+mig175Ada+`", "Stage": "Doing", "Done": true, "Gone": "kept"}`,
		nil, nil, nil, nil, "2026-12-03T10:00:00Z")
	node(mig175Orphan, "Projects/Orphan", "Projects", "Orphan", "page", nil, "", `{"Stage": "Cancelled", "Start": "2026-12-01T09:30:00Z"}`,
		nil, nil, nil, nil, "2026-12-03T11:00:00Z")
	node(mig175Sub, "Projects/Sub", "Projects", "Sub", "drawer", nil, "", `{}`,
		`{"fields": [{"name": "Day", "kind": "date"}], "defaultType": "page", "template": "", "view": "calendar"}`, nil, nil, nil, "2026-12-02T11:00:00Z")
	node(mig175Deep, "Projects/Sub/Deep", "Projects/Sub", "Deep", "page", nil, "", `{"Day": "2026-12-05"}`, nil, nil, nil, nil, "2026-12-03T12:00:00Z")
	node(mig175Standup, "Standup", "", "Standup", "schedule", nil, "daily", `{}`, nil,
		`{"start": "2026-12-07T09:00:00Z", "end": "2026-12-07T09:15:00Z", "attendees": ["`+mig175Ada+`", "`+mig175Bob+`"], "room": "`+mig175Room+`"}`,
		nil, nil, "2026-12-03T10:00:00Z")
	node(mig175Room, "Room", "", "Room", "chat_room", nil, "", `{}`, nil, nil, nil, nil, "2026-12-03T10:00:00Z")
	node(mig175Ship, "Projects/Ship", "Projects", "Ship", "todo", nil, "ship it", `{"Notes": "soon"}`, nil, nil,
		`{"assignee": "`+mig175Bob+`", "accountable": "`+mig175Ada+`", "status": "doing", "due": "2026-12-24", "runs": [
			{"bot": "grn:mig175/iam/bot/hal", "at": "2026-12-04T09:00:00Z", "outcome": "failed", "note": "no access"},
			{"bot": "grn:mig175/iam/bot/hal", "at": "2026-12-05T09:00:00Z", "outcome": "done"}]}`, nil, "2026-12-05T09:00:00Z")
	node(mig175Plain, "Plain", "", "Plain", "todo", nil, "", `{}`, nil, nil,
		`{"accountable": "`+mig175Ada+`", "status": "planned", "runs": []}`, nil, "2026-12-03T10:00:00Z")
	node(mig175File, "Projects/logo.png", "Projects", "logo.png", "file", nil, "", `{}`, nil, nil, nil, nil, "2026-12-03T10:00:00Z")
	node(mig175Canvas, "Board", "", "Board", "canvas", nil, "garam-canvas 1\n", `{}`, nil, nil, nil, nil, "2026-12-03T10:00:00Z")
	node(mig175Old, ".trash/Old", ".trash", "Old", "page", nil, "dropped", `{}`, nil, nil, nil, "Projects", "2026-12-06T10:00:00Z")
	node(mig175Gone, ".trash/Gone", ".trash", "Gone", "drawer", nil, "", `{}`,
		`{"fields": [{"name": "Tag", "kind": "text"}], "defaultType": "page", "template": "", "view": "table"}`, nil, nil, "", "2026-12-06T11:00:00Z")
	node(mig175Inner, ".trash/Gone/Inner", ".trash/Gone", "Inner", "page", nil, "inside", `{"Tag": "x"}`, nil, nil, nil, nil, "2026-12-03T10:00:00Z")

	execSQL(t, p, `INSERT INTO cowork_files (node_id, media_type, data) VALUES ($1, 'image/png', '\x89504e47')`, mig175File)

	version := func(id string, v int, kind, path, body, props string, drawer, schedule, todo any, at string) {
		execSQL(t, p, `INSERT INTO cowork_node_versions (node_id, version, kind, path, body, properties, drawer, schedule, todo, editor_grn, size, at)
			VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8::jsonb, $9::jsonb, $10, 0, $11::timestamptz)`,
			id, v, kind, path, body, props, drawer, schedule, todo, mig175Bob, at)
	}
	version(mig175Alpha, 1, "create", "Projects/Alpha", "", `{"Notes": "first"}`, nil, nil, nil, "2026-12-02T10:00:00Z")
	version(mig175Alpha, 2, "edit", "Projects/Alpha", "see", `{"Notes": "n", "Stage": "Doing", "Gone": "kept"}`, nil, nil, nil, "2026-12-03T10:00:00Z")
	version(mig175Projects, 1, "create", "Projects", "", `{}`, projects, nil, nil, "2026-12-02T10:00:00Z")
	version(mig175Ship, 1, "create", "Projects/Ship", "", `{}`, nil, nil,
		`{"accountable": "`+mig175Ada+`", "status": "planned", "runs": []}`, "2026-12-03T10:00:00Z")
	version(mig175Ship, 2, "run", "Projects/Ship", "ship it", `{"Notes": "soon"}`, nil, nil,
		`{"assignee": "`+mig175Bob+`", "accountable": "`+mig175Ada+`", "status": "doing", "due": "2026-12-24", "runs": [
			{"bot": "grn:mig175/iam/bot/hal", "at": "2026-12-04T09:00:00Z", "outcome": "failed", "note": "no access"}]}`, "2026-12-04T09:00:00Z")
	version(mig175Ship, 3, "run", "Projects/Ship", "ship it", `{"Notes": "soon"}`, nil, nil,
		`{"assignee": "`+mig175Bob+`", "accountable": "`+mig175Ada+`", "status": "doing", "due": "2026-12-24", "runs": [
			{"bot": "grn:mig175/iam/bot/hal", "at": "2026-12-04T09:00:00Z", "outcome": "failed", "note": "no access"},
			{"bot": "grn:mig175/iam/bot/hal", "at": "2026-12-05T09:00:00Z", "outcome": "done"}]}`, "2026-12-05T09:00:00Z")
	version(mig175Standup, 1, "create", "Standup", "daily", `{}`, nil,
		`{"start": "2026-12-07T09:00:00Z", "end": "2026-12-07T09:15:00Z", "attendees": ["`+mig175Ada+`", "`+mig175Bob+`"], "room": "`+mig175Room+`"}`,
		nil, "2026-12-03T10:00:00Z")
	version(mig175Old, 1, "create", "Projects/Old", "dropped", `{}`, nil, nil, nil, "2026-12-05T10:00:00Z")
	version(mig175Old, 2, "trash", ".trash/Old", "dropped", `{}`, nil, nil, nil, "2026-12-06T10:00:00Z")

	execSQL(t, p, `INSERT INTO cowork_live_states (node_id, state, revision) VALUES ($1, '\x0102', 1)`, mig175Alpha)
	execSQL(t, p, `INSERT INTO cowork_live_updates (node_id, revision, data, editor_grn) VALUES ($1, 1, '\x03', $2)`, mig175Alpha, mig175Ada)
	execSQL(t, p, `INSERT INTO cowork_wakes (node_id, who, at) VALUES ($1, $2, '2026-12-07T08:55:00Z')`, mig175Standup, mig175Ada)
	execSQL(t, p, `INSERT INTO cowork_pins (node_id, org_grn) VALUES ($1, $2)`, mig175Alpha, mig175Org)
}

// assertReshaped175 reads the pages the fixture became.
func assertReshaped175(ctx context.Context, t *testing.T, p *pgxpool.Pool) {
	t.Helper()
	page := func(id string) map[string]any {
		return jsonAt175(ctx, t, p, `SELECT to_jsonb(n) - 'body' FROM cowork_nodes n WHERE id = $1`, id)
	}

	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM cowork_nodes WHERE reserved = 'trash'`), ".trash is deleted")
	memory := page(mig175Memory)
	assert.Equal(t, "memory", memory["reserved"])
	assert.Nil(t, memory["parent_id"])
	assert.Equal(t, mig175Memory, textAt175(ctx, t, p, `SELECT parent_id::text FROM cowork_nodes WHERE id = $1`, mig175BotPage), "a bot's page stays under .memory")

	projects := page(mig175Projects)
	assert.Equal(t, "page", projects["kind"], "a drawer is a page")
	assert.Nil(t, projects["parent_id"])
	sheet := projects["sheet"].(map[string]any)
	assert.Equal(t, "## Plan", sheet["template"], "its template is kept on the sheet")
	views := sheet["views"].([]any)
	require.Len(t, views, 3)
	assert.Equal(t, "board", views[0].(map[string]any)["layout"], "the view it showed as comes first")
	assert.Equal(t, "status", views[0].(map[string]any)["groupBy"])

	defs := map[string]map[string]any{}
	var order []string
	for _, d := range sheet["properties"].([]any) {
		def := d.(map[string]any)
		defs[def["name"].(string)] = def
		order = append(order, def["name"].(string))
	}
	assert.Equal(t, []string{"Notes", "Cost", "Start", "Owner", "Stage", "Done"}, order, "the fields keep their order")
	for name, kind := range map[string]string{"Notes": "text", "Cost": "number", "Start": "date", "Owner": "person", "Stage": "select", "Done": "checkbox"} {
		assert.Equal(t, kind, defs[name]["kind"], name)
	}
	options := defs["Stage"]["options"].([]any)
	require.Len(t, options, 3)
	doing := options[1].(map[string]any)
	assert.Equal(t, "Doing", doing["name"])

	alpha := page(mig175Alpha)
	assert.Equal(t, mig175Projects, alpha["parent_id"])
	assert.Equal(t, "Alpha", alpha["title"])
	assert.Equal(t, map[string]any{
		defs["Notes"]["id"].(string): "n",
		defs["Cost"]["id"].(string):  12.5,
		defs["Start"]["id"].(string): map[string]any{"start": "2026-12-01"},
		defs["Owner"]["id"].(string): mig175Ada,
		defs["Stage"]["id"].(string): doing["id"],
		defs["Done"]["id"].(string):  true,
		"~Gone":                      "kept",
	}, alpha["properties"], "a value is keyed by its field's ID, a date by its start, a select by its option, and a value of no field stays behind a ~")
	assert.Equal(t, []any{mig175Ship}, alpha["links"], "the node links its body names are kept")

	orphan := page(mig175Orphan)
	assert.Equal(t, map[string]any{
		"~Stage":                     "Cancelled",
		defs["Start"]["id"].(string): map[string]any{"start": "2026-12-01T09:30:00Z"},
	}, orphan["properties"], "a select value that is no option keeps its field's name")

	sub := page(mig175Sub)
	assert.Equal(t, mig175Projects, sub["parent_id"], "a drawer in a drawer is a page under it")
	assert.Equal(t, "calendar", sub["sheet"].(map[string]any)["views"].([]any)[0].(map[string]any)["layout"])
	deep := page(mig175Deep)
	assert.Equal(t, mig175Sub, deep["parent_id"])
	assert.Len(t, deep["properties"], 1)

	// A page's place among its siblings follows the old order by name.
	assert.Equal(t, []string{mig175Alpha, mig175Orphan, mig175Ship, mig175Sub, mig175File},
		idsAt175(ctx, t, p, `SELECT id::text FROM cowork_nodes WHERE parent_id = $1 AND trashed_at IS NULL ORDER BY position COLLATE "C", id`, mig175Projects),
		"Alpha, Orphan, Ship, Sub and logo.png by name, by codepoint")

	standup := page(mig175Standup)
	assert.Equal(t, map[string]any{
		"when":      map[string]any{"start": "2026-12-07T09:00:00Z", "end": "2026-12-07T09:15:00Z"},
		"attendees": []any{mig175Ada, mig175Bob},
		"room":      mig175Room,
	}, standup["properties"], "a schedule's columns are built-in properties")
	assert.Nil(t, standup["parent_id"])

	ship := page(mig175Ship)
	assert.Equal(t, map[string]any{
		"assignee":                   mig175Bob,
		"accountable":                mig175Ada,
		"status":                     "doing",
		"due":                        map[string]any{"start": "2026-12-24"},
		defs["Notes"]["id"].(string): "soon",
	}, ship["properties"], "a to-do's columns are built-in properties beside its field values")
	runs := jsonRowsAt175(ctx, t, p, `SELECT to_jsonb(r) - 'id' - 'node_id' - 'note_sealed' FROM cowork_runs r WHERE node_id = $1 ORDER BY seq`, mig175Ship)
	require.Len(t, runs, 2, "a to-do's runs are rows")
	assert.Equal(t, "failed", runs[0]["outcome"])
	assert.Equal(t, "no access", runs[0]["note"])
	assert.EqualValues(t, 1, runs[0]["seq"])
	assert.Equal(t, "done", runs[1]["outcome"])
	assert.Equal(t, "", runs[1]["note"])
	plain := page(mig175Plain)
	assert.Equal(t, map[string]any{"accountable": mig175Ada, "status": "planned"}, plain["properties"])
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM cowork_runs WHERE node_id = $1`, mig175Plain))

	for _, id := range []string{mig175Room, mig175File, mig175Canvas} {
		assert.Contains(t, []any{"chat_room", "file", "canvas"}, page(id)["kind"], "a body's kind stays")
	}

	// The trash: a page goes back under the drawer it left, the rest
	// of a trashed drawer stays under it, and all are marked.
	old := page(mig175Old)
	assert.Equal(t, mig175Projects, old["parent_id"])
	assert.Equal(t, "2026-12-06T10:00:00Z", old["trashed_at"], "trashed at its last change")
	gone := page(mig175Gone)
	assert.Nil(t, gone["parent_id"], "a page trashed from the top goes under the top")
	assert.Equal(t, "2026-12-06T11:00:00Z", gone["trashed_at"])
	inner := page(mig175Inner)
	assert.Equal(t, mig175Gone, inner["parent_id"])
	assert.Equal(t, "2026-12-06T11:00:00Z", inner["trashed_at"], "what lay under a trashed drawer is trashed with it")
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM cowork_nodes WHERE trashed_at IS NOT NULL AND id NOT IN ($1, $2, $3)`, mig175Old, mig175Gone, mig175Inner))
	assert.Equal(t, map[string]any{}, old["properties"])
	assert.Equal(t, "x", jsonAt175(ctx, t, p, `SELECT to_jsonb(properties) FROM cowork_nodes WHERE id = $1`, mig175Inner)[defKeyOf(ctx, t, p, mig175Gone, "Tag")])

	// Versions are reshaped the same way.
	v2 := jsonAt175(ctx, t, p, `SELECT to_jsonb(v) FROM cowork_node_versions v WHERE node_id = $1 AND version = 2`, mig175Alpha)
	assert.Equal(t, "Alpha", v2["title"])
	assert.Equal(t, mig175Projects, v2["parent_id"], "a version stands under the parent its path named")
	assert.Equal(t, map[string]any{
		defs["Notes"]["id"].(string): "n",
		defs["Stage"]["id"].(string): doing["id"],
		"~Gone":                      "kept",
	}, v2["properties"])
	assert.Nil(t, v2["sheet"])
	versionOfProjects := jsonAt175(ctx, t, p, `SELECT to_jsonb(v) FROM cowork_node_versions v WHERE node_id = $1 AND version = 1`, mig175Projects)
	assert.Equal(t, sheet, versionOfProjects["sheet"], "a drawer's version keeps the sheet its drawer made")
	shipRun := jsonAt175(ctx, t, p, `SELECT to_jsonb(v) FROM cowork_node_versions v WHERE node_id = $1 AND version = 3`, mig175Ship)
	assert.Equal(t, "run", shipRun["kind"])
	assert.Equal(t, "doing", shipRun["properties"].(map[string]any)["status"])
	assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM cowork_node_versions WHERE node_id = $1 AND kind = 'run'`, mig175Ship), "run versions stay")
	oldTrash := jsonAt175(ctx, t, p, `SELECT to_jsonb(v) FROM cowork_node_versions v WHERE node_id = $1 AND version = 2`, mig175Old)
	assert.Nil(t, oldTrash["parent_id"], "a version in .trash stands at the top, .trash being gone")
	assert.Equal(t, "Old", oldTrash["title"])

	// What else a page keeps stays, and nothing is sealed.
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_live_states WHERE node_id = $1 AND state = '\x0102'::bytea`, mig175Alpha))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_live_updates WHERE node_id = $1 AND data = '\x03'::bytea`, mig175Alpha))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_pins WHERE node_id = $1`, mig175Alpha))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_wakes WHERE node_id = $1 AND who = $2 AND id IS NOT NULL`, mig175Standup, mig175Ada))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_files WHERE node_id = $1 AND data = '\x89504e47'::bytea`, mig175File))
	for _, table := range []string{"cowork_nodes", "cowork_node_versions", "cowork_files", "cowork_live_states", "cowork_live_updates", "cowork_wakes", "cowork_runs"} {
		assert.Zero(t, countRows(t, p, `SELECT count(*) FROM `+table+` WHERE key_version <> 0`), table)
	}
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM cowork_nodes WHERE title_sealed IS NOT NULL OR body_sealed IS NOT NULL
		OR properties_sealed IS NOT NULL OR sheet_sealed IS NOT NULL OR links_sealed IS NOT NULL`))
}

// defKeyOf is the property ID of the field named name of the page's
// sheet.
func defKeyOf(ctx context.Context, t *testing.T, p *pgxpool.Pool, page, name string) string {
	t.Helper()
	return textAt175(ctx, t, p, `SELECT d ->> 'id' FROM cowork_nodes n, jsonb_array_elements(n.sheet -> 'properties') d WHERE n.id = $1 AND d ->> 'name' = $2`, page, name)
}

// snapshotCowork175 reads the rows 000175 reshapes as the old model
// kept them, every instant in UTC, apart from the .trash row, which a
// way down makes anew, so only what makes it a .trash is compared. A drawer's default type has no place in the
// pages and comes back "page", so it is read as "page" here.
func snapshotCowork175(ctx context.Context, t *testing.T, p *pgxpool.Pool) (nodes, versions []map[string]any) {
	t.Helper()
	nodes = jsonRowsAt175(ctx, t, p, `SELECT to_jsonb(n) - 'search' FROM cowork_nodes n WHERE reserved IS DISTINCT FROM 'trash' ORDER BY id`)
	versions = jsonRowsAt175(ctx, t, p, `SELECT to_jsonb(v) FROM cowork_node_versions v ORDER BY node_id, version`)
	for _, row := range append(slices.Clone(nodes), versions...) {
		if d, ok := row["drawer"].(map[string]any); ok {
			d["defaultType"] = "page"
		}
	}
	for _, v := range versions {
		if v["kind"] == "trash" {
			delete(v, "path")
		}
	}
	trash := jsonRowsAt175(ctx, t, p, `SELECT jsonb_build_object('path', path, 'parent', parent, 'name', name, 'type', type, 'drawer', drawer) FROM cowork_nodes WHERE reserved = 'trash'`)
	require.Len(t, trash, 1)
	return append(nodes, trash[0]), versions
}

func jsonRowsAt175(ctx context.Context, t *testing.T, p *pgxpool.Pool, query string, args ...any) []map[string]any {
	t.Helper()
	rows, err := p.Query(ctx, query, args...)
	require.NoError(t, err)
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var raw []byte
		require.NoError(t, rows.Scan(&raw))
		var m map[string]any
		require.NoError(t, json.Unmarshal(raw, &m))
		out = append(out, utc175(m).(map[string]any))
	}
	require.NoError(t, rows.Err())
	return out
}

func jsonAt175(ctx context.Context, t *testing.T, p *pgxpool.Pool, query string, args ...any) map[string]any {
	t.Helper()
	rows := jsonRowsAt175(ctx, t, p, query, args...)
	require.Len(t, rows, 1, query)
	return rows[0]
}

func textAt175(ctx context.Context, t *testing.T, p *pgxpool.Pool, query string, args ...any) string {
	t.Helper()
	var s string
	require.NoError(t, p.QueryRow(ctx, query, args...).Scan(&s), query)
	return s
}

func idsAt175(ctx context.Context, t *testing.T, p *pgxpool.Pool, query string, args ...any) []string {
	t.Helper()
	rows, err := p.Query(ctx, query, args...)
	require.NoError(t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		require.NoError(t, rows.Scan(&s))
		out = append(out, s)
	}
	require.NoError(t, rows.Err())
	return out
}

// utc175 writes every instant a document holds in the one form, so two
// renderings of the same time compare equal.
func utc175(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			x[k] = utc175(e)
		}
		return x
	case []any:
		for i, e := range x {
			x[i] = utc175(e)
		}
		return x
	case string:
		if len(x) > 19 && x[4] == '-' && x[10] == 'T' && strings.ContainsAny(x[19:], "Z+") {
			if ts, err := time.Parse(time.RFC3339Nano, x); err == nil {
				return ts.UTC().Format("2006-01-02T15:04:05Z07:00")
			}
		}
	}
	return v
}
