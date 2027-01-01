package postgres

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/errorx"
)

// errMissing is a row whose key version says it is sealed and whose
// sealed column holds nothing.
var errMissing = errorx.New(errorx.KindDataLoss, "cowork: a sealed value is missing")

// Form is how a column's plaintext is read as bytes, emptied and
// written back.
type Form struct{ read, empty, write string }

// size is the bytes a row counts of a column that is written plaintext.
func (f Form) size(plaintext string) string {
	switch f {
	case AsText, AsBytes:
		return "octet_length(" + plaintext + ")"
	default:
		return "coalesce(octet_length((" + fmt.Sprintf(f.write, plaintext) + ")::text), 0)"
	}
}

var (
	AsText  = Form{`convert_to(%s, 'UTF8')`, `''`, `convert_from(%s, 'UTF8')`}
	AsBytes = Form{`%s`, `''`, `%s`}
	AsJSON  = Form{`convert_to(%s::text, 'UTF8')`, `'{}'`, `convert_from(%s, 'UTF8')::jsonb`}
	// A page without a sheet holds NULL, sealed as JSON's null.
	AsSheet = Form{`convert_to(coalesce(%s, 'null')::text, 'UTF8')`, `NULL`, `nullif(convert_from(%s, 'UTF8')::jsonb, 'null')`}
	// What is declared for a cluster's bot holds NULL once it is sealed.
	AsObject = Form{`convert_to(%s::text, 'UTF8')`, `NULL`, `convert_from(%s, 'UTF8')::jsonb`}
	AsLinks  = Form{`convert_to(to_jsonb(%s)::text, 'UTF8')`, `'{}'`, `ARRAY(SELECT jsonb_array_elements_text(convert_from(%s, 'UTF8')::jsonb))`}
)

// AsGiven is a column that keeps its plaintext and its sealed values
// itself, by the row's key version, and NULL where there is nothing.
var AsGiven = Form{read: `%s`}

// Column is one sealed column of a Table.
type Column struct {
	// Name is the plaintext column's, or the column's own where Form is
	// AsGiven, and Bound what its values are bound to.
	Name  string
	Bound string
	Form  Form
}

// Col is a column of a Table.
func Col(name, bound string, form Form) Column { return Column{Name: name, Bound: bound, Form: form} }

// sealed is the column the sealed values are in.
func (c Column) sealed() string {
	if c.Form == AsGiven {
		return c.Name
	}
	return c.Name + "_sealed"
}

// Table is one table the sealing goes over, t in its statements. The
// statements are put together from these descriptions alone, which is
// why they are not sqlc's: it takes no table or column as a parameter.
type Table struct {
	// Name is what the rows are counted under.
	Name string
	// From is the table and what names its owner, and Lock the rows a
	// batch holds. All it will need are among them, and it takes no row
	// another session holds, so it never waits with rows in hand, which
	// a write could be waiting for. They are the rows whose size
	// follows, the count of the page's bytes, and, shared, the page: a
	// row changed twice in one transaction, as that count is, has its
	// foreign key checked, which takes the page's row so.
	From, Lock string
	Shared     string
	// Owner and Page are whose key and which page's seals a row, and
	// Person whether the owner is one.
	Owner, Page string
	Person      bool
	// Key and Sub tell a row, and Row is what its values are bound to.
	Key, Sub, Row string
	// TextKey is that Key and Page are text and not UUIDs.
	TextKey bool
	// Match finds the row whose key is $1 by the table's own index, where
	// the key is not the column as it stands.
	Match   string
	Columns []Column
	// Counted is how many of the columns, the first ones, the row's own
	// size is of, and Beside what else it is of.
	Counted int
	Beside  string
	// Resize brings the size kept of a page or a copy the rows of
	// another table belong to up to date.
	Resize func(ctx context.Context, tx pgx.Tx, id pgtype.UUID) error
	// Scope is what a row's key is derived for, where it is not a page.
	Scope *seal.Scope
	// Unnamed is that no log may hold what a row is told by.
	Unnamed bool
	// Stays is that a row is never in plaintext: Unseal leaves it, and
	// the server before the sealing reads no file of the store.
	Stays bool
	// NeverPlain is that the schema refuses a plaintext row, so none is
	// looked for.
	NeverPlain bool
	// Message is that its rows are what people and bots write to one
	// another, which UnsealMessages takes alone.
	Message bool
	// Word is that its rows are of the scope Words, which UnsealWords
	// takes alone. Those in plaintext are left, and counted apart, until
	// words are written sealed.
	Word bool
	// Settles are statements that settle whose some rows in plaintext
	// are, at most $1 rows each, and are run until they find none before
	// the rows are sealed.
	Settles []string
	// Batch is how many rows one transaction takes, where it is fewer
	// than sealBatch.
	Batch int
}

// ofMessages answers the description of a table of what people and bots
// write to one another: each row is its organization's, and is sealed
// under a key of its own.
func ofMessages(name, row string, columns ...Column) Table {
	return Table{
		Name: name, From: name + " t", Lock: "t", Owner: "t.org_grn", Page: "t.id", Key: "t.id", Sub: "0", Row: row,
		Columns: columns, Scope: &seal.Messages, Message: true,
	}
}

// ofMail answers the description of a table of mail whose address, a
// bot or a seat, is in the column address.
func ofMail(name, address string) Table {
	return Table{
		Name: name, From: name + " t", Lock: "t", Message: true,
		Owner: "'grn:root/iam/org/' || grn_org(t." + address + ")", Page: "t.id::uuid", Key: "t.id::uuid", Sub: "0", Row: "''",
		Match:   "t.id = $1::uuid::text",
		Columns: []Column{{"body", registration.ColumnMail, AsText}}, Scope: &seal.Messages,
	}
}

// ofConversation joins a row that names its turn to the turn's
// organization, c, and to the name of the sender's conversation with the
// bot, x, whose key seals it.
const ofConversation = ` JOIN bot_chat_turns c ON c.id = t.turn_id JOIN org_messages m ON m.id = c.message_id
	JOIN bot_chat_contexts x ON x.org_grn = c.org_grn AND x.bot_grn = c.bot_grn AND x.person_grn = m.sender_grn`

// keyOf derives the key that seals the rows of page, a page's unless t
// says otherwise.
func (t Table) keyOf(key seal.SpaceKey, page string) (*seal.Page, error) {
	if t.Scope != nil {
		return key.Derive(*t.Scope, page)
	}
	return key.Page(page)
}

// sealedRow is one row of a table as a batch reads it, its values plain
// at version 0 and sealed past it.
type sealedRow struct {
	key, page string
	sub       int64
	row       string
	version   int32
	values    [][]byte
}

// How many rows one transaction of the sealing takes.
const sealBatch = 100

func (t Table) batch() int {
	if t.Batch > 0 {
		return t.Batch
	}
	return sealBatch
}

// selection reads a batch of owner's rows under one version, past a
// cursor, and holds them where hold is set.
func (t Table) selection(version int32, hold bool) string {
	values := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		values[i] = "t." + c.sealed()
		if version == 0 {
			values[i] = fmt.Sprintf(c.Form.read, "t."+c.Name)
		}
	}
	keyType := "uuid"
	if t.TextKey {
		keyType = "text"
	}
	locks := ""
	if hold {
		locks = " FOR NO KEY UPDATE OF " + t.Lock + " SKIP LOCKED"
		if t.Shared != "" {
			locks += " FOR KEY SHARE OF " + t.Shared + " SKIP LOCKED"
		}
	}
	// The version is written out: the index over the rows at 0 serves
	// a statement that names it.
	return fmt.Sprintf(`SELECT (%s)::text, (%s)::bigint, (%s)::text, %s, %s FROM %s
WHERE %s = $1 AND t.key_version = %d AND (%s, (%s)::bigint) > ($2::%s, $3::bigint)
ORDER BY %s, (%s)::bigint LIMIT $4%s`,
		t.Key, t.Sub, t.Page, t.Row, strings.Join(values, ", "), t.From,
		t.Owner, version, t.Key, t.Sub, keyType, t.Key, t.Sub, locks)
}

// change writes a row's values, sealed or plain at version 0, with the
// size the row keeps of them. It is one statement, so that the row is
// changed once.
func (t Table) change(version int32) string {
	set := []string{"key_version = $3"}
	var size []string
	for i, c := range t.Columns {
		arg := fmt.Sprintf("$%d", i+4)
		switch {
		case i >= t.Counted:
		case version == 0:
			size = append(size, c.Form.size(arg+"::bytea"))
		default:
			size = append(size, "octet_length("+arg+"::bytea)")
		}
		switch {
		case c.Form == AsGiven:
			set = append(set, c.Name+" = "+arg)
		case version == 0:
			set = append(set, fmt.Sprintf("%s = "+c.Form.write, c.Name, arg+"::bytea"), c.sealed()+" = NULL")
		default:
			set = append(set, c.Name+" = "+c.Form.empty, c.sealed()+" = "+arg)
		}
	}
	if len(size) > 0 {
		set = append(set, "size = "+strings.Join(size, " + ")+t.Beside)
	}
	match := t.Match
	if match == "" {
		match = t.Key + " = $1"
	}
	return fmt.Sprintf("UPDATE %s t SET %s WHERE %s AND (%s)::bigint = $2", t.Name, strings.Join(set, ", "), match, t.Sub)
}

func (t Table) read(ctx context.Context, tx pgx.Tx, owner seal.Owner, version int32, after cursor, hold bool) ([]sealedRow, error) {
	rows, err := tx.Query(ctx, t.selection(version, hold), owner.GRN, after.key, after.sub, t.batch())
	if err != nil {
		return nil, pgxerr.Classify(err, "read rows to seal", nil, nil)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (sealedRow, error) {
		got := sealedRow{version: version, values: make([][]byte, len(t.Columns))}
		into := []any{&got.key, &got.sub, &got.page, &got.row}
		for i := range got.values {
			into = append(into, &got.values[i])
		}
		return got, r.Scan(into...)
	})
	return out, pgxerr.Classify(err, "read rows to seal", nil, nil)
}

// nothing says whether a row keeps no value of the column i.
func (t Table) nothing(i int, values [][]byte) bool {
	return t.Columns[i].Form == AsGiven && values[i] == nil
}

// open answers a row's values in plaintext.
func (t Table) open(ctx context.Context, keys *Keys, owner seal.Owner, r sealedRow) ([][]byte, error) {
	out := make([][]byte, len(t.Columns))
	if r.version == 0 {
		for i := range t.Columns {
			if !t.nothing(i, r.values) {
				out[i] = r.values[i]
			}
		}
		return out, nil
	}
	key, err := keys.Version(ctx, owner, r.version)
	if err != nil {
		return nil, err
	}
	page, err := t.keyOf(key, r.page)
	if err != nil {
		return nil, err
	}
	for i, c := range t.Columns {
		if t.nothing(i, r.values) {
			continue
		}
		where := c.Bound
		if t.Scope == nil {
			where += " of page " + r.page
		}
		if r.values[i] == nil {
			return nil, errorx.Wrap(errMissing, where)
		}
		if out[i], err = page.Open(seal.Place{Column: c.Bound, Row: r.row}, r.values[i]); err != nil {
			return nil, errorx.Wrap(err, where)
		}
	}
	return out, nil
}

func (t Table) logUnopened(ctx context.Context, r sealedRow, err error) {
	id := r.key
	if t.Unnamed {
		id = ""
	}
	slog.ErrorContext(ctx, "a sealed row does not open and is left",
		slog.String("table", t.Name), slog.String("id", id), slog.String("error", err.Error()))
}

// cursor is the last row a batch took.
type cursor struct {
	key string
	sub int64
}

// first is before every row of t.
func (t Table) first() cursor {
	if t.TextKey {
		return cursor{sub: -1}
	}
	return cursor{key: uuid.Nil.String(), sub: -1}
}
