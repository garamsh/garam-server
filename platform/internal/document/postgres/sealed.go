package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/document/seal"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Everything a page stores beside what ADR-0356 decision 7 leaves
// plaintext goes through this file: it is sealed on the way into a row
// and opened on the way out, and no other function of the package names
// a sealed column. A row at key version 0 was written before sealing
// and is read as it stands until the sealing reaches it (resealing.go).

// The columns that hold sealed values, as a value is bound to one.
const (
	colNodeTitle      = "cowork_nodes.title"
	colNodeBody       = "cowork_nodes.body"
	colNodeProperties = "cowork_nodes.properties"
	colNodeSheet      = "cowork_nodes.sheet"
	colNodeLinks      = "cowork_nodes.links"

	colVersionTitle      = "cowork_node_versions.title"
	colVersionBody       = "cowork_node_versions.body"
	colVersionProperties = "cowork_node_versions.properties"
	colVersionSheet      = "cowork_node_versions.sheet"
	colVersionName       = "cowork_node_versions.name"

	colChangeNote = "cowork_changes.note"
	colChangeWas  = "cowork_changes.was"

	colBlobKey  = "cowork_blobs.file_key"
	colBlobName = "cowork_blobs.name"
	colBlobType = "cowork_blobs.media_type"

	colFileMedia  = "cowork_files.media_type"
	colFileData   = "cowork_files.data"
	colLiveState  = "cowork_live_states.state"
	colLiveUpdate = "cowork_live_updates.data"
	colCheckpoint = "cowork_live_checkpoints.state"
	colComment    = "cowork_comments.body"
	colPlace      = "cowork_comments.place"
	colMessage    = "cowork_room_messages.body"
	colRunNote    = "cowork_runs.note"
	colWakeWho    = "cowork_wakes.who"
	colCopyName   = "cowork_copies.name"
	colCopyBody   = "cowork_copies.body"

	colSkillName    = "org_skill_versions.name"
	colSkillSummary = "org_skill_versions.summary"
	colSkillBody    = "org_skill_versions.body"

	colMoveSaid     = "cowork_task_moves.said"
	colQuestionSaid = "cowork_questions.said"
	colAnswerSaid   = "cowork_answers.said"

	colErrandQuestionSaid = "cowork_errand_questions.said"
	colErrandAnswerSaid   = "cowork_errand_answers.said"
)

var (
	// errMissing is a row whose key version says it is sealed and whose
	// sealed column holds nothing.
	errMissing = errorx.New(errorx.KindDataLoss, "cowork: a sealed value is missing")
	// errNoKey is a row sealed under a version its owner no longer has.
	errNoKey = errorx.New(errorx.KindDataLoss, "cowork: the space key a value is sealed under is gone")
	// errText is text the database would not have kept as text.
	errText = errorx.New(errorx.KindInvalidArgument, "cowork: text holds a character that is not kept")
)

// queries are the store's statements, with the keys that seal and open
// what they write and read. One serves one operation, in its
// transaction where it has one, and is not shared between goroutines.
type queries struct {
	*db.Queries
	// t is the operation's transaction, nil outside one.
	t    pgx.Tx
	keys *seal.Keyring
	// wrapped are the space keys read so far, and last the page opened
	// last, whose columns come one after another.
	wrapped map[seal.Owner]map[int32]string
	last    *seal.Page
	lastOf  seal.Owner
	// writes are the keys this transaction holds to write under.
	writes map[seal.Owner]seal.SpaceKey
	// fetched are the keys fetched for a transaction before it began,
	// nil outside one, and missing those it turned out to need beside
	// them (Store.transact).
	fetched map[keyNeed]fetchedKey
	missing []keyNeed
	// errand is the run what is written is made in, nil for every other.
	errand *document.ErrandWord
}

// onErrand is the errand a row that is written names.
func (q *queries) onErrand() pgtype.UUID {
	if q.errand == nil {
		return pgtype.UUID{}
	}
	return mustID(q.errand.ID)
}

// keyNeed is a space key to have the root key open, or to have made
// where its version is 0.
type keyNeed struct {
	owner   seal.Owner
	version int32
	wrapped string
}

// fetchedKey is what the root key answered, for a key made the error
// alone.
type fetchedKey struct {
	key seal.SpaceKey
	err error
}

// errNotFetched ends a run of a transaction that needs a key fetched.
var errNotFetched = errorx.New(errorx.KindInternal, "cowork: a space key is not fetched yet")

// fetch has the root key open or wrap what need names, outside a
// transaction.
func (q *queries) fetch(ctx context.Context, need keyNeed) fetchedKey {
	if need.version == 0 {
		return fetchedKey{err: q.makeSpaceKey(ctx, need.owner, 1)}
	}
	key, err := q.keys.Open(ctx, need.owner, need.version, need.wrapped)
	return fetchedKey{key: key, err: err}
}

// obtain answers what need names: from memory, from what was fetched
// for the transaction, or, outside one, from the root key.
func (q *queries) obtain(ctx context.Context, need keyNeed) (seal.SpaceKey, error) {
	if key, ok := q.keys.Opened(need.owner, need.version, need.wrapped); ok {
		return key, nil
	}
	got, ok := q.fetched[need]
	switch {
	case ok:
	case q.fetched == nil:
		got = q.fetch(ctx, need)
	default:
		q.missing = append(q.missing, need)
		return seal.SpaceKey{}, errNotFetched
	}
	return got.key, got.err
}

func newQueries(q *db.Queries, keys *seal.Keyring) *queries {
	return &queries{Queries: q, keys: keys, wrapped: map[seal.Owner]map[int32]string{}, writes: map[seal.Owner]seal.SpaceKey{}}
}

func ofOrg(org grn.GRN) seal.Owner     { return seal.Owner{GRN: org.String()} }
func ofPerson(owner string) seal.Owner { return seal.Owner{GRN: owner, Person: true} }

// spaceKey answers a version of owner's key.
func (q *queries) spaceKey(ctx context.Context, owner seal.Owner, version int32) (seal.SpaceKey, error) {
	wrapped, ok := q.wrapped[owner][version]
	if !ok {
		rows, err := q.ListSpaceKeys(ctx, owner.GRN)
		if err != nil {
			return seal.SpaceKey{}, pgxerr.Classify(err, "read the space keys", nil, nil)
		}
		held := make(map[int32]string, len(rows))
		for _, r := range rows {
			held[r.Version] = r.Wrapped
		}
		q.wrapped[owner] = held
		if wrapped, ok = held[version]; !ok {
			return seal.SpaceKey{}, errNoKey
		}
	}
	return q.obtain(ctx, keyNeed{owner, version, wrapped})
}

// writeKey answers the key owner's writes seal under, the latest
// version, made where the owner has none. The transaction holds its
// row, so the version is not deleted before what it sealed is
// committed.
func (q *queries) writeKey(ctx context.Context, owner seal.Owner) (seal.SpaceKey, error) {
	if key, ok := q.writes[owner]; ok {
		return key, nil
	}
	row, err := q.LockSpaceKey(ctx, owner.GRN)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := q.obtain(ctx, keyNeed{owner: owner}); err != nil {
			return seal.SpaceKey{}, err
		}
		// Another process may have made it first; its key is the one.
		row, err = q.LockSpaceKey(ctx, owner.GRN)
	}
	if err != nil {
		return seal.SpaceKey{}, pgxerr.Classify(err, "read the space key", nil, nil)
	}
	key, err := q.obtain(ctx, keyNeed{owner, row.Version, row.Wrapped})
	if err != nil {
		return seal.SpaceKey{}, err
	}
	q.writes[owner] = key
	return key, nil
}

// makeSpaceKey makes a version of owner's key, unless there is one.
func (q *queries) makeSpaceKey(ctx context.Context, owner seal.Owner, version int32) error {
	wrapped, err := q.keys.New(ctx, owner, version)
	if err != nil {
		return err
	}
	name := pgtype.Text{String: owner.GRN, Valid: true}
	p := db.InsertSpaceKeyParams{Version: version, Wrapped: wrapped}
	if owner.Person {
		p.UserGrn = name
	} else {
		p.OrgGrn = name
	}
	_, err = q.InsertSpaceKey(ctx, p)
	return pgxerr.Classify(err, "keep a space key", nil, nil)
}

// writePage answers the page id of owner to seal under.
func (q *queries) writePage(ctx context.Context, owner seal.Owner, id string) (*seal.Page, error) {
	key, err := q.writeKey(ctx, owner)
	if err != nil {
		return nil, err
	}
	return key.Page(id)
}

// value is one column of a row as it is read: plain at key version 0,
// sealed past it.
type value struct {
	at     seal.Place
	plain  []byte
	sealed []byte
}

// open answers what the values of one row of the page id hold, in their
// order.
func (q *queries) open(ctx context.Context, owner seal.Owner, id string, version int32, values ...value) ([][]byte, error) {
	out := make([][]byte, len(values))
	if version == 0 {
		for i, v := range values {
			out[i] = v.plain
		}
		return out, nil
	}
	if q.last == nil || q.last.ID() != id || q.last.Version() != version || q.lastOf != owner {
		key, err := q.spaceKey(ctx, owner, version)
		if err != nil {
			return nil, err
		}
		if q.last, err = key.Page(id); err != nil {
			return nil, err
		}
		q.lastOf = owner
	}
	for i, v := range values {
		if v.sealed == nil {
			return nil, errorx.Wrap(errMissing, v.at.Column+" of page "+id)
		}
		plaintext, err := q.last.Open(v.at, v.sealed)
		if err != nil {
			return nil, errorx.Wrap(err, v.at.Column+" of page "+id)
		}
		out[i] = plaintext
	}
	return out, nil
}

// openText answers one text column.
func (q *queries) openText(ctx context.Context, owner seal.Owner, id string, version int32, at seal.Place, plain string, sealed []byte) (string, error) {
	out, err := q.open(ctx, owner, id, version, value{at, []byte(plain), sealed})
	if err != nil {
		return "", err
	}
	return string(out[0]), nil
}

// sealText seals text, refusing what a text column would refuse, since
// going back writes it to one.
func sealText(p *seal.Page, at seal.Place, s string) ([]byte, error) {
	if !utf8.ValidString(s) || bytes.IndexByte([]byte(s), 0) >= 0 {
		return nil, errText
	}
	return p.Seal(at, []byte(s))
}

// sealJSON seals JSON, refusing the escaped NUL a jsonb column would.
func sealJSON(p *seal.Page, at seal.Place, raw []byte) ([]byte, error) {
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		if bytes.HasPrefix(raw[i+1:], []byte("u0000")) {
			return nil, errText
		}
		i++
	}
	return p.Seal(at, raw)
}

// newID makes the identifier of a row whose values are sealed before it
// is written.
func newID() pgtype.UUID { return pgtype.UUID{Bytes: uuid.New(), Valid: true} }

func rowOf[T int32 | int64](n T) string { return strconv.FormatInt(int64(n), 10) }

// nodeContent is what a page says, sealed for its row.
type nodeContent struct {
	version                               int32
	title, body, properties, sheet, links []byte
}

// size is what a page's size counts of it.
func (c nodeContent) size() int64 {
	return int64(len(c.title) + len(c.body) + len(c.properties) + len(c.sheet))
}

// sealNode seals what n says for the page's row id, which holds it, or
// for the row of n's version where history is set.
func (q *queries) sealNode(ctx context.Context, org grn.GRN, id pgtype.UUID, n document.Node, history bool) (nodeContent, error) {
	page, err := q.writePage(ctx, ofOrg(org), uuidString(id))
	if err != nil {
		return nodeContent{}, err
	}
	cols, err := encodeColumns(n.Properties, n.Sheet, n.OwnSheet)
	if err != nil {
		return nodeContent{}, err
	}
	title, body, props, sheet, row := colNodeTitle, colNodeBody, colNodeProperties, colNodeSheet, ""
	if history {
		title, body, props, sheet, row = colVersionTitle, colVersionBody, colVersionProperties, colVersionSheet, strconv.Itoa(n.Version)
	}
	out := nodeContent{version: page.Version()}
	if out.title, err = sealText(page, seal.Place{Column: title, Row: row}, n.Title); err != nil {
		return nodeContent{}, err
	}
	if out.body, err = sealText(page, seal.Place{Column: body, Row: row}, n.Body); err != nil {
		return nodeContent{}, err
	}
	if out.properties, err = sealJSON(page, seal.Place{Column: props, Row: row}, cols.props); err != nil {
		return nodeContent{}, err
	}
	if out.sheet, err = sealJSON(page, seal.Place{Column: sheet, Row: row}, cols.sheet); err != nil {
		return nodeContent{}, err
	}
	if history {
		return out, nil
	}
	links, err := encode(append([]string{}, n.Links...))
	if err != nil {
		return nodeContent{}, err
	}
	out.links, err = sealJSON(page, seal.Place{Column: colNodeLinks}, links)
	return out, err
}

// openNode reads a page off a row of the page queries, which share one
// shape.
func (q *queries) openNode(ctx context.Context, org grn.GRN, r db.GetNodeRow) (document.Node, error) {
	id := uuidString(r.ID)
	n := document.Node{
		ID: id, Parent: uuidString(r.ParentID), Position: r.Position,
		Kind: document.NodeKind(r.Kind), Reserved: document.Reserved(r.Reserved.String),
		Author: r.AuthorGrn, Editor: r.EditorGrn, Version: int(r.Version), Size: r.Size,
		CreatedAt: r.CreatedAt.Time, ChangedAt: r.ChangedAt.Time,
	}
	if r.TrashedAt.Valid {
		at := r.TrashedAt.Time
		n.TrashedAt = &at
	}
	values := []value{
		{seal.Place{Column: colNodeTitle}, []byte(r.Title), r.TitleSealed},
		{seal.Place{Column: colNodeProperties}, r.Properties, r.PropertiesSealed},
		{seal.Place{Column: colNodeSheet}, r.Sheet, r.SheetSealed},
	}
	if r.KeyVersion > 0 {
		values = append(values, value{seal.Place{Column: colNodeLinks}, nil, r.LinksSealed})
	}
	if r.HasBody {
		values = append(values, value{seal.Place{Column: colNodeBody}, []byte(r.Body), r.BodySealed})
	}
	held, err := q.open(ctx, ofOrg(org), id, r.KeyVersion, values...)
	if err != nil {
		return document.Node{}, err
	}
	n.Title, n.Links = string(held[0]), r.Links
	if n.Properties, err = decodeProperties(held[1]); err != nil {
		return document.Node{}, err
	}
	if n.Sheet, n.OwnSheet, err = decodeSheet(held[2]); err != nil {
		return document.Node{}, err
	}
	if r.KeyVersion > 0 {
		if err := json.Unmarshal(held[3], &n.Links); err != nil {
			return document.Node{}, errorx.New(errorx.KindInternal, "read page links")
		}
	}
	if r.HasBody {
		n.Body = string(held[len(held)-1])
	}
	if n.File, err = q.openFileInfo(ctx, org, id, r); err != nil {
		return document.Node{}, err
	}
	return n, nil
}

// openFileInfo reads what the file of the page id is, nil where it has
// none. One in the database is the page's before one in the store: a
// file sent to the store deletes it, so an earlier server kept it since.
func (q *queries) openFileInfo(ctx context.Context, org grn.GRN, id string, r db.GetNodeRow) (*document.FileInfo, error) {
	if r.MediaType != "" || r.FileKeyVersion != 0 {
		media, err := q.openText(ctx, ofOrg(org), id, r.FileKeyVersion, seal.Place{Column: colFileMedia}, r.MediaType, r.MediaTypeSealed)
		if err != nil {
			return nil, err
		}
		size := int(r.FileBytes)
		if r.FileKeyVersion > 0 {
			size -= seal.Overhead
		}
		return &document.FileInfo{MediaType: media, Bytes: size}, nil
	}
	if !r.FileID.Valid {
		return nil, nil
	}
	return q.openBlobInfo(ctx, org, db.CoworkBlob{
		ID: r.FileID, PageID: r.ID, KeyVersion: r.BlobKeyVersion, Name: r.BlobName, MediaType: r.BlobType, Size: r.BlobSize,
	})
}

// blobValues are what the row of a file in the store keeps sealed, its
// type nil until its upload finishes.
type blobValues struct {
	key         cowork.FileKey
	name, media string
}

// sealBlob seals what the row of the file id of the page keeps.
func (q *queries) sealBlob(ctx context.Context, org grn.GRN, id, page pgtype.UUID, v blobValues) (version int32, key, name, media []byte, err error) {
	p, err := q.writePage(ctx, ofOrg(org), uuidString(page))
	if err != nil {
		return 0, nil, nil, nil, err
	}
	row := uuidString(id)
	if key, err = p.Seal(seal.Place{Column: colBlobKey, Row: row}, v.key[:]); err != nil {
		return 0, nil, nil, nil, err
	}
	if v.name != "" {
		if name, err = sealText(p, seal.Place{Column: colBlobName, Row: row}, v.name); err != nil {
			return 0, nil, nil, nil, err
		}
	}
	if v.media != "" {
		media, err = sealText(p, seal.Place{Column: colBlobType, Row: row}, v.media)
	}
	return p.Version(), key, name, media, err
}

// openBlobInfo reads what the finished file b is.
func (q *queries) openBlobInfo(ctx context.Context, org grn.GRN, b db.CoworkBlob) (*document.FileInfo, error) {
	name, err := q.blobName(ctx, org, b)
	if err != nil {
		return nil, err
	}
	media, err := q.open(ctx, ofOrg(org), uuidString(b.PageID), b.KeyVersion,
		value{at: seal.Place{Column: colBlobType, Row: uuidString(b.ID)}, sealed: b.MediaType})
	if err != nil {
		return nil, err
	}
	return &document.FileInfo{ID: uuidString(b.ID), Name: name, MediaType: string(media[0]), Bytes: int(b.Size)}, nil
}

func (q *queries) blobName(ctx context.Context, org grn.GRN, b db.CoworkBlob) (string, error) {
	name, err := q.openGiven(ctx, org, uuidString(b.PageID), b.KeyVersion, seal.Place{Column: colBlobName, Row: uuidString(b.ID)}, b.Name)
	return string(name), err
}

// blobKey answers the key the pieces of the file b are sealed under.
func (q *queries) blobKey(ctx context.Context, org grn.GRN, b db.CoworkBlob) (cowork.FileKey, error) {
	held, err := q.open(ctx, ofOrg(org), uuidString(b.PageID), b.KeyVersion,
		value{at: seal.Place{Column: colBlobKey, Row: uuidString(b.ID)}, sealed: b.FileKey})
	if err != nil {
		return cowork.FileKey{}, err
	}
	var key cowork.FileKey
	if len(held[0]) != len(key) {
		return cowork.FileKey{}, errorx.New(errorx.KindDataLoss, "cowork: the key of a file is not one")
	}
	copy(key[:], held[0])
	return key, nil
}

// openNodes reads pages off rows of a page query.
func openNodes[R any](ctx context.Context, q *queries, org grn.GRN, rows []R, row func(R) db.GetNodeRow) ([]document.Node, error) {
	out := make([]document.Node, 0, len(rows))
	for _, r := range rows {
		n, err := q.openNode(ctx, org, row(r))
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

func (q *queries) insertNode(ctx context.Context, org grn.GRN, id, parent pgtype.UUID, n document.Node) (db.InsertNodeRow, error) {
	c, err := q.sealNode(ctx, org, id, n, false)
	if err != nil {
		return db.InsertNodeRow{}, err
	}
	var file pgtype.UUID
	if n.File != nil {
		file = mustID(n.File.ID)
	}
	row, err := q.InsertNode(ctx, db.InsertNodeParams{
		ID: id, FileID: file, OrgGrn: org.String(), Parent: parent, Position: n.Position, Kind: string(n.Kind), AuthorGrn: n.Author,
		KeyVersion: c.version, TitleSealed: c.title, BodySealed: c.body, PropertiesSealed: c.properties, SheetSealed: c.sheet, LinksSealed: c.links,
	})
	return row, pgxerr.Classify(err, "create page", nil, nil)
}

func (q *queries) insertMemoryPage(ctx context.Context, org grn.GRN) error {
	id := newID()
	c, err := q.sealNode(ctx, org, id, document.Node{Title: document.MemoryTitle}, false)
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.InsertMemoryPage(ctx, db.InsertMemoryPageParams{
		ID: id, OrgGrn: org.String(), Size: c.size(),
		KeyVersion: c.version, TitleSealed: c.title, BodySealed: c.body, PropertiesSealed: c.properties, SheetSealed: c.sheet, LinksSealed: c.links,
	}), "make the memory page", nil, nil)
}

// updateNode writes what n says, its editor and its version, and
// answers when.
func (q *queries) updateNode(ctx context.Context, org grn.GRN, n document.Node) (pgtype.Timestamptz, error) {
	pid := mustID(n.ID)
	c, err := q.sealNode(ctx, org, pid, n, false)
	if err != nil {
		return pgtype.Timestamptz{}, err
	}
	at, err := q.UpdateNode(ctx, db.UpdateNodeParams{
		OrgGrn: org.String(), ID: pid, EditorGrn: n.Editor, Version: int32(n.Version),
		KeyVersion: c.version, TitleSealed: c.title, BodySealed: c.body, PropertiesSealed: c.properties, SheetSealed: c.sheet, LinksSealed: c.links,
	})
	return at, pgxerr.Classify(err, "change page", document.ErrUnknownNode, nil)
}

// setNodeContent writes what n says and nothing else of its row.
func (q *queries) setNodeContent(ctx context.Context, org grn.GRN, n document.Node) error {
	pid := mustID(n.ID)
	c, err := q.sealNode(ctx, org, pid, n, false)
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.SetNodeContent(ctx, db.SetNodeContentParams{
		OrgGrn: org.String(), ID: pid,
		KeyVersion: c.version, TitleSealed: c.title, BodySealed: c.body, PropertiesSealed: c.properties, SheetSealed: c.sheet, LinksSealed: c.links,
	}), "change page", nil, nil)
}

// childProperties answers the values the page id holds, off the columns
// that hold them.
func (q *queries) childProperties(ctx context.Context, org grn.GRN, id string, version int32, plain, sealed []byte) (document.Properties, error) {
	held, err := q.open(ctx, ofOrg(org), id, version, value{seal.Place{Column: colNodeProperties}, plain, sealed})
	if err != nil {
		return nil, err
	}
	return decodeProperties(held[0])
}

// nodeSheet answers the sheet of a page alone.
func (q *queries) nodeSheet(ctx context.Context, org grn.GRN, r db.NodeSheetsRow) (*cowork.Sheet, error) {
	held, err := q.open(ctx, ofOrg(org), uuidString(r.ID), r.KeyVersion, value{seal.Place{Column: colNodeSheet}, r.Sheet, r.SheetSealed})
	if err != nil {
		return nil, err
	}
	sheet, _, err := decodeSheet(held[0])
	return sheet, err
}

// versionOf says how a version is kept beside what the page says in it.
type versionOf struct {
	kind, editor string
	// opens is whether later changes may be taken into it, and openedAt
	// since when they were, now where it is not set.
	opens    bool
	openedAt pgtype.Timestamptz
	// at is when the version was made, now where it is zero.
	at time.Time
}

// insertVersion keeps n as it stands as its current version.
func (q *queries) insertVersion(ctx context.Context, org grn.GRN, n document.Node, of versionOf) error {
	pid := mustID(n.ID)
	c, err := q.sealNode(ctx, org, pid, n, true)
	if err != nil {
		return err
	}
	parent, err := parentID(n.Parent, document.ErrUnknownParent)
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.InsertNodeVersion(ctx, db.InsertNodeVersionParams{
		NodeID: pid, Version: int32(n.Version), Kind: of.kind, Parent: parent, EditorGrn: of.editor, Size: c.size(),
		Opens: of.opens, OpenedAt: of.openedAt, At: moment(of.at),
		KeyVersion: c.version, TitleSealed: c.title, BodySealed: c.body, PropertiesSealed: c.properties, SheetSealed: c.sheet,
	}), "keep the version", nil, nil)
}

// versionNode is the page id as v has it.
func versionNode(id string, v document.NodeVersion) document.Node {
	return document.Node{ID: id, Parent: v.Parent, Title: v.Title, Body: v.Body, Properties: v.Properties, Sheet: v.Sheet, OwnSheet: v.OwnSheet, Version: v.Version}
}

// setVersion writes the kept version v of the page id again, under one
// key with its name, and closes it.
func (q *queries) setVersion(ctx context.Context, org grn.GRN, id string, v document.NodeVersion) error {
	pid := mustID(id)
	c, err := q.sealNode(ctx, org, pid, versionNode(id, v), true)
	if err != nil {
		return err
	}
	name, err := q.sealGiven(ctx, org, pid, seal.Place{Column: colVersionName, Row: strconv.Itoa(v.Version)}, []byte(v.Name))
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.SetNodeVersion(ctx, db.SetNodeVersionParams{
		NodeID: pid, Version: int32(v.Version), Size: c.size(), Name: name,
		KeyVersion: c.version, TitleSealed: c.title, BodySealed: c.body, PropertiesSealed: c.properties, SheetSealed: c.sheet,
	}), "name version", nil, nil)
}

// sealGiven seals data, which a row keeps nothing of where it is empty.
func (q *queries) sealGiven(ctx context.Context, org grn.GRN, id pgtype.UUID, at seal.Place, data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, nil
	}
	page, err := q.writePage(ctx, ofOrg(org), uuidString(id))
	if err != nil {
		return nil, err
	}
	return page.Seal(at, data)
}

// openGiven opens what sealGiven sealed. The one column holds it plain
// at key version 0 and sealed past it.
func (q *queries) openGiven(ctx context.Context, org grn.GRN, id string, version int32, at seal.Place, held []byte) ([]byte, error) {
	if held == nil {
		return nil, nil
	}
	out, err := q.open(ctx, ofOrg(org), id, version, value{at, held, held})
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

// bodyBefore answers what the page id said before its open version, ""
// where there is no version before it.
func (q *queries) bodyBefore(ctx context.Context, org grn.GRN, id pgtype.UUID, r db.OpenVersionRow) (string, error) {
	return q.openText(ctx, ofOrg(org), uuidString(id), r.KeyVersion, seal.Place{Column: colVersionBody, Row: rowOf(r.Before)}, r.BodyBefore, r.BodySealed)
}

// insertChange keeps one change that made next's version, in the
// transaction that kept it.
func (q *queries) insertChange(ctx context.Context, org grn.GRN, next document.Node, why document.Cause, was document.Was, rev int64) error {
	key, err := q.writeKey(ctx, ofOrg(org))
	if err != nil {
		return err
	}
	pid, id := mustID(next.ID), newID()
	arg := db.InsertChangeParams{
		ID: id, NodeID: pid, Version: int32(next.Version), ByGrn: next.Editor, KeyVersion: key.Version(),
		Revision: pgtype.Int8{Int64: rev, Valid: rev >= 0}, Cause: optionalText(string(why.Kind)),
		CauseVersion: pgtype.Int4{Int32: int32(why.Version), Valid: why.Version > 0}, CauseAt: moment(why.At),
		CausePrincipal: optionalText(why.Principal),
	}
	if why.Page != "" {
		if arg.CausePage, err = nodeID(why.Page); err != nil {
			return err
		}
	}
	if arg.Note, err = q.sealGiven(ctx, org, pid, seal.Place{Column: colChangeNote, Row: uuidString(id)}, []byte(why.Note)); err != nil {
		return err
	}
	if !was.Empty() {
		held, err := encode(was)
		if err != nil {
			return err
		}
		if arg.Was, err = q.sealGiven(ctx, org, pid, seal.Place{Column: colChangeWas, Row: uuidString(id)}, held); err != nil {
			return err
		}
	}
	arg.ErrandID = q.onErrand()
	return pgxerr.Classify(q.InsertChange(ctx, arg), "keep the change", nil, nil)
}

// openChange reads a change to the page id off its row.
func (q *queries) openChange(ctx context.Context, org grn.GRN, id pgtype.UUID, r db.ListChangesRow) (document.Change, error) {
	row := uuidString(r.ID)
	note, err := q.openGiven(ctx, org, uuidString(id), r.KeyVersion, seal.Place{Column: colChangeNote, Row: row}, r.Note)
	if err != nil {
		return document.Change{}, err
	}
	was, err := q.openGiven(ctx, org, uuidString(id), r.KeyVersion, seal.Place{Column: colChangeWas, Row: row}, r.Was)
	if err != nil {
		return document.Change{}, err
	}
	c := document.Change{
		Version: int(r.Version), Revision: unrevised, By: r.ByGrn, Marker: r.Marker, At: r.At.Time,
		Why: document.Cause{
			Kind: document.CauseKind(r.Cause.String), Page: uuidString(r.CausePage), Version: int(r.CauseVersion.Int32),
			At: r.CauseAt.Time, Principal: r.CausePrincipal.String, Note: string(note),
		},
	}
	if r.Revision.Valid {
		c.Revision = r.Revision.Int64
	}
	if len(was) > 0 {
		if err := json.Unmarshal(was, &c.Was); err != nil {
			return document.Change{}, errorx.New(errorx.KindInternal, "read a page's change")
		}
	}
	return c, nil
}

// openVersion reads a version of the page id off its row.
func (q *queries) openVersion(ctx context.Context, org grn.GRN, id string, r db.GetNodeVersionRow) (document.NodeVersion, error) {
	row := rowOf(r.Version)
	values := []value{
		{seal.Place{Column: colVersionTitle, Row: row}, []byte(r.Title), r.TitleSealed},
		{seal.Place{Column: colVersionProperties, Row: row}, r.Properties, r.PropertiesSealed},
		{seal.Place{Column: colVersionSheet, Row: row}, r.Sheet, r.SheetSealed},
	}
	if r.HasBody {
		values = append(values, value{seal.Place{Column: colVersionBody, Row: row}, []byte(r.Body), r.BodySealed})
	}
	held, err := q.open(ctx, ofOrg(org), id, r.KeyVersion, values...)
	if err != nil {
		return document.NodeVersion{}, err
	}
	name, err := q.openGiven(ctx, org, id, r.KeyVersion, seal.Place{Column: colVersionName, Row: row}, r.Name)
	if err != nil {
		return document.NodeVersion{}, err
	}
	v := document.NodeVersion{
		Version: int(r.Version), Kind: r.Kind, Title: string(held[0]), Parent: uuidString(r.ParentID),
		Editor: r.EditorGrn, Authors: []string{r.EditorGrn}, Name: string(name), At: r.At.Time,
	}
	if v.Properties, err = decodeProperties(held[1]); err != nil {
		return document.NodeVersion{}, err
	}
	if v.Sheet, v.OwnSheet, err = decodeSheet(held[2]); err != nil {
		return document.NodeVersion{}, err
	}
	if r.HasBody {
		v.Body = string(held[3])
	}
	v.FileID = uuidString(r.FileID)
	return v, nil
}

func (q *queries) fileData(ctx context.Context, org grn.GRN, id pgtype.UUID) ([]byte, error) {
	r, err := q.GetNodeFile(ctx, db.GetNodeFileParams{OrgGrn: org.String(), NodeID: id})
	if err != nil {
		return nil, pgxerr.Classify(err, "read file", document.ErrNoFile, nil)
	}
	held, err := q.open(ctx, ofOrg(org), uuidString(id), r.KeyVersion, value{seal.Place{Column: colFileData}, r.Data, r.DataSealed})
	if err != nil {
		return nil, err
	}
	return held[0], nil
}

func (q *queries) insertRun(ctx context.Context, org grn.GRN, id pgtype.UUID, r document.Run) error {
	page, err := q.writePage(ctx, ofOrg(org), uuidString(id))
	if err != nil {
		return err
	}
	rid := newID()
	note, err := sealText(page, seal.Place{Column: colRunNote, Row: uuidString(rid)}, r.Note)
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.InsertRun(ctx, db.InsertRunParams{
		ID: rid, OrgGrn: org.String(), NodeID: id, Bot: r.Bot, At: pgtype.Timestamptz{Time: r.At, Valid: true}, Outcome: string(r.Outcome),
		KeyVersion: page.Version(), NoteSealed: note,
	}), "record run", nil, nil)
}

// runs answers the runs of the page id, the oldest first.
func (q *queries) runs(ctx context.Context, org grn.GRN, id pgtype.UUID) ([]document.Run, error) {
	rows, err := q.ListRuns(ctx, db.ListRunsParams{OrgGrn: org.String(), NodeID: id})
	if err != nil {
		return nil, pgxerr.Classify(err, "read runs", nil, nil)
	}
	out := make([]document.Run, 0, len(rows))
	for _, r := range rows {
		note, err := q.openText(ctx, ofOrg(org), uuidString(id), r.KeyVersion, seal.Place{Column: colRunNote, Row: uuidString(r.ID)}, r.Note, r.NoteSealed)
		if err != nil {
			return nil, err
		}
		out = append(out, document.Run{Bot: r.Bot, At: r.At.Time, Outcome: document.RunOutcome(r.Outcome), Note: note})
	}
	return out, nil
}

func (q *queries) insertWake(ctx context.Context, org grn.GRN, id pgtype.UUID, who string, at pgtype.Timestamptz) error {
	page, err := q.writePage(ctx, ofOrg(org), uuidString(id))
	if err != nil {
		return err
	}
	wid := newID()
	sealed, err := sealText(page, seal.Place{Column: colWakeWho, Row: uuidString(wid)}, who)
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.InsertNodeWake(ctx, db.InsertNodeWakeParams{
		ID: wid, NodeID: id, At: at, KeyVersion: page.Version(), WhoSealed: sealed,
	}), "plan a meeting's wake", nil, nil)
}

// wakeWho answers whom a wake wakes.
func (q *queries) wakeWho(ctx context.Context, org grn.GRN, r db.LockDueWakesRow) (string, error) {
	return q.openText(ctx, ofOrg(org), uuidString(r.NodeID), r.KeyVersion, seal.Place{Column: colWakeWho, Row: uuidString(r.ID)}, r.Who, r.WhoSealed)
}

// nodeTitle answers the title of the page id off the columns that hold
// it.
func (q *queries) nodeTitle(ctx context.Context, org grn.GRN, id pgtype.UUID, version int32, plain string, sealed []byte) (string, error) {
	return q.openText(ctx, ofOrg(org), uuidString(id), version, seal.Place{Column: colNodeTitle}, plain, sealed)
}

// nodeText answers the title and the body of the page id off the
// columns that hold them.
func (q *queries) nodeText(ctx context.Context, org grn.GRN, id pgtype.UUID, version int32, title string, titleSealed []byte, body string, bodySealed []byte) (string, string, error) {
	held, err := q.open(ctx, ofOrg(org), uuidString(id), version,
		value{seal.Place{Column: colNodeTitle}, []byte(title), titleSealed},
		value{seal.Place{Column: colNodeBody}, []byte(body), bodySealed})
	if err != nil {
		return "", "", err
	}
	return string(held[0]), string(held[1]), nil
}

func (q *queries) insertLiveState(ctx context.Context, org grn.GRN, id pgtype.UUID, state []byte) error {
	version, sealed, err := q.sealLive(ctx, org, id, colLiveState, 0, state)
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.InsertLiveState(ctx, db.InsertLiveStateParams{NodeID: id, KeyVersion: version, StateSealed: sealed}),
		"keep the live state", nil, nil)
}

func (q *queries) foldLiveState(ctx context.Context, org grn.GRN, id pgtype.UUID, revision int64, state []byte) error {
	version, sealed, err := q.sealLive(ctx, org, id, colLiveState, revision, state)
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.FoldLiveState(ctx, db.FoldLiveStateParams{NodeID: id, Revision: revision, KeyVersion: version, StateSealed: sealed}),
		"fold the live state", nil, nil)
}

func (q *queries) insertLiveUpdate(ctx context.Context, org grn.GRN, id pgtype.UUID, revision int64, editor string, update []byte) error {
	version, sealed, err := q.sealLive(ctx, org, id, colLiveUpdate, revision, update)
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.InsertLiveUpdate(ctx, db.InsertLiveUpdateParams{
		NodeID: id, Revision: revision, EditorGrn: editor, KeyVersion: version, DataSealed: sealed,
	}), "keep the live update", nil, nil)
}

// insertLiveCheckpoint keeps a state a fold goes on from, where none is
// kept near it.
func (q *queries) insertLiveCheckpoint(ctx context.Context, org grn.GRN, id pgtype.UUID, revision int64, state []byte) error {
	version, sealed, err := q.sealLive(ctx, org, id, colCheckpoint, revision, state)
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.InsertLiveCheckpoint(ctx, db.InsertLiveCheckpointParams{
		NodeID: id, Revision: revision, State: sealed, KeyVersion: version, Every: document.FoldAfter,
	}), "keep the state folded", nil, nil)
}

// putLiveCheckpoint keeps the state the page id had at a revision,
// which later updates go on from once those before it are gone.
func (q *queries) putLiveCheckpoint(ctx context.Context, org grn.GRN, id pgtype.UUID, revision int64, state []byte) error {
	version, sealed, err := q.sealLive(ctx, org, id, colCheckpoint, revision, state)
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.PutLiveCheckpoint(ctx, db.PutLiveCheckpointParams{
		NodeID: id, Revision: revision, State: sealed, KeyVersion: version,
	}), "keep the state a page's past made", nil, nil)
}

// liveCheckpoint answers the last state folded at a revision or before
// it.
func (q *queries) liveCheckpoint(ctx context.Context, org grn.GRN, id pgtype.UUID, revision int64) (document.LiveState, error) {
	r, err := q.LiveCheckpoint(ctx, db.LiveCheckpointParams{NodeID: id, Revision: revision})
	if err != nil {
		return document.LiveState{}, pgxerr.Classify(err, "read the version's state", document.ErrHistory, nil)
	}
	column := colLiveState
	if r.Kept {
		column = colCheckpoint
	}
	state, err := q.openLive(ctx, org, id, column, r.Revision, r.KeyVersion, r.State, r.StateSealed)
	return document.LiveState{State: state, Revision: r.Revision}, err
}

// liveUpdate is one update kept to a page's Yjs state.
type liveUpdate struct {
	revision int64
	editor   string
	at       time.Time
	data     []byte
}

// liveUpdates answers the updates kept to the page id after a revision
// and up to another.
func (q *queries) liveUpdates(ctx context.Context, org grn.GRN, id pgtype.UUID, after, through int64) ([]liveUpdate, error) {
	rows, err := q.LiveUpdates(ctx, db.LiveUpdatesParams{NodeID: id, After: after, Through: through})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the live updates", nil, nil)
	}
	out := make([]liveUpdate, len(rows))
	for i, r := range rows {
		data, err := q.openLive(ctx, org, id, colLiveUpdate, r.Revision, r.KeyVersion, r.Data, r.DataSealed)
		if err != nil {
			return nil, err
		}
		out[i] = liveUpdate{revision: r.Revision, editor: r.EditorGrn, at: r.At.Time, data: data}
	}
	return out, nil
}

func (q *queries) sealLive(ctx context.Context, org grn.GRN, id pgtype.UUID, column string, revision int64, data []byte) (int32, []byte, error) {
	page, err := q.writePage(ctx, ofOrg(org), uuidString(id))
	if err != nil {
		return 0, nil, err
	}
	sealed, err := page.Seal(seal.Place{Column: column, Row: rowOf(revision)}, data)
	return page.Version(), sealed, err
}

// openLive answers a Yjs state or update of the page id at revision.
func (q *queries) openLive(ctx context.Context, org grn.GRN, id pgtype.UUID, column string, revision int64, version int32, plain, sealed []byte) ([]byte, error) {
	held, err := q.open(ctx, ofOrg(org), uuidString(id), version, value{seal.Place{Column: column, Row: rowOf(revision)}, plain, sealed})
	if err != nil {
		return nil, err
	}
	return held[0], nil
}

func (q *queries) insertRoomMessage(ctx context.Context, org grn.GRN, room pgtype.UUID, sender, body string) (db.InsertRoomMessageRow, error) {
	page, err := q.writePage(ctx, ofOrg(org), uuidString(room))
	if err != nil {
		return db.InsertRoomMessageRow{}, err
	}
	id := newID()
	sealed, err := sealText(page, seal.Place{Column: colMessage, Row: uuidString(id)}, body)
	if err != nil {
		return db.InsertRoomMessageRow{}, err
	}
	row, err := q.InsertRoomMessage(ctx, db.InsertRoomMessageParams{
		ID: id, RoomID: room, SenderGrn: sender, KeyVersion: page.Version(), BodySealed: sealed,
	})
	return row, pgxerr.Classify(err, "post in room", nil, nil)
}

func (q *queries) openRoomMessage(ctx context.Context, org grn.GRN, room pgtype.UUID, r db.RoomMessagesRow) (document.RoomMessage, error) {
	id := uuidString(r.ID)
	body, err := q.openText(ctx, ofOrg(org), uuidString(room), r.KeyVersion, seal.Place{Column: colMessage, Row: id}, r.Body, r.BodySealed)
	return document.RoomMessage{ID: id, Sender: r.SenderGrn, Body: body, SentAt: r.SentAt.Time}, err
}

// saidRow is a comment as every query of one answers it.
type saidRow = db.LockCommentRow

// sealedComment is what a comment's row keeps sealed, under one version.
type sealedComment struct {
	version     int32
	body, place []byte
}

// size is the bytes the row counts.
func (c sealedComment) size() int64 { return int64(len(c.body) + len(c.place)) }

// sealComment seals the comment id on the page or the copy on, which
// owner has, with the place of the conversation it began, nil for none.
func (q *queries) sealComment(ctx context.Context, owner seal.Owner, on, id pgtype.UUID, body string, place *document.Place) (sealedComment, error) {
	page, err := q.writePage(ctx, owner, uuidString(on))
	if err != nil {
		return sealedComment{}, err
	}
	out := sealedComment{version: page.Version()}
	if out.body, err = sealText(page, seal.Place{Column: colComment, Row: uuidString(id)}, body); err != nil || place == nil {
		return out, err
	}
	raw, err := encode(place)
	if err != nil {
		return sealedComment{}, err
	}
	out.place, err = page.Seal(seal.Place{Column: colPlace, Row: uuidString(id)}, raw)
	return out, err
}

// openComment reads a comment on the page or the copy on off its row,
// with the place of the conversation it began, nil where it has none or
// the query left it out.
func (q *queries) openComment(ctx context.Context, owner seal.Owner, on pgtype.UUID, r saidRow) (document.Comment, *document.Place, error) {
	id := uuidString(r.ID)
	values := []value{{seal.Place{Column: colComment, Row: id}, []byte(r.Body), r.BodySealed}}
	if r.Place != nil {
		values = append(values, value{seal.Place{Column: colPlace, Row: id}, r.Place, r.Place})
	}
	held, err := q.open(ctx, owner, uuidString(on), r.KeyVersion, values...)
	if err != nil {
		return document.Comment{}, nil, err
	}
	errand, err := errandAuthor(r.AuthorGrn, r.Name, r.BotLook, r.ForGrn, r.ForName)
	if err != nil {
		return document.Comment{}, nil, err
	}
	c := document.Comment{
		ID: id, Thread: uuidString(r.ThreadID), Author: r.AuthorGrn, Name: r.Name, Bot: r.Bot, Body: string(held[0]),
		On: errand,
		At: r.CreatedAt.Time, Deleted: r.Deleted,
	}
	if r.EditedAt.Valid {
		at := r.EditedAt.Time
		c.EditedAt = &at
	}
	if r.ResolvedAt.Valid {
		c.Resolved = &document.Resolution{By: r.ResolvedBy.String, Name: r.ResolvedName, At: r.ResolvedAt.Time}
	}
	if r.Place == nil {
		return c, nil, nil
	}
	var place document.Place
	if err := json.Unmarshal(held[1], &place); err != nil {
		return document.Comment{}, nil, errorx.New(errorx.KindInternal, "read a comment's place")
	}
	return c, &place, nil
}

// sealCopy seals the name and the body of the copy id, which owner has.
func (q *queries) sealCopy(ctx context.Context, owner string, id pgtype.UUID, name, body string) (version int32, sealedName, sealedBody []byte, err error) {
	page, err := q.writePage(ctx, ofPerson(owner), uuidString(id))
	if err != nil {
		return 0, nil, nil, err
	}
	if sealedName, err = sealText(page, seal.Place{Column: colCopyName}, name); err != nil {
		return 0, nil, nil, err
	}
	sealedBody, err = sealText(page, seal.Place{Column: colCopyBody}, body)
	return page.Version(), sealedName, sealedBody, err
}

func (q *queries) insertCopy(ctx context.Context, owner, source, name, body string) (pgtype.UUID, error) {
	id := newID()
	version, sealedName, sealedBody, err := q.sealCopy(ctx, owner, id, name, body)
	if err != nil {
		return pgtype.UUID{}, err
	}
	return id, pgxerr.Classify(q.InsertCopy(ctx, db.InsertCopyParams{
		ID: id, OwnerGrn: owner, Source: source, KeyVersion: version, NameSealed: sealedName, BodySealed: sealedBody,
	}), "keep shared page", nil, nil)
}

// updateCopy writes the next version of owner's copy id; synced is set
// where the owner's PC sent it.
func (q *queries) updateCopy(ctx context.Context, owner string, id pgtype.UUID, name, body, editor string, synced bool) error {
	version, sealedName, sealedBody, err := q.sealCopy(ctx, owner, id, name, body)
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.UpdateCopy(ctx, db.UpdateCopyParams{
		ID: id, EditorGrn: editor, Synced: synced, KeyVersion: version, NameSealed: sealedName, BodySealed: sealedBody,
	}), "keep shared page", nil, nil)
}

// openCopy reads a copy off its row, without who it is shared with and
// its comments.
func (q *queries) openCopy(ctx context.Context, r copyRow) (document.Copy, error) {
	id := uuidString(r.ID)
	c := document.Copy{
		ID: id, Owner: r.OwnerGrn, Source: r.Source, Version: int(r.Version),
		Editor: r.EditorGrn, Size: r.Size, ChangedAt: r.ChangedAt.Time, SyncedAt: r.SyncedAt.Time,
		Shares: []document.Share{}, Comments: []document.Comment{},
	}
	var err error
	if c.Name, err = q.copyName(ctx, r.OwnerGrn, r.ID, r.KeyVersion, r.Name, r.NameSealed); err != nil || !r.HasBody {
		return c, err
	}
	c.Body, err = q.openText(ctx, ofPerson(r.OwnerGrn), id, r.KeyVersion, seal.Place{Column: colCopyBody}, r.Body, r.BodySealed)
	return c, err
}

func (q *queries) copyName(ctx context.Context, owner string, id pgtype.UUID, version int32, plain string, sealed []byte) (string, error) {
	return q.openText(ctx, ofPerson(owner), uuidString(id), version, seal.Place{Column: colCopyName}, plain, sealed)
}
