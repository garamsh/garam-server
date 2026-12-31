package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
)

// sealFileBatch is how many rows one transaction of the sealing takes of
// a table whose row holds a whole file.
const sealFileBatch = 4

func resizeNode(ctx context.Context, tx pgx.Tx, id pgtype.UUID) error {
	_, err := refreshSize(ctx, &queries{Queries: db.New(tx)}, id)
	return err
}

func resizeCopy(ctx context.Context, tx pgx.Tx, id pgtype.UUID) error {
	_, err := db.New(tx).RefreshCopySize(ctx, id)
	return pgxerr.Classify(err, "count a copy's size", nil, nil)
}

// onNode answers the description of a table whose rows belong to a page
// by the column of that name.
func onNode(name, page, key, sub, row string, columns ...sealpg.Column) sealpg.Table {
	return sealpg.Table{
		Name: name, From: name + " t JOIN cowork_nodes n ON n.id = t." + page + " JOIN cowork_page_bytes b ON b.node_id = n.id", Lock: "t, b", Shared: "n",
		Owner: "n.org_grn", Page: "t." + page, Key: key, Sub: sub, Row: row, Columns: columns,
	}
}

// sized is t with a size of its own, of its first counted columns.
func sized(t sealpg.Table, counted int) sealpg.Table {
	t.Counted = counted
	return t
}

// resizing is t with rows whose page has a size of them, locked with
// them.
func resizing(t sealpg.Table, lock string, resize func(context.Context, pgx.Tx, pgtype.UUID) error) sealpg.Table {
	t.Lock, t.Shared, t.Resize = lock, "", resize
	return t
}

// batched is t with a batch of its own.
func batched(t sealpg.Table, batch int) sealpg.Table {
	t.Batch = batch
	return t
}

// sealedTables are Cowork's part of what the sealing goes over.
var sealedTables = []sealpg.Table{

	{
		Name: "cowork_nodes", From: "cowork_nodes t JOIN cowork_page_bytes b ON b.node_id = t.id", Lock: "t, b",
		Owner: "t.org_grn", Page: "t.id", Key: "t.id", Sub: "0", Row: "''", Counted: 4,
		Beside: " + coalesce((SELECT coalesce(octet_length(f.data_sealed), octet_length(f.data)) FROM cowork_files f WHERE f.node_id = t.id), 0)",
		Columns: []sealpg.Column{
			sealpg.Col("title", colNodeTitle, sealpg.AsText), sealpg.Col("body", colNodeBody, sealpg.AsText), sealpg.Col("properties", colNodeProperties, sealpg.AsJSON),
			sealpg.Col("sheet", colNodeSheet, sealpg.AsSheet), sealpg.Col("links", colNodeLinks, sealpg.AsLinks),
		},
	},
	sized(onNode("cowork_node_versions", "node_id", "t.node_id", "t.version", "t.version::text",
		sealpg.Col("title", colVersionTitle, sealpg.AsText), sealpg.Col("body", colVersionBody, sealpg.AsText),
		sealpg.Col("properties", colVersionProperties, sealpg.AsJSON), sealpg.Col("sheet", colVersionSheet, sealpg.AsSheet),
		sealpg.Col("name", colVersionName, sealpg.AsGiven),
	), 4),
	onNode("cowork_changes", "node_id", "t.id", "0", "t.id::text",
		sealpg.Col("note", colChangeNote, sealpg.AsGiven), sealpg.Col("was", colChangeWas, sealpg.AsGiven)),
	batched(resizing(onNode("cowork_files", "node_id", "t.node_id", "0", "''",
		sealpg.Col("media_type", colFileMedia, sealpg.AsText), sealpg.Col("data", colFileData, sealpg.AsBytes),
	), "n, t, b", resizeNode), sealFileBatch),
	// By its own organization: a file has no page until its upload
	// finishes, and its key is to be kept from the start of it.
	{
		Name: "cowork_blobs", From: "cowork_blobs t", Lock: "t", Stays: true,
		Owner: "t.org_grn", Page: "t.page_id", Key: "t.id", Sub: "0", Row: "t.id::text",
		Columns: []sealpg.Column{sealpg.Col("file_key", colBlobKey, sealpg.AsGiven), sealpg.Col("name", colBlobName, sealpg.AsGiven), sealpg.Col("media_type", colBlobType, sealpg.AsGiven)},
	},
	onNode("cowork_live_states", "node_id", "t.node_id", "0", "t.revision::text", sealpg.Col("state", colLiveState, sealpg.AsBytes)),
	onNode("cowork_live_updates", "node_id", "t.node_id", "t.revision", "t.revision::text", sealpg.Col("data", colLiveUpdate, sealpg.AsBytes)),
	onNode("cowork_live_checkpoints", "node_id", "t.node_id", "t.revision", "t.revision::text", sealpg.Col("state", colCheckpoint, sealpg.AsGiven)),
	onNode("cowork_comments", "node_id", "t.id", "0", "t.id::text", sealpg.Col("body", colComment, sealpg.AsText), sealpg.Col("place", colPlace, sealpg.AsGiven)),
	{
		Name: "cowork_comments", From: "cowork_comments t JOIN cowork_copies c ON c.id = t.copy_id", Lock: "c, t",
		Owner: "c.owner_grn", Person: true, Page: "t.copy_id", Key: "t.id", Sub: "0", Row: "t.id::text", Resize: resizeCopy,
		Columns: []sealpg.Column{sealpg.Col("body", colComment, sealpg.AsText), sealpg.Col("place", colPlace, sealpg.AsGiven)},
	},
	onNode("cowork_room_messages", "room_id", "t.id", "0", "t.id::text", sealpg.Col("body", colMessage, sealpg.AsText)),
	onNode("cowork_runs", "node_id", "t.id", "0", "t.id::text", sealpg.Col("note", colRunNote, sealpg.AsText)),
	onNode("cowork_wakes", "node_id", "t.id", "0", "t.id::text", sealpg.Col("who", colWakeWho, sealpg.AsText)),
	onNode("cowork_task_moves", "node_id", "t.id", "0", "t.id::text", sealpg.Col("said", colMoveSaid, sealpg.AsGiven)),
	onNode("cowork_questions", "node_id", "t.id", "0", "t.id::text", sealpg.Col("said", colQuestionSaid, sealpg.AsGiven)),
	onNode("cowork_answers", "node_id", "t.question_id", "0", "t.question_id::text", sealpg.Col("said", colAnswerSaid, sealpg.AsGiven)),
	onNode("cowork_errand_questions", "node_id", "t.id", "0", "t.id::text", sealpg.Col("said", colErrandQuestionSaid, sealpg.AsGiven)),
	onNode("cowork_errand_answers", "node_id", "t.question_id", "0", "t.question_id::text", sealpg.Col("said", colErrandAnswerSaid, sealpg.AsGiven)),
	{
		Name: "cowork_copies", From: "cowork_copies t", Lock: "t",
		Owner: "t.owner_grn", Person: true, Page: "t.id", Key: "t.id", Sub: "0", Row: "''", Counted: 2,
		Beside:  " + coalesce((SELECT sum(coalesce(octet_length(k.body_sealed), octet_length(k.body)) + coalesce(octet_length(k.place), 0)) FROM cowork_comments k WHERE k.copy_id = t.id), 0)",
		Columns: []sealpg.Column{sealpg.Col("name", colCopyName, sealpg.AsText), sealpg.Col("body", colCopyBody, sealpg.AsText)},
	},
	// The keys browsers seal unsaved writing with (ADR-0440), which were
	// never in plaintext.
	{
		Name: "cowork_draft_keys", From: "cowork_draft_keys t", Lock: "t", Stays: true,
		Owner: "t.org_grn", Page: "t.id", Key: "t.id", Sub: "0", Row: "t.org_grn || ' ' || t.user_grn",
		Columns: []sealpg.Column{sealpg.Col("draft_key", colDraftKey, sealpg.AsGiven)}, Scope: &seal.Drafts,
	},
}
