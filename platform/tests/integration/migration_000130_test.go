package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration000130_MovesDocumentsIntoCowork applies 000130 over an
// organization holding folders and documents of ADR-0277: a folder
// becomes a drawer at the top and a document a page or a canvas in it,
// each with its id, its versions and its author, a title that is no
// name made one, a name taken made free, and a page's description
// opening its body. The tables of the documents go, and the way down
// puts them back empty while the nodes stay.
func TestMigration000130_MovesDocumentsIntoCowork(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000130_documents")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(129))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)

	org := orgRootGRN("docs").String()
	const ada = "grn:docs/iam/user/ada"
	const bob = "grn:docs/iam/user/bob"
	execSQL(t, p, "INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'docs', now(), now())", org)
	const folder = "11111111-1111-1111-1111-111111111111"
	execSQL(t, p, `INSERT INTO org_document_folders (id, org_grn, name, created_by, created_at)
		VALUES ($1, $2, 'Plans/2026', $3, now() - interval '2 days')`, folder, org, ada)
	const notes = "22222222-2222-2222-2222-222222222222"
	execSQL(t, p, `INSERT INTO org_documents (id, org_grn, folder_id, title, description, format, content, author_grn, editor_grn, version, created_at)
		VALUES ($1, $2, $3, 'Notes', 'What we decided', 'md', 'two', $4, $5, 2, now() - interval '1 day')`, notes, org, folder, ada, bob)
	execSQL(t, p, `INSERT INTO org_document_versions (document_id, version, content, kind, editor_grn)
		VALUES ($1, 1, 'one', 'create', $2), ($1, 2, 'two', 'edit', $3)`, notes, ada, bob)
	const twin = "33333333-3333-3333-3333-333333333333"
	execSQL(t, p, `INSERT INTO org_documents (id, org_grn, folder_id, title, format, content, author_grn, editor_grn)
		VALUES ($1, $2, $3, 'Notes', 'txt', 'again', $4, $4)`, twin, org, folder, ada)
	execSQL(t, p, `INSERT INTO org_document_versions (document_id, version, content, kind, editor_grn)
		VALUES ($1, 1, 'again', 'create', $2)`, twin, ada)
	const board = "44444444-4444-4444-4444-444444444444"
	const canvas = "garam-canvas 1\n# {\"id\":\"p1\",\"name\":\"Plan\"}\n"
	execSQL(t, p, `INSERT INTO org_documents (id, org_grn, title, description, format, content, author_grn, editor_grn)
		VALUES ($1, $2, '.hidden', 'a board', 'canvas', $3, $4, $4)`, board, org, canvas, ada)
	execSQL(t, p, `INSERT INTO org_document_versions (document_id, version, content, kind, editor_grn)
		VALUES ($1, 1, $2, 'create', $3)`, board, canvas, ada)

	require.NoError(t, m.Migrate(130))

	type node struct {
		path, kind, body, author, editor string
		version                          int
	}
	read := func(id string) node {
		var n node
		require.NoError(t, p.QueryRow(ctx, `SELECT path, type, body, author_grn, editor_grn, version FROM cowork_nodes WHERE id = $1`, id).
			Scan(&n.path, &n.kind, &n.body, &n.author, &n.editor, &n.version))
		return n
	}
	assert.Equal(t, node{path: "Plans-2026", kind: "drawer", author: ada, editor: ada, version: 1}, read(folder))
	assert.Equal(t, node{path: "Plans-2026/Notes", kind: "page", body: "What we decided\n\ntwo", author: ada, editor: bob, version: 2}, read(notes))
	assert.Equal(t, node{path: "Plans-2026/Notes (2)", kind: "page", body: "again", author: ada, editor: ada, version: 1}, read(twin))
	assert.Equal(t, node{path: "hidden", kind: "canvas", body: canvas, author: ada, editor: ada, version: 1}, read(board))

	assert.Equal(t, 2, countRows(t, p, "SELECT count(*) FROM cowork_nodes WHERE org_grn = $1 AND reserved IS NOT NULL", org),
		"the trash and the memory are made")
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM cowork_node_versions WHERE node_id = $1 AND version = 1 AND body = 'one' AND editor_grn = $2", notes, ada),
		"the first version reads as it was written")
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM cowork_node_versions WHERE node_id = $1 AND version = 2 AND body = 'What we decided\n\ntwo'", notes),
		"the latest version reads as the body does")
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM cowork_node_versions WHERE node_id = $1 AND kind = 'create'", folder))
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM cowork_nodes WHERE org_grn = $1 AND reserved IS NULL
		AND size <> octet_length(body) + octet_length(properties::text) + coalesce(octet_length(drawer::text), 0)`, org),
		"every size is what its row keeps")
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM pg_tables WHERE tablename LIKE 'org_document%' AND schemaname = current_schema()"))

	require.NoError(t, m.Migrate(129), "000130 rolls back")
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM org_documents"))
	assert.Equal(t, 4, countRows(t, p, "SELECT count(*) FROM cowork_nodes WHERE org_grn = $1 AND reserved IS NULL", org),
		"the nodes stay")
}
