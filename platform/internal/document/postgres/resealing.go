package postgres

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botwork"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/document/seal"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/orgevent"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/photo"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/teammail"
	"github.com/garamsh/garam-server/platform/internal/webhook"
	"github.com/garamsh/garam/lib/errorx"
)

// The sealing brings the rows written before it, and those under an
// older space key, under each owner's latest key (ADR-0356 decision 11,
// ADR-0379). It runs in every process that serves the api and takes
// rows other sessions do not hold, so processes share the work, and
// what a row stands under is the row's own, so a stopped one leaves
// nothing to resume.

// form is how a column's plaintext is read as bytes, emptied and
// written back.
type form struct{ read, empty, write string }

// size is the bytes a row counts of a column that is written plaintext.
func (f form) size(plaintext string) string {
	switch f {
	case asText, asBytes:
		return "octet_length(" + plaintext + ")"
	default:
		return "coalesce(octet_length((" + fmt.Sprintf(f.write, plaintext) + ")::text), 0)"
	}
}

var (
	asText  = form{`convert_to(%s, 'UTF8')`, `''`, `convert_from(%s, 'UTF8')`}
	asBytes = form{`%s`, `''`, `%s`}
	asJSON  = form{`convert_to(%s::text, 'UTF8')`, `'{}'`, `convert_from(%s, 'UTF8')::jsonb`}
	// A page without a sheet holds NULL, sealed as JSON's null.
	asSheet = form{`convert_to(coalesce(%s, 'null')::text, 'UTF8')`, `NULL`, `nullif(convert_from(%s, 'UTF8')::jsonb, 'null')`}
	asLinks = form{`convert_to(to_jsonb(%s)::text, 'UTF8')`, `'{}'`, `ARRAY(SELECT jsonb_array_elements_text(convert_from(%s, 'UTF8')::jsonb))`}
)

// asGiven is a column that keeps its plaintext and its sealed values
// itself, by the row's key version, and NULL where there is nothing.
var asGiven = form{read: `%s`}

// column is one sealed column: its plaintext twin's name and what its
// values are bound to.
type column struct {
	name  string
	bound string
	form  form
}

// sealed is the column the sealed values are in.
func (c column) sealed() string {
	if c.form == asGiven {
		return c.name
	}
	return c.name + "_sealed"
}

// table is one table the sealing goes over, t in its statements. The
// statements are put together from these descriptions alone, which is
// why they are not sqlc's: it takes no table or column as a parameter.
type table struct {
	// name is what the rows are counted under.
	name string
	// from is the table and what names its owner, and lock the rows a
	// batch holds. All it will need are among them, and it takes no row
	// another session holds, so it never waits with rows in hand, which
	// a write could be waiting for. They are the rows whose size
	// follows, the count of the page's bytes, and, shared, the page: a
	// row changed twice in one transaction, as that count is, has its
	// foreign key checked, which takes the page's row so.
	from, lock string
	shared     string
	// owner and page are whose key and which page's seals a row, and
	// person whether the owner is one.
	owner, page string
	person      bool
	// key and sub tell a row, and row is what its values are bound to.
	key, sub, row string
	// match finds the row whose key is $1 by the table's own index, where
	// the key is not the column as it stands.
	match   string
	columns []column
	// counted is how many of the columns, the first ones, the row's own
	// size is of, and beside what else it is of.
	counted int
	beside  string
	// resize brings the size kept of a page or a copy the rows of
	// another table belong to up to date.
	resize func(ctx context.Context, q *queries, id pgtype.UUID) error
	// scope is what a row's key is derived for, where it is not a page.
	scope *seal.Scope
	// unnamed is that no log may hold what a row is told by.
	unnamed bool
	// stays is that a row is never in plaintext: Unseal leaves it, and
	// the server before the sealing reads no file of the store.
	stays bool
	// message is that its rows are what people and bots write to one
	// another, which UnsealMessages takes alone.
	message bool
}

func resizeNode(ctx context.Context, q *queries, id pgtype.UUID) error {
	_, err := refreshSize(ctx, q, id)
	return err
}

func resizeCopy(ctx context.Context, q *queries, id pgtype.UUID) error {
	_, err := q.RefreshCopySize(ctx, id)
	return pgxerr.Classify(err, "count a copy's size", nil, nil)
}

// onNode answers the description of a table whose rows belong to a page
// by the column of that name.
func onNode(name, page, key, sub, row string, columns ...column) table {
	return table{
		name: name, from: name + " t JOIN cowork_nodes n ON n.id = t." + page + " JOIN cowork_page_bytes b ON b.node_id = n.id", lock: "t, b", shared: "n",
		owner: "n.org_grn", page: "t." + page, key: key, sub: sub, row: row, columns: columns,
	}
}

// sized is t with a size of its own, of its first counted columns.
func sized(t table, counted int) table {
	t.counted = counted
	return t
}

// resizing is t with rows whose page has a size of them, locked with
// them.
func resizing(t table, lock string, resize func(context.Context, *queries, pgtype.UUID) error) table {
	t.lock, t.shared, t.resize = lock, "", resize
	return t
}

var sealedTables = []table{
	{
		name: "cowork_nodes", from: "cowork_nodes t JOIN cowork_page_bytes b ON b.node_id = t.id", lock: "t, b",
		owner: "t.org_grn", page: "t.id", key: "t.id", sub: "0", row: "''", counted: 4,
		beside: " + coalesce((SELECT coalesce(octet_length(f.data_sealed), octet_length(f.data)) FROM cowork_files f WHERE f.node_id = t.id), 0)",
		columns: []column{
			{"title", colNodeTitle, asText}, {"body", colNodeBody, asText}, {"properties", colNodeProperties, asJSON},
			{"sheet", colNodeSheet, asSheet}, {"links", colNodeLinks, asLinks},
		},
	},
	sized(onNode("cowork_node_versions", "node_id", "t.node_id", "t.version", "t.version::text",
		column{"title", colVersionTitle, asText}, column{"body", colVersionBody, asText},
		column{"properties", colVersionProperties, asJSON}, column{"sheet", colVersionSheet, asSheet},
		column{"name", colVersionName, asGiven},
	), 4),
	onNode("cowork_changes", "node_id", "t.id", "0", "t.id::text",
		column{"note", colChangeNote, asGiven}, column{"was", colChangeWas, asGiven}),
	resizing(onNode("cowork_files", "node_id", "t.node_id", "0", "''",
		column{"media_type", colFileMedia, asText}, column{"data", colFileData, asBytes},
	), "n, t, b", resizeNode),
	// By its own organization: a file has no page until its upload
	// finishes, and its key is to be kept from the start of it.
	{
		name: "cowork_blobs", from: "cowork_blobs t", lock: "t", stays: true,
		owner: "t.org_grn", page: "t.page_id", key: "t.id", sub: "0", row: "t.id::text",
		columns: []column{{"file_key", colBlobKey, asGiven}, {"name", colBlobName, asGiven}, {"media_type", colBlobType, asGiven}},
	},
	onNode("cowork_live_states", "node_id", "t.node_id", "0", "t.revision::text", column{"state", colLiveState, asBytes}),
	onNode("cowork_live_updates", "node_id", "t.node_id", "t.revision", "t.revision::text", column{"data", colLiveUpdate, asBytes}),
	onNode("cowork_live_checkpoints", "node_id", "t.node_id", "t.revision", "t.revision::text", column{"state", colCheckpoint, asGiven}),
	onNode("cowork_comments", "node_id", "t.id", "0", "t.id::text", column{"body", colComment, asText}, column{"place", colPlace, asGiven}),
	{
		name: "cowork_comments", from: "cowork_comments t JOIN cowork_copies c ON c.id = t.copy_id", lock: "c, t",
		owner: "c.owner_grn", person: true, page: "t.copy_id", key: "t.id", sub: "0", row: "t.id::text", resize: resizeCopy,
		columns: []column{{"body", colComment, asText}, {"place", colPlace, asGiven}},
	},
	onNode("cowork_room_messages", "room_id", "t.id", "0", "t.id::text", column{"body", colMessage, asText}),
	onNode("cowork_runs", "node_id", "t.id", "0", "t.id::text", column{"note", colRunNote, asText}),
	onNode("cowork_wakes", "node_id", "t.id", "0", "t.id::text", column{"who", colWakeWho, asText}),
	onNode("cowork_task_moves", "node_id", "t.id", "0", "t.id::text", column{"said", colMoveSaid, asGiven}),
	onNode("cowork_questions", "node_id", "t.id", "0", "t.id::text", column{"said", colQuestionSaid, asGiven}),
	onNode("cowork_answers", "node_id", "t.question_id", "0", "t.question_id::text", column{"said", colAnswerSaid, asGiven}),
	onNode("cowork_errand_questions", "node_id", "t.id", "0", "t.id::text", column{"said", colErrandQuestionSaid, asGiven}),
	onNode("cowork_errand_answers", "node_id", "t.question_id", "0", "t.question_id::text", column{"said", colErrandAnswerSaid, asGiven}),
	{
		name: "cowork_copies", from: "cowork_copies t", lock: "t",
		owner: "t.owner_grn", person: true, page: "t.id", key: "t.id", sub: "0", row: "''", counted: 2,
		beside:  " + coalesce((SELECT sum(coalesce(octet_length(k.body_sealed), octet_length(k.body)) + coalesce(octet_length(k.place), 0)) FROM cowork_comments k WHERE k.copy_id = t.id), 0)",
		columns: []column{{"name", colCopyName, asText}, {"body", colCopyBody, asText}},
	},
	// A chat turn's work (ADR-0418), sealed under its conversation's key.
	// These rows stay: nothing before the sealing reads them.
	{
		name: "bot_chat_works", from: "bot_chat_works t" + ofConversation, lock: "t", stays: true,
		owner: "c.org_grn", page: "x.id", key: "t.turn_id", sub: "0", row: "t.turn_id::text",
		columns: []column{{"name", chat.ColumnWorkName, asGiven}}, scope: &seal.Conversations,
	},
	{
		name: "bot_chat_cards", from: "bot_chat_cards t" + ofConversation, lock: "t", stays: true,
		owner: "c.org_grn", page: "x.id", key: "t.id", sub: "0", row: "t.id::text",
		columns: []column{{"sealed", chat.ColumnCard, asGiven}}, scope: &seal.Conversations,
	},
	{
		name: "bot_chat_steps", from: "bot_chat_steps t" + ofConversation, lock: "t", stays: true,
		owner: "c.org_grn", page: "x.id", key: "t.turn_id", sub: "t.seq", row: "t.turn_id::text || '/' || t.step_id",
		columns: []column{{"words", chat.ColumnStepWords, asGiven}, {"output", chat.ColumnStepOutput, asGiven}},
		scope:   &seal.Conversations,
	},
	// What an organization applied of its skills, which was never in
	// plaintext. A row names its organization, so it is reached when
	// its page is gone.
	{
		name: "org_skill_versions", from: "org_skill_versions t", lock: "t", stays: true,
		owner: "t.org_grn", page: "t.page_id", key: "t.page_id", sub: "t.version", row: "t.version::text",
		columns: []column{{"name", colSkillName, asGiven}, {"summary", colSkillSummary, asGiven}, {"body", colSkillBody, asGiven}},
	},
	// A person's webhooks and the requests that wait at them, which were
	// never in plaintext.
	{
		name: "webhooks", from: "webhooks t JOIN personal_bots b ON b.grn = t.bot_grn", lock: "t", stays: true,
		owner: "b.owner_grn", person: true, page: "t.id", key: "t.id", sub: "0", row: "t.id::text",
		columns: []column{{"secret_sealed", webhook.ColumnSecret, asGiven}}, scope: &seal.Webhooks, unnamed: true,
	},
	{
		name: "webhook_requests", from: "webhook_requests t JOIN webhooks w ON w.id = t.webhook_id JOIN personal_bots b ON b.grn = w.bot_grn", lock: "t", stays: true,
		owner: "b.owner_grn", person: true, page: "t.webhook_id", key: "t.id", sub: "0", row: "t.id::text",
		columns: []column{{"event_sealed", webhook.ColumnEvent, asGiven}, {"body_sealed", webhook.ColumnBody, asGiven}},
		scope:   &seal.Webhooks,
	},
	{
		name: "bot_work_names", from: "bot_work_names t", lock: "t", stays: true,
		owner: "t.owner_grn", person: true, page: "t.row_id", key: "t.row_id", sub: "0",
		// As botwork binds a name: the owner, the bot and the row.
		row:     "t.owner_grn || ' ' || t.bot_grn || ' ' || t.row_id::text",
		columns: []column{{"name_sealed", botwork.ColumnName, asGiven}}, scope: &seal.WorkNames, unnamed: true,
	},
	// The keys browsers seal unsaved writing with (ADR-0440), which were
	// never in plaintext.
	{
		name: "cowork_draft_keys", from: "cowork_draft_keys t", lock: "t", stays: true,
		owner: "t.org_grn", page: "t.id", key: "t.id", sub: "0", row: "t.org_grn || ' ' || t.user_grn",
		columns: []column{{"draft_key", colDraftKey, asGiven}}, scope: &seal.Drafts,
	},
	// The keys people's photos are sealed with (ADR-0457), which were
	// never in plaintext.
	{
		name: "user_photos", from: "user_photos t", lock: "t", stays: true,
		owner: "t.user_grn", person: true, page: "t.id::uuid", key: "t.id::uuid", sub: "0",
		row:     "t.user_grn || ' ' || t.id",
		match:   "t.id = replace($1::uuid::text, '-', '')",
		columns: []column{{"photo_key", photo.ColumnKey, asGiven}}, scope: &seal.Photos, unnamed: true,
	},
	ofMessages("org_messages", "t.sender_grn || ' ' || t.recipient_grn", column{"body", chat.ColumnMessage, asText}),
	ofMessages("org_chat_settings", "''", column{"name", chat.ColumnChatName, asText}),
	ofMail("registered_bot_mail", "bot_grn"),
	ofMail("bot_seat_mail", "seat_grn"),
	{
		name: "team_mail", from: "team_mail t", lock: "t", message: true,
		owner: "t.org_grn", page: "t.id::uuid", key: "t.id::uuid", sub: "0", row: "''",
		match:   "t.id = $1::uuid::text",
		columns: []column{{"body", teammail.ColumnBody, asText}}, scope: &seal.Messages,
	},
	ofMessages("org_mail", "''", column{"subject", orgevent.ColumnSubject, asText}, column{"body", orgevent.ColumnBody, asText}),
	{
		// A completed message has no body and is at version 0.
		name: "messages", from: "(SELECT * FROM messages WHERE completed_at IS NULL) t", lock: "t", message: true,
		owner: "'grn:root/iam/org/' || grn_org(t.recipient_grn)", page: "t.id::uuid", key: "t.id::uuid", sub: "0", row: "''",
		match:   "t.id = replace($1::uuid::text, '-', '')",
		columns: []column{{"body", message.ColumnBody, asText}}, scope: &seal.Messages,
	},
}

// ofMessages answers the description of a table of what people and bots
// write to one another: each row is its organization's, and is sealed
// under a key of its own.
func ofMessages(name, row string, columns ...column) table {
	return table{
		name: name, from: name + " t", lock: "t", owner: "t.org_grn", page: "t.id", key: "t.id", sub: "0", row: row,
		columns: columns, scope: &seal.Messages, message: true,
	}
}

// ofMail answers the description of a table of mail whose address, a
// bot or a seat, is in the column address.
func ofMail(name, address string) table {
	return table{
		name: name, from: name + " t", lock: "t", message: true,
		owner: "'grn:root/iam/org/' || grn_org(t." + address + ")", page: "t.id::uuid", key: "t.id::uuid", sub: "0", row: "''",
		match:   "t.id = $1::uuid::text",
		columns: []column{{"body", registration.ColumnMail, asText}}, scope: &seal.Messages,
	}
}

// ofConversation joins a row that names its turn to the turn's
// organization, c, and to the name of the sender's conversation with the
// bot, x, whose key seals it.
const ofConversation = ` JOIN bot_chat_turns c ON c.id = t.turn_id JOIN org_messages m ON m.id = c.message_id
	JOIN bot_chat_contexts x ON x.org_grn = c.org_grn AND x.bot_grn = c.bot_grn AND x.person_grn = m.sender_grn`

// keyOf derives the key that seals the rows of page, a page's unless t
// says otherwise.
func (t table) keyOf(key seal.SpaceKey, page string) (*seal.Page, error) {
	if t.scope != nil {
		return key.Derive(*t.scope, page)
	}
	return key.Page(page)
}

// sealedRow is one row of a table as a batch reads it, its values plain
// at version 0 and sealed past it.
type sealedRow struct {
	key, page pgtype.UUID
	sub       int64
	row       string
	version   int32
	values    [][]byte
}

// How much one transaction of the sealing takes: rows, and fewer where
// a row holds a whole file.
const (
	sealBatch     = 100
	sealFileBatch = 4
)

func (t table) batch() int {
	if t.name == "cowork_files" {
		return sealFileBatch
	}
	return sealBatch
}

// selection reads a batch of owner's rows under one version, past a
// cursor, and holds them where hold is set.
func (t table) selection(version int32, hold bool) string {
	values := make([]string, len(t.columns))
	for i, c := range t.columns {
		values[i] = "t." + c.sealed()
		if version == 0 {
			values[i] = fmt.Sprintf(c.form.read, "t."+c.name)
		}
	}
	locks := ""
	if hold {
		locks = " FOR NO KEY UPDATE OF " + t.lock + " SKIP LOCKED"
		if t.shared != "" {
			locks += " FOR KEY SHARE OF " + t.shared + " SKIP LOCKED"
		}
	}
	// The version is written out: the index over the rows at 0 serves
	// a statement that names it.
	return fmt.Sprintf(`SELECT %s, (%s)::bigint, %s, %s, %s FROM %s
WHERE %s = $1 AND t.key_version = %d AND (%s, (%s)::bigint) > ($2::uuid, $3::bigint)
ORDER BY 1, 2 LIMIT $4%s`,
		t.key, t.sub, t.page, t.row, strings.Join(values, ", "), t.from,
		t.owner, version, t.key, t.sub, locks)
}

// change writes a row's values, sealed or plain at version 0, with the
// size the row keeps of them. It is one statement, so that the row is
// changed once.
func (t table) change(version int32) string {
	set := []string{"key_version = $3"}
	var size []string
	for i, c := range t.columns {
		arg := fmt.Sprintf("$%d", i+4)
		switch {
		case i >= t.counted:
		case version == 0:
			size = append(size, c.form.size(arg+"::bytea"))
		default:
			size = append(size, "octet_length("+arg+"::bytea)")
		}
		switch {
		case c.form == asGiven:
			set = append(set, c.name+" = "+arg)
		case version == 0:
			set = append(set, fmt.Sprintf("%s = "+c.form.write, c.name, arg+"::bytea"), c.sealed()+" = NULL")
		default:
			set = append(set, c.name+" = "+c.form.empty, c.sealed()+" = "+arg)
		}
	}
	if len(size) > 0 {
		set = append(set, "size = "+strings.Join(size, " + ")+t.beside)
	}
	match := t.match
	if match == "" {
		match = t.key + " = $1"
	}
	return fmt.Sprintf("UPDATE %s t SET %s WHERE %s AND (%s)::bigint = $2", t.name, strings.Join(set, ", "), match, t.sub)
}

func (t table) read(ctx context.Context, tx pgx.Tx, owner seal.Owner, version int32, after cursor, hold bool) ([]sealedRow, error) {
	rows, err := tx.Query(ctx, t.selection(version, hold), owner.GRN, after.key, after.sub, t.batch())
	if err != nil {
		return nil, pgxerr.Classify(err, "read rows to seal", nil, nil)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (sealedRow, error) {
		got := sealedRow{version: version, values: make([][]byte, len(t.columns))}
		into := []any{&got.key, &got.sub, &got.page, &got.row}
		for i := range got.values {
			into = append(into, &got.values[i])
		}
		return got, r.Scan(into...)
	})
	return out, pgxerr.Classify(err, "read rows to seal", nil, nil)
}

// nothing says whether a row keeps no value of the column i.
func (t table) nothing(i int, values [][]byte) bool {
	return t.columns[i].form == asGiven && values[i] == nil
}

// open answers a row's values in plaintext.
func (t table) open(ctx context.Context, q *queries, owner seal.Owner, r sealedRow) ([][]byte, error) {
	if t.scope != nil && r.version > 0 {
		return t.openScoped(ctx, q, owner, r)
	}
	out := make([][]byte, len(t.columns))
	for i, c := range t.columns {
		if t.nothing(i, r.values) {
			continue
		}
		held, err := q.open(ctx, owner, uuidString(r.page), r.version,
			value{at: seal.Place{Column: c.bound, Row: r.row}, plain: r.values[i], sealed: r.values[i]})
		if err != nil {
			return nil, err
		}
		out[i] = held[0]
	}
	return out, nil
}

// openScoped is open for the rows of a table with a scope of its own.
func (t table) openScoped(ctx context.Context, q *queries, owner seal.Owner, r sealedRow) ([][]byte, error) {
	key, err := q.spaceKey(ctx, owner, r.version)
	if err != nil {
		return nil, err
	}
	page, err := t.keyOf(key, uuidString(r.page))
	if err != nil {
		return nil, err
	}
	out := make([][]byte, len(t.columns))
	for i, c := range t.columns {
		if t.nothing(i, r.values) {
			continue
		}
		if out[i], err = page.Open(seal.Place{Column: c.bound, Row: r.row}, r.values[i]); err != nil {
			return nil, errorx.Wrap(err, c.bound)
		}
	}
	return out, nil
}

func (t table) logUnopened(ctx context.Context, r sealedRow, err error) {
	id := uuidString(r.key)
	if t.unnamed {
		id = ""
	}
	slog.ErrorContext(ctx, "a sealed row does not open and is left",
		slog.String("table", t.name), slog.String("id", id), slog.String("error", err.Error()))
}

// cursor is the last row a batch took.
type cursor struct {
	key pgtype.UUID
	sub int64
}

// firstRow is before every row.
var firstRow = cursor{key: pgtype.UUID{Valid: true}, sub: -1}

// sealingLock is the advisory lock the sealing's transactions share and
// Unseal takes alone, so that nothing seals what it is unsealing.
const sealingLock int64 = 0x6761_7261_6d02

// errUnsealing stops a pass while the plaintext is written back.
var errUnsealing = errorx.New(errorx.KindFailedPrecondition, "cowork: the rows are being unsealed")

// rewrite brings owner's rows of t under one version to their latest
// key, or to plaintext where plain is set, a batch in a transaction. A
// row that does not open is logged by where it stands and left as it
// is; an error is the owner's keys', or stops every owner's rows. It
// answers how many rows it wrote.
func (s *Store) rewrite(ctx context.Context, t table, owner seal.Owner, version int32, plain bool) (int, error) {
	written, after, full := 0, firstRow, true
	for full {
		batch := 0
		err := s.transact(ctx, "seal "+t.name, func(tx pgx.Tx, q *queries) error {
			batch = 0
			if !plain {
				var free bool
				if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock_shared($1)`, sealingLock).Scan(&free); err != nil {
					return pgxerr.Classify(err, "start sealing", nil, nil)
				}
				if !free {
					return errUnsealing
				}
			}
			// Taken before the rows, as a deletion of an older version
			// waits for it and holds none.
			var key seal.SpaceKey
			if !plain {
				var err error
				if key, err = q.writeKey(ctx, owner); err != nil {
					return err
				}
			}
			if version > 0 {
				if _, err := q.spaceKey(ctx, owner, version); err != nil {
					return err
				}
			}
			rows, err := t.read(ctx, tx, owner, version, after, true)
			if err != nil {
				return err
			}
			resized := map[pgtype.UUID]bool{}
			for _, r := range rows {
				values, err := t.open(ctx, q, owner, r)
				if errorx.IsKind(err, errorx.KindDataLoss) {
					t.logUnopened(ctx, r, err)
					continue
				}
				if err != nil {
					return err
				}
				if err := t.write(ctx, tx, key, r, values); err != nil {
					return err
				}
				batch++
				resized[r.page] = true
			}
			if t.resize != nil {
				for id := range resized {
					if err := t.resize(ctx, q, id); err != nil {
						return err
					}
				}
			}
			if full = len(rows) == t.batch(); full {
				last := rows[len(rows)-1]
				after = cursor{last.key, last.sub}
			}
			return nil
		})
		if err != nil {
			return written, err
		}
		written += batch
	}
	return written, nil
}

// write puts a row's plaintext values back under key, or as they are
// where key is none.
func (t table) write(ctx context.Context, tx pgx.Tx, key seal.SpaceKey, r sealedRow, values [][]byte) error {
	args := []any{r.key, r.sub, key.Version()}
	if key.Version() == 0 {
		for _, v := range values {
			args = append(args, v)
		}
	} else {
		page, err := t.keyOf(key, uuidString(r.page))
		if err != nil {
			return err
		}
		for i, c := range t.columns {
			if t.nothing(i, values) {
				args = append(args, nil)
				continue
			}
			sealed, err := page.Seal(seal.Place{Column: c.bound, Row: r.row}, values[i])
			if err != nil {
				return err
			}
			args = append(args, sealed)
		}
	}
	_, err := tx.Exec(ctx, t.change(key.Version()), args...)
	return pgxerr.Classify(err, "write a row of "+t.name, nil, nil)
}

// owners answers whose rows of t stand where the condition holds of
// their key version, with how many.
func (s *Store) owners(ctx context.Context, t table, condition string) (map[seal.Owner]int64, error) {
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT %s, count(*) FROM %s WHERE t.key_version %s GROUP BY 1`, t.owner, t.from, condition))
	if err != nil {
		return nil, pgxerr.Classify(err, "count rows of "+t.name, nil, nil)
	}
	out := map[seal.Owner]int64{}
	var name string
	var n int64
	_, err = pgx.ForEachRow(rows, []any{&name, &n}, func() error {
		out[seal.Owner{GRN: name, Person: t.person}] = n
		return nil
	})
	return out, pgxerr.Classify(err, "count rows of "+t.name, nil, nil)
}

// Unsealed counts, by table, the rows still in plaintext.
func (s *Store) Unsealed(ctx context.Context) (map[string]int64, error) {
	return s.count(ctx, sealedTables, "= 0")
}

func (s *Store) count(ctx context.Context, tables []table, condition string) (map[string]int64, error) {
	out := map[string]int64{}
	for _, t := range tables {
		if t.stays {
			continue
		}
		by, err := s.owners(ctx, t, condition)
		if err != nil {
			return nil, err
		}
		out[t.name] += 0
		for _, n := range by {
			out[t.name] += n
		}
	}
	return out, nil
}

// SpaceKey is one version of an owner's key as it stands.
type SpaceKey struct {
	Owner   string
	Version int32
	// Latest is whether new writes seal under it.
	Latest bool
	// EmptiedAt is since when no row is under an older version.
	EmptiedAt *time.Time

	owner   seal.Owner
	wrapped string
}

// SpaceKeys lists every version of every owner's key.
func (s *Store) SpaceKeys(ctx context.Context) ([]SpaceKey, error) {
	return listSpaceKeys(ctx, s.reads())
}

func listSpaceKeys(ctx context.Context, q *queries) ([]SpaceKey, error) {
	rows, err := q.AllSpaceKeys(ctx)
	if err != nil {
		return nil, pgxerr.Classify(err, "list the space keys", nil, nil)
	}
	out := make([]SpaceKey, len(rows))
	for i, r := range rows {
		out[i] = SpaceKey{
			Owner: r.OwnerGrn, Version: r.Version, Latest: i == 0 || rows[i-1].OwnerGrn != r.OwnerGrn,
			owner: seal.Owner{GRN: r.OwnerGrn, Person: r.Person}, wrapped: r.Wrapped,
		}
		if r.EmptiedAt.Valid {
			at := r.EmptiedAt.Time
			out[i].EmptiedAt = &at
		}
	}
	return out, nil
}

// keepEmptied is how long a version no row is under stays, past the
// reads that began before the last row left it.
const keepEmptied = 10 * time.Minute

// Seal is one pass of the sealing: it makes the key of each
// organization without one, seals the plaintext rows, brings the rows
// under an older key to the latest, and deletes the versions left
// without a row. It stops where the root key cannot be used, leaving
// the rows as they are, and goes past an owner whose own keys do not
// open.
func (s *Store) Seal(ctx context.Context) error {
	past := skipped{}
	missing, err := s.reads().OrgsWithoutSpaceKey(ctx)
	if err != nil {
		return pgxerr.Classify(err, "read the organizations without a space key", nil, nil)
	}
	for _, name := range missing {
		owner := seal.Owner{GRN: name}
		if err := s.skip(ctx, past, owner, s.reads().makeSpaceKey(ctx, owner, 1)); err != nil {
			return err
		}
	}
	for _, t := range sealedTables {
		by, err := s.owners(ctx, t, "= 0")
		if err != nil {
			return err
		}
		for owner := range by {
			if past[owner] {
				continue
			}
			_, err := s.rewrite(ctx, t, owner, 0, false)
			if err := s.skip(ctx, past, owner, err); err != nil {
				return err
			}
		}
	}
	keys, err := s.SpaceKeys(ctx)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if k.Latest || past[k.owner] || s.rests(k) {
			continue
		}
		if err := s.skip(ctx, past, k.owner, s.retire(ctx, k)); err != nil {
			return err
		}
	}
	return nil
}

// skipped are the owners a pass goes no further with.
type skipped map[seal.Owner]bool

// skip answers nothing for an error that is owner's alone, which it
// logs and marks in past, and the error where it stops the pass. A root
// key that is gone opens no owner's key, as a broken wrapped key does
// not, and is told from one by whether it still wraps.
func (s *Store) skip(ctx context.Context, past skipped, owner seal.Owner, err error) error {
	switch errorx.KindOf(err) {
	case errorx.KindDataLoss:
		if reach := s.keys.Reach(ctx); reach != nil {
			return reach
		}
	case errorx.KindNotFound, errorx.KindInvalidArgument:
		// The owner was deleted meanwhile, or a row of it is one the
		// table does not take.
	default:
		return err
	}
	past[owner] = true
	slog.ErrorContext(ctx, "the sealing goes past an owner", slog.String("owner", owner.GRN),
		slog.String("kind", errorx.KindOf(err).String()), slog.String("error", err.Error()))
	return nil
}

// rests is whether the older version k needs no look yet: its rows are
// gone and it is kept for the reads that began before, or its last look
// here moved none of those left. Finding a version's rows reads whole
// tables.
func (s *Store) rests(k SpaceKey) bool {
	if k.EmptiedAt != nil {
		return time.Since(*k.EmptiedAt) < keepEmptied
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Now().Before(s.resting[keyNeed{k.owner, k.Version, ""}])
}

// rest puts the next look at k off.
func (s *Store) rest(k SpaceKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resting[keyNeed{k.owner, k.Version, ""}] = time.Now().Add(keepEmptied)
}

// retire brings the rows under an older version to the latest one, and
// deletes the version once none is left and keepEmptied has passed.
func (s *Store) retire(ctx context.Context, k SpaceKey) error {
	moved := 0
	for _, t := range sealedTables {
		if t.person != k.owner.Person {
			continue
		}
		n, err := s.rewrite(ctx, t, k.owner, k.Version, false)
		if err != nil {
			return err
		}
		moved += n
	}
	var left bool
	err := s.transact(ctx, "retire a space key", func(tx pgx.Tx, q *queries) error {
		// Held from here, the version gains no row: a writer that seals
		// under it holds it until what it wrote is seen.
		_, err := q.LockEmptiedSpaceKey(ctx, db.LockEmptiedSpaceKeyParams{
			OwnerGrn: k.Owner, Version: k.Version, KeepSeconds: keepEmptied.Seconds(),
		})
		held := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return pgxerr.Classify(err, "retire a space key", nil, nil)
		}
		if left, err = k.used(ctx, tx); err != nil {
			return err
		}
		if held && !left && moved == 0 {
			return pgxerr.Classify(q.DeleteSpaceKey(ctx, db.DeleteSpaceKeyParams{OwnerGrn: k.Owner, Version: k.Version}), "retire a space key", nil, nil)
		}
		// Rows that came under it since it was emptied begin its time
		// again.
		empty := !left && !held
		return pgxerr.Classify(q.MarkSpaceKeyEmptied(ctx, db.MarkSpaceKeyEmptiedParams{Empty: empty, OwnerGrn: k.Owner, Version: k.Version}),
			"retire a space key", nil, nil)
	})
	if err == nil && left && moved == 0 {
		s.rest(k)
	}
	return err
}

// used is whether a row stands under the version.
func (k SpaceKey) used(ctx context.Context, tx pgx.Tx) (bool, error) {
	for _, t := range sealedTables {
		if t.person != k.owner.Person {
			continue
		}
		var found bool
		if err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE %s = $1 AND t.key_version = $2)`, t.from, t.owner),
			k.Owner, k.Version).Scan(&found); err != nil {
			return false, pgxerr.Classify(err, "count the rows under a space key", nil, nil)
		}
		if found {
			return true, nil
		}
	}
	return false, nil
}

// Rotate gives owner's key its next version, which writes seal under
// from then on and the sealing brings the owner's rows to.
func (s *Store) Rotate(ctx context.Context, k SpaceKey) (int32, error) {
	next := k.Version + 1
	return next, s.reads().makeSpaceKey(ctx, k.owner, next)
}

// Opens answers an error where k's wrapped form does not open.
func (s *Store) Opens(ctx context.Context, k SpaceKey) error {
	_, err := s.keys.Open(ctx, k.owner, k.Version, k.wrapped)
	return err
}

// Rewrap brings k's wrapped form to the root key's latest version.
func (s *Store) Rewrap(ctx context.Context, k SpaceKey) error {
	wrapped, err := s.keys.Rewrap(ctx, k.wrapped)
	if err != nil {
		return err
	}
	_, err = s.reads().RewrapSpaceKey(ctx, db.RewrapSpaceKeyParams{Wrapped: wrapped, OwnerGrn: k.Owner, Version: k.Version, Was: k.wrapped})
	return pgxerr.Classify(err, "rewrap a space key", nil, nil)
}

// unsealPasses is how often Unseal goes over the tables, unsealPause
// apart, for rows a transaction that was ending held or wrote sealed.
const (
	unsealPasses = 5
	unsealPause  = time.Second
)

// Unseal writes every sealed row but a file's back in plaintext, so
// that the server before the sealing can read them (ADR-0356 decision
// 11), and answers
// an error while a row is left sealed. No process may serve the api
// meanwhile: it would go on sealing what it writes, and seal the rest
// again once this returns.
func (s *Store) Unseal(ctx context.Context) error { return s.unseal(ctx, sealedTables) }

// UnsealMessages is Unseal for the rows people and bots write to one
// another alone, for the release that seals the Cowork and not them. No
// process may serve the api or the machines meanwhile.
func (s *Store) UnsealMessages(ctx context.Context) error {
	return s.unseal(ctx, slices.DeleteFunc(slices.Clone(sealedTables), func(t table) bool { return !t.message }))
}

func (s *Store) unseal(ctx context.Context, tables []table) error {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return pgxerr.Classify(err, "unseal", nil, nil)
	}
	// The lock is the connection's, so closing it gives the lock back
	// whatever this ends with.
	held := conn.Hijack()
	defer func() { _ = held.Close(context.WithoutCancel(ctx)) }()
	if _, err := held.Exec(ctx, `SELECT pg_advisory_lock($1)`, sealingLock); err != nil {
		return pgxerr.Classify(err, "unseal", nil, nil)
	}
	keys, err := s.SpaceKeys(ctx)
	if err != nil {
		return err
	}
	for pass := 1; ; pass++ {
		for _, k := range keys {
			for _, t := range tables {
				if t.person != k.owner.Person || t.stays {
					continue
				}
				if _, err := s.rewrite(ctx, t, k.owner, k.Version, true); err != nil {
					// The owner's other versions may open.
					if err := s.skip(ctx, skipped{}, k.owner, err); err != nil {
						return err
					}
					break
				}
			}
		}
		left, err := s.count(ctx, tables, "> 0")
		if err != nil {
			return err
		}
		total := int64(0)
		for _, n := range left {
			total += n
		}
		if total == 0 {
			return nil
		}
		if pass == unsealPasses {
			break
		}
		select {
		case <-ctx.Done():
			return pgxerr.Classify(ctx.Err(), "unseal", nil, nil)
		case <-time.After(unsealPause):
		}
	}
	return errorx.New(errorx.KindFailedPrecondition,
		"cowork: rows are left sealed; stop every process that writes them and see the owners and the rows logged as not opening")
}

// RunSealing makes a pass at once and then every interval until ctx
// ends, and hands report what is left in plaintext after each. Where
// pass is not set it makes none and only reports. Either way it takes
// the tasks sealed before their index was kept into it.
func (s *Store) RunSealing(ctx context.Context, every time.Duration, pass bool, report func(map[string]int64)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	told := false
	for {
		if err := s.takeInTasks(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "the tasks sealed before their index are not all in it, and the next pass goes on", slog.String("error", err.Error()))
		}
		if pass {
			if err := s.Seal(ctx); err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "the sealing of the cowork stopped and goes on at its next pass", slog.String("error", err.Error()))
			}
		}
		left, err := s.Unsealed(ctx)
		if err == nil {
			report(left)
			total := int64(0)
			for _, n := range left {
				total += n
			}
			if total > 0 || !told {
				slog.InfoContext(ctx, "cowork rows left in plaintext", slog.Int64("rows", total), slog.Bool("sealing", pass))
			}
			told = total == 0
		} else if ctx.Err() == nil {
			slog.WarnContext(ctx, "the rows left in plaintext are not counted", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
