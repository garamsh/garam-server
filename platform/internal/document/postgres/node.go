package postgres

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ document.NodeStore = (*Store)(nil)

// zeroID is the ID no page has, which stands for "first" where a page
// names the sibling it follows.
var zeroID = pgtype.UUID{Valid: true}

// nodeID reads a page's identifier; one that is no UUID names no page.
func nodeID(id string) (pgtype.UUID, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return pgtype.UUID{}, document.ErrUnknownNode
	}
	return pgtype.UUID{Bytes: u, Valid: true}, nil
}

// parentID reads the identifier of the page a page is under: null for
// the top, where id is empty.
func parentID(id string, notFound error) (pgtype.UUID, error) {
	if id == "" {
		return pgtype.UUID{}, nil
	}
	u, err := uuid.Parse(id)
	if err != nil {
		return pgtype.UUID{}, notFound
	}
	return pgtype.UUID{Bytes: u, Valid: true}, nil
}

func decodeProperties(b []byte) (document.Properties, error) {
	p := document.Properties{}
	if len(b) == 0 {
		return p, nil
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, errorx.Wrap(err, "read page properties", errorx.KindInternal)
	}
	return p, nil
}

// keptSheet is the sheet column: the page's sheet, and the mark kept
// with it.
type keptSheet struct {
	cowork.Sheet
	OwnSheet bool `json:"ownSheet,omitempty"`
}

// UnmarshalJSON reads the sheet and then the mark beside it: the
// sheet's own UnmarshalJSON, promoted, would read the sheet alone.
func (k *keptSheet) UnmarshalJSON(b []byte) error {
	var mark struct {
		OwnSheet bool `json:"ownSheet"`
	}
	if err := json.Unmarshal(b, &mark); err != nil {
		return err
	}
	k.OwnSheet = mark.OwnSheet
	return k.Sheet.UnmarshalJSON(b)
}

// decodeSheet reads the sheet column, null or JSON's null where the
// page never was given one, and whether the page has it only for its
// own properties.
func decodeSheet(b []byte) (*cowork.Sheet, bool, error) {
	if len(b) == 0 {
		return nil, false, nil
	}
	var s *keptSheet
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, false, errorx.Wrap(err, "read page sheet", errorx.KindInternal)
	}
	if s == nil {
		return nil, false, nil
	}
	return &s.Sheet, s.OwnSheet, nil
}

func encode(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, errorx.Wrap(err, "write page", errorx.KindInternal)
	}
	return b, nil
}

// columns are what a page's row keeps beside its title and body, as it
// keeps them before they are sealed.
type columns struct{ props, sheet []byte }

func encodeColumns(props document.Properties, sheet *cowork.Sheet, ownSheet bool) (columns, error) {
	var c columns
	var err error
	if props == nil {
		props = document.Properties{}
	}
	if c.props, err = encode(props); err != nil {
		return columns{}, err
	}
	var kept *keptSheet
	if sheet != nil {
		kept = &keptSheet{Sheet: *sheet, OwnSheet: ownSheet}
	}
	c.sheet, err = encode(kept)
	return c, err
}

// weight is the bytes the row of a page that says what n says keeps,
// each value sealed.
func weight(n document.Node) (int64, error) {
	c, err := encodeColumns(n.Properties, n.Sheet, n.OwnSheet)
	return int64(len(n.Title) + len(n.Body) + len(c.props) + len(c.sheet) + 4*seal.Overhead), err
}

// txTries is how often a transaction that lost its locks is run.
const txTries = 5

// errMoved is a page moved to another between the reading of where it
// is and its lock.
var errMoved = errorx.New(errorx.KindAborted, "the page was moved meanwhile")

// again runs one transaction, and once more from its start each time
// postgres ended it for a deadlock or a page moved under it, txTries
// times at most. What run sets, a later run sets again.
func again(run func() error) error {
	for range txTries - 1 {
		if err := run(); !pgxerr.IsDeadlock(err) && !errors.Is(err, errMoved) {
			return err
		}
	}
	return run()
}

// tx runs fn as plain does, with the bots' memory page made first.
// Pages are locked by how deep they are and then by ID, and what locks
// more than a page and the one it is under takes LockMoves before any
// (ADR-0380).
func (s *Store) tx(ctx context.Context, org grn.GRN, what string, fn func(q *queries) error) error {
	var past []document.ErrandPage
	err := s.plain(ctx, what, func(q *queries) error {
		if _, err := memoryPage(ctx, q, org); err != nil {
			return err
		}
		// Before any row is held, as the move waits for every write that
		// read that there is none.
		if err := q.holdTaskMove(ctx, org); err != nil {
			return err
		}
		if s.under != nil {
			if err := holdErrandWrite(ctx, q, org, *s.under, &past); err != nil {
				return err
			}
			q.errand = &s.under.Word
		}
		return fn(q)
	})
	if s.under != nil && errors.Is(err, document.ErrErrandReaders) {
		ask := s.askReaders
		if s.under.Task != nil {
			ask = func(ctx context.Context, _ grn.GRN, past []document.ErrandPage) error {
				return s.under.Task.Ask(ctx, past)
			}
		}
		if asked := ask(ctx, org, past); asked != nil {
			return asked
		}
	}
	return err
}

// memoryPage answers the page the bots' memory is kept under, made
// where the organization has none yet. Whoever makes it takes LockMoves
// first: the erasing and the deletion of an organization hold that lock,
// and take this page with the rest.
func memoryPage(ctx context.Context, q *queries, org grn.GRN) (pgtype.UUID, error) {
	id, err := q.MemoryPageID(ctx, org.String())
	if errors.Is(err, pgx.ErrNoRows) {
		if err := q.LockMoves(ctx, org.String()); err != nil {
			return pgtype.UUID{}, pgxerr.Classify(err, "make the memory page", nil, nil)
		}
		if err := q.insertMemoryPage(ctx, org); err != nil {
			return pgtype.UUID{}, err
		}
		id, err = q.MemoryPageID(ctx, org.String())
	}
	return id, pgxerr.Classify(err, "read the memory page", nil, nil)
}

// ancestors answers the pages above id, the nearest first.
func ancestors(ctx context.Context, q *queries, org grn.GRN, id pgtype.UUID) ([]db.PageAncestorsRow, error) {
	rows, err := q.PageAncestors(ctx, db.PageAncestorsParams{OrgGrn: org.String(), ID: id})
	return rows, pgxerr.Classify(err, "read the pages above", nil, nil)
}

// hidden refuses, as unknown, a page the call does not reach: a member
// reaches nothing in the bots' memory, and a bot reaches only its home
// page and what is under it. The memory page itself is the members'
// tree's.
func hidden(ctx context.Context, q *queries, org grn.GRN, n document.Node, reach string) error {
	if n.Reserved != "" || n.Parent == "" {
		if reach != "" {
			return document.ErrUnknownNode
		}
		return nil
	}
	pid, err := nodeID(n.ID)
	if err != nil {
		return err
	}
	above, err := ancestors(ctx, q, org, pid)
	if err != nil {
		return err
	}
	inMemory, home := false, n.ID == reach
	for _, a := range above {
		inMemory = inMemory || a.Reserved.String == string(document.ReservedMemory)
		home = home || (reach != "" && uuidString(a.ID) == reach)
	}
	switch {
	case reach == "" && inMemory:
		return document.ErrUnknownNode
	case reach != "" && !(inMemory && home):
		return document.ErrUnknownNode
	}
	return nil
}

// lock locks a page of the organization and reads it; one the call
// does not reach answers as unknown.
func lock(ctx context.Context, q *queries, org grn.GRN, id, reach string) (document.Node, error) {
	pid, err := nodeID(id)
	if err != nil {
		return document.Node{}, err
	}
	row, err := q.LockNode(ctx, db.LockNodeParams{OrgGrn: org.String(), ID: pid})
	if err != nil {
		return document.Node{}, pgxerr.Classify(err, "lock page", document.ErrUnknownNode, nil)
	}
	if document.NodeKind(row.Kind) == document.NodeFile {
		f, err := q.NodeFile(ctx, pid)
		if err != nil {
			return document.Node{}, pgxerr.Classify(err, "read the page's file", nil, nil)
		}
		row.MediaType, row.MediaTypeSealed, row.FileKeyVersion, row.FileBytes = f.MediaType, f.MediaTypeSealed, f.FileKeyVersion, f.FileBytes
		row.FileID, row.BlobKeyVersion, row.BlobName, row.BlobType, row.BlobSize = f.FileID, f.BlobKeyVersion, f.BlobName, f.BlobType, f.BlobSize
	}
	n, err := q.openNode(ctx, org, db.GetNodeRow(row))
	if err != nil {
		return document.Node{}, err
	}
	// A write answers the page as it stands, with the runs it keeps.
	if n.Runs, err = q.runs(ctx, org, pid); err != nil {
		return document.Node{}, err
	}
	return n, hidden(ctx, q, org, n, reach)
}

// lockUnder locks the page a page is under and then the page, and
// answers both, the upper nil at the top. errMoved is a page that moved
// while the upper one was locked.
func lockUnder(ctx context.Context, q *queries, org grn.GRN, id string) (cur document.Node, in *document.Node, err error) {
	pid, err := nodeID(id)
	if err != nil {
		return document.Node{}, nil, err
	}
	seen, err := readHeld(ctx, q, org, pid)
	if err != nil {
		return document.Node{}, nil, err
	}
	if seen.Parent != "" {
		p, err := lock(ctx, q, org, seen.Parent, "")
		if err != nil {
			return document.Node{}, nil, err
		}
		in = &p
	}
	if cur, err = lock(ctx, q, org, id, ""); err != nil {
		return document.Node{}, nil, err
	}
	if cur.Parent != seen.Parent {
		return document.Node{}, nil, errMoved
	}
	return cur, in, nil
}

// lockInOrder locks the pages of ids that there are, the less deep
// first and then by ID, as every transaction does. The caller holds
// LockMoves and reads and refuses the pages after.
func lockInOrder(ctx context.Context, q *queries, org grn.GRN, ids ...string) error {
	type page struct {
		id    pgtype.UUID
		depth int
	}
	var pages []page
	for _, id := range ids {
		pid, err := nodeID(id)
		if err != nil {
			continue
		}
		up, err := ancestors(ctx, q, org, pid)
		if err != nil {
			return err
		}
		pages = append(pages, page{id: pid, depth: len(up)})
	}
	slices.SortFunc(pages, func(a, b page) int {
		return cmp.Or(cmp.Compare(a.depth, b.depth), bytes.Compare(a.id.Bytes[:], b.id.Bytes[:]))
	})
	for _, p := range pages {
		if _, err := q.LockNode(ctx, db.LockNodeParams{OrgGrn: org.String(), ID: p.id}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return pgxerr.Classify(err, "lock page", nil, nil)
		}
	}
	return nil
}

// above locks and reads the page a page goes under, nil for the top: a
// page the call does not reach, in the trash, of the bots' memory or of
// no such ID refuses. What may go under the skills' page is fileable's.
func above(ctx context.Context, q *queries, org grn.GRN, id, reach string) (*document.Node, error) {
	if id == "" {
		if reach != "" {
			return nil, document.ErrReserved
		}
		return nil, nil
	}
	if _, err := parentID(id, document.ErrUnknownParent); err != nil {
		return nil, err
	}
	p, err := lock(ctx, q, org, id, reach)
	if err != nil {
		if errors.Is(err, document.ErrUnknownNode) {
			return nil, document.ErrUnknownParent
		}
		return nil, err
	}
	if p.TrashedAt != nil {
		return nil, document.ErrTrashed
	}
	if p.Reserved != "" && p.Reserved != document.ReservedSkills {
		return nil, document.ErrReserved
	}
	return &p, nil
}

// fileable refuses a page of kind that goes under in where in takes no
// page of that kind: the skills' page takes pages alone.
func fileable(in *document.Node, kind document.NodeKind) error {
	if in != nil && in.Reserved == document.ReservedSkills && kind != document.NodePage {
		return document.ErrReserved
	}
	return nil
}

// holdsNoFolder refuses moving a folder under in where in holds none: a
// file page and the skills' page (ADR-0429 decision 6). Nothing moves
// under the bots' memory, which above refuses.
func holdsNoFolder(in *document.Node, moved document.Node) error {
	if in == nil || moved.Sheet == nil || !moved.Sheet.Marked() {
		return nil
	}
	if in.Kind == document.NodeFile || in.Reserved == document.ReservedSkills {
		return cowork.ErrFolder
	}
	return nil
}

// fits refuses a write that would take the organization past its
// Cowork's limit: grow is what the write adds.
func fits(ctx context.Context, q *queries, org grn.GRN, grow int64) error {
	if grow <= 0 {
		return nil
	}
	used, err := q.CoworkUsage(ctx, org.String())
	if err != nil {
		return pgxerr.Classify(err, "read Cowork usage", nil, nil)
	}
	if used+grow > document.SpaceLimitBytes {
		return document.ErrFull
	}
	return nil
}

// checkRoom refuses a value of the built-in `room` that is not a chat
// room of the organization outside the trash.
func checkRoom(ctx context.Context, q *queries, org grn.GRN, props document.Properties) error {
	raw, ok := props[string(cowork.PropertyRoom)]
	if !ok {
		return nil
	}
	v, ok := cowork.Definitions(nil)[cowork.PropertyRoom].Parse(raw)
	if !ok || v.String() == "" {
		return nil
	}
	id, err := nodeID(v.String())
	if err != nil {
		return document.ErrRoom
	}
	row, err := q.GetNode(ctx, db.GetNodeParams{OrgGrn: org.String(), ID: id})
	if err != nil {
		return pgxerr.Classify(err, "read the room", document.ErrRoom, nil)
	}
	if document.NodeKind(row.Kind) != document.NodeChatRoom || row.TrashedAt.Valid {
		return document.ErrRoom
	}
	return nil
}

func refreshSize(ctx context.Context, q *queries, id pgtype.UUID) (int64, error) {
	size, err := q.RefreshNodeSize(ctx, id)
	return size, pgxerr.Classify(err, "count page size", nil, nil)
}

// roomFor refuses a page under a page that holds as many children as
// a query opens.
func roomFor(ctx context.Context, q *queries, org grn.GRN, parent pgtype.UUID) error {
	count, err := q.CountPageChildren(ctx, db.CountPageChildrenParams{OrgGrn: org.String(), Parent: parent})
	if err != nil {
		return pgxerr.Classify(err, "count children", nil, nil)
	}
	if count >= cowork.MaxChildren {
		return document.ErrPageFull
	}
	return nil
}

// positionAt answers the position of a page that goes under parent
// after the sibling after, first where after is empty, and where that
// sits among the others. moving is the page being moved, which is not
// one of the siblings it goes among.
func positionAt(ctx context.Context, q *queries, org grn.GRN, parent pgtype.UUID, after string, moving pgtype.UUID) (position, from, to string, err error) {
	afterID := zeroID
	if after != "" {
		if afterID, err = parentID(after, document.ErrUnknownAfter); err != nil {
			return "", "", "", err
		}
		if afterID == moving {
			return "", "", "", document.ErrUnknownAfter
		}
	}
	row, err := q.PageInsertPosition(ctx, db.PageInsertPositionParams{
		OrgGrn: org.String(), AfterID: afterID, Parent: parent, Moving: moving,
	})
	if err != nil {
		return "", "", "", pgxerr.Classify(err, "read the siblings", nil, nil)
	}
	if after != "" && !row.AfterFound {
		return "", "", "", document.ErrUnknownAfter
	}
	position = document.PositionBetween(row.AfterPosition, row.BeforePosition)
	if after != "" {
		if err := respaceTied(ctx, q, org, parent, afterID, moving, row.AfterPosition, position, row.BeforePosition); err != nil {
			return "", "", "", err
		}
	}
	return position, row.AfterPosition, row.BeforePosition, nil
}

// respaceTied makes room after afterID where siblings listed after it
// hold its own position, as pages made first before the memory page was
// left out of the reading do: they go on, in the order they are listed,
// between position and before, the next position above theirs.
func respaceTied(ctx context.Context, q *queries, org grn.GRN, parent, afterID, moving pgtype.UUID, held, position, before string) error {
	tied, err := q.SiblingsTiedAfter(ctx, db.SiblingsTiedAfterParams{
		OrgGrn: org.String(), Parent: parent, Position: held, AfterID: afterID, Moving: moving,
	})
	if err != nil {
		return pgxerr.Classify(err, "read the siblings", nil, nil)
	}
	for _, id := range tied {
		position = document.PositionBetween(position, before)
		if err := q.RespacePage(ctx, db.RespacePageParams{OrgGrn: org.String(), ID: id, Position: position}); err != nil {
			return pgxerr.Classify(err, "move a sibling on", nil, nil)
		}
	}
	return nil
}

// Children implements document.NodeStore.
func (s *Store) Children(ctx context.Context, org grn.GRN, parent string, without document.Without, after document.Cursor, limit int) ([]document.Node, error) {
	return untemplated(after, limit,
		func(n document.Node) document.Cursor { return document.Cursor{Position: n.Position, ID: n.ID} },
		func(after document.Cursor) ([]document.Node, error) {
			return s.children(ctx, org, parent, without, after, limit)
		})
}

// Templates implements document.NodeStore. A template is at the top,
// and which page is one is told by its sheet, so the answer opens every
// page there.
func (s *Store) Templates(ctx context.Context, org grn.GRN) ([]document.Node, error) {
	out := []document.Node{}
	var after document.Cursor
	for {
		batch, err := s.children(ctx, org, "", document.Without{}, after, document.ChildrenPerPage)
		if err != nil {
			return nil, err
		}
		for _, n := range batch {
			if n.IsTemplate() {
				out = append(out, n)
			}
		}
		if len(batch) < document.ChildrenPerPage {
			return out, nil
		}
		last := batch[len(batch)-1]
		after = document.Cursor{Position: last.Position, ID: last.ID}
	}
}

// listed is nodes without the templates, which no list of pages holds
// (garam ADR-0436).
func listed(nodes []document.Node) []document.Node {
	return slices.DeleteFunc(nodes, document.Node.IsTemplate)
}

// listedUpTo is the first most pages that are no template. read answers
// the first pages of one order, at most as many as it is asked for; it
// is asked again for as many more as were templates.
func listedUpTo(most int, read func(most int) ([]document.Node, error)) ([]document.Node, error) {
	for asked := most; ; {
		rows, err := read(asked)
		if err != nil {
			return nil, err
		}
		full, got := len(rows) == asked, len(rows)
		out := listed(rows)
		if !full || len(out) >= most {
			return out[:min(len(out), most)], nil
		}
		asked += got - len(out)
	}
}

// untemplated reads with next until limit pages that are no template
// are read or none is left, so that a reader that takes a short answer
// for the last one is not misled.
func untemplated(after document.Cursor, limit int, cursor func(document.Node) document.Cursor,
	next func(after document.Cursor) ([]document.Node, error)) ([]document.Node, error) {
	var out []document.Node
	for {
		batch, err := next(after)
		if err != nil {
			return nil, err
		}
		more := limit > 0 && len(batch) == limit
		if more {
			after = cursor(batch[len(batch)-1])
		}
		if out == nil {
			out = listed(batch)
		} else {
			out = append(out, listed(batch)...)
		}
		if !more || len(out) >= limit {
			return out[:min(len(out), max(limit, 0))], nil
		}
	}
}

func (s *Store) children(ctx context.Context, org grn.GRN, parent string, without document.Without, after document.Cursor, limit int) ([]document.Node, error) {
	var out []document.Node
	err := s.tx(ctx, org, "list pages", func(q *queries) error {
		pid, err := parentID(parent, document.ErrUnknownNode)
		if err != nil {
			return err
		}
		if parent != "" {
			p, err := lock(ctx, q, org, parent, "")
			if err != nil {
				return err
			}
			if p.Reserved != "" && p.Reserved != document.ReservedSkills {
				return document.ErrReserved
			}
		}
		afterID := zeroID
		if after.ID != "" {
			if afterID, err = nodeID(after.ID); err != nil {
				return err
			}
		}
		rows, err := q.ListPageChildren(ctx, db.ListPageChildrenParams{
			OrgGrn: org.String(), Parent: pid, WithoutTasks: without.Tasks, WithoutFiles: without.Files,
			AfterPosition: after.Position, AfterID: afterID, Max: int32(limit),
		})
		if err != nil {
			return pgxerr.Classify(err, "list pages", nil, nil)
		}
		out, err = openNodes(ctx, q, org, rows, func(r db.ListPageChildrenRow) db.GetNodeRow { return db.GetNodeRow(r) })
		return err
	})
	return out, err
}

// AllChildren implements document.NodeStore: the children a view opens,
// at most as many as a page may hold.
func (s *Store) AllChildren(ctx context.Context, org grn.GRN, parent string) ([]document.Node, error) {
	var out []document.Node
	var after document.Cursor
	for {
		batch, err := s.Children(ctx, org, parent, document.Without{}, after, document.ChildrenPerPage)
		if err != nil {
			return nil, err
		}
		out = append(out, batch...)
		if len(batch) < document.ChildrenPerPage || len(out) >= cowork.MaxChildren {
			return out, nil
		}
		last := batch[len(batch)-1]
		after = document.Cursor{Position: last.Position, ID: last.ID}
	}
}

// Recent implements document.NodeStore.
func (s *Store) Recent(ctx context.Context, org grn.GRN, drawers []string, after document.Cursor, limit int) ([]document.Node, error) {
	afterID := zeroID
	if after.ID != "" {
		var err error
		if afterID, err = nodeID(after.ID); err != nil {
			return nil, err
		}
	}
	// Never nil: the query would leave out every file under a null array.
	left := make([]pgtype.UUID, 0, len(drawers))
	for _, id := range drawers {
		did, err := nodeID(id)
		if err != nil {
			return nil, err
		}
		left = append(left, did)
	}
	q := s.reads()
	return untemplated(after, limit, byChange, func(after document.Cursor) ([]document.Node, error) {
		if after.ID != "" {
			var err error
			if afterID, err = nodeID(after.ID); err != nil {
				return nil, err
			}
		}
		rows, err := q.ListRecentPages(ctx, db.ListRecentPagesParams{
			OrgGrn: org.String(), AfterID: afterID, AfterAt: pgtype.Timestamptz{Time: after.At, Valid: true}, Drawers: left, Max: int32(limit),
		})
		if err != nil {
			return nil, pgxerr.Classify(err, "list the latest pages", nil, nil)
		}
		return openNodes(ctx, q, org, rows, func(r db.ListRecentPagesRow) db.GetNodeRow { return db.GetNodeRow(r) })
	})
}

// Files implements document.NodeStore.
func (s *Store) Files(ctx context.Context, org grn.GRN, after document.Cursor, limit int) ([]document.Node, error) {
	afterID := zeroID
	if after.ID != "" {
		var err error
		if afterID, err = nodeID(after.ID); err != nil {
			return nil, err
		}
	}
	q := s.reads()
	rows, err := q.ListFilePages(ctx, db.ListFilePagesParams{
		OrgGrn: org.String(), AfterID: afterID, AfterAt: pgtype.Timestamptz{Time: after.At, Valid: true}, Max: int32(limit),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list the files", nil, nil)
	}
	return openNodes(ctx, q, org, rows, func(r db.ListFilePagesRow) db.GetNodeRow { return db.GetNodeRow(r) })
}

// Drawers implements document.NodeStore.
func (s *Store) Drawers(ctx context.Context, org grn.GRN) ([]string, error) {
	q := s.reads()
	rows, err := q.PageSheets(ctx, org.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "read the sheets of the pages", nil, nil)
	}
	out := []string{}
	for _, r := range rows {
		sheet, err := q.nodeSheet(ctx, org, db.NodeSheetsRow(r))
		if err != nil {
			return nil, err
		}
		if cowork.IsFolder(cowork.PageKindPage, sheet) {
			out = append(out, uuidString(r.ID))
		}
	}
	return out, nil
}

// Trash implements document.NodeStore.
func (s *Store) Trash(ctx context.Context, org grn.GRN) ([]document.Node, error) {
	var out []document.Node
	err := s.tx(ctx, org, "list the trash", func(q *queries) error {
		rows, err := q.ListPageTrash(ctx, db.ListPageTrashParams{OrgGrn: org.String(), Max: document.TreeNodes})
		if err != nil {
			return pgxerr.Classify(err, "list the trash", nil, nil)
		}
		out, err = openNodes(ctx, q, org, rows, func(r db.ListPageTrashRow) db.GetNodeRow { return db.GetNodeRow(r) })
		return err
	})
	return out, err
}

// Node implements document.NodeStore.
func (s *Store) Node(ctx context.Context, org grn.GRN, id string) (document.Node, error) {
	return s.node(ctx, org, id, "")
}

func (s *Store) node(ctx context.Context, org grn.GRN, id, reach string) (document.Node, error) {
	pid, err := nodeID(id)
	if err != nil {
		return document.Node{}, err
	}
	q := s.reads()
	n, err := readHeld(ctx, q, org, pid)
	if err != nil {
		return document.Node{}, err
	}
	if err := hidden(ctx, q, org, n, reach); err != nil {
		return document.Node{}, err
	}
	runs, err := q.runs(ctx, org, pid)
	n.Runs = runs
	return n, err
}

// CreateNode implements document.NodeStore.
func (s *Store) CreateNode(ctx context.Context, org grn.GRN, author string, d document.NodeDraft) (document.Node, error) {
	var made document.Node
	err := s.tx(ctx, org, "create page", func(q *queries) error {
		if err := holdReach(ctx, q, org, d.Parent, d.Given); err != nil {
			return err
		}
		var err error
		drafted, err := draftFrom(ctx, q, org, d)
		if err != nil {
			return err
		}
		if made, err = s.create(ctx, q, org, author, drafted, "", nil); err != nil || d.TemplateOf == "" {
			return err
		}
		// A template starts as its maker's, who shares it with whoever is
		// to use it (garam ADR-0436 decision 3).
		return list(ctx, q, org, author, made.ID, []document.ShareDraft{{Recipient: author, Role: document.RoleManage}})
	})
	return made, err
}

// draftFrom is d, drafted from the page it names where it saves a
// template or starts from one.
func draftFrom(ctx context.Context, q *queries, org grn.GRN, d document.NodeDraft) (document.NodeDraft, error) {
	source := cmp.Or(d.TemplateOf, d.FromTemplate)
	if source == "" {
		return d, nil
	}
	src, err := lock(ctx, q, org, source, "")
	if err != nil {
		return d, err
	}
	if d.TemplateOf != "" {
		return document.SaveAsTemplate(src)
	}
	return document.StartFrom(src, d.Parent, d.After)
}

// create makes a page in the transaction of q, in the bots' memory
// only under the home page reach. start makes it a task by a move, nil
// where that follows from its values.
func (s *Store) create(ctx context.Context, q *queries, org grn.GRN, author string, d document.NodeDraft, reach string, start func(document.Node) (document.Node, *document.TaskWrite, error)) (document.Node, error) {
	return s.createAs(ctx, q, org, newID(), author, d, nil, reach, start)
}

// createAs is create of the page id, which has file where it is set.
func (s *Store) createAs(ctx context.Context, q *queries, org grn.GRN, id pgtype.UUID, author string, d document.NodeDraft, file *document.FileInfo, reach string, start func(document.Node) (document.Node, *document.TaskWrite, error)) (document.Node, error) {
	in, err := above(ctx, q, org, d.Parent, reach)
	if err != nil {
		return document.Node{}, err
	}
	if d.Properties, err = d.Given.Values(d.Properties); err != nil {
		return document.Node{}, err
	}
	d, err = d.Prepare(in)
	if err != nil {
		return document.Node{}, err
	}
	if err := fileable(in, d.Kind); err != nil {
		return document.Node{}, err
	}
	if err := checkRoom(ctx, q, org, d.Properties); err != nil {
		return document.Node{}, err
	}
	parent, err := parentID(d.Parent, document.ErrUnknownParent)
	if err != nil {
		return document.Node{}, err
	}
	if err := roomFor(ctx, q, org, parent); err != nil {
		return document.Node{}, err
	}
	position, _, _, err := positionAt(ctx, q, org, parent, d.After, zeroID)
	if err != nil {
		return document.Node{}, err
	}
	made := document.Node{
		ID: uuidString(id), Parent: d.Parent, Position: position, Title: d.Title, Kind: d.Kind, Body: *d.Body, File: file,
		Properties: d.Properties, Sheet: d.Sheet, Links: document.Links(*d.Body), Author: author, Editor: author, Version: 1, Outside: d.Outside,
	}
	// A template's definitions never make it a drawer to the node
	// operations.
	made.OwnSheet = d.Sheet != nil && !d.Drawer && (d.Sheet.AsTemplate || cowork.MadeForOwn(false, nil, *d.Sheet))
	var task *document.TaskWrite
	if start != nil {
		made, task, err = start(made)
	} else {
		task, err = written(ctx, q, org, parent, nil, &made, true)
	}
	if err != nil {
		return document.Node{}, err
	}
	if err := q.keepsTask(document.Node{}, made); err != nil {
		return document.Node{}, err
	}
	bytes, err := weight(made)
	if err != nil {
		return document.Node{}, err
	}
	if err := fits(ctx, q, org, 2*bytes); err != nil {
		return document.Node{}, err
	}
	row, err := q.insertNode(ctx, org, id, parent, made)
	if err != nil {
		return document.Node{}, err
	}
	made.CreatedAt, made.ChangedAt, made.Outside = row.CreatedAt.Time, row.ChangedAt.Time, row.Outside
	if made.Size, err = refreshSize(ctx, q, id); err != nil {
		return document.Node{}, err
	}
	if err := s.record(ctx, q, org, nil, made, write{kind: kindCreate, quiet: d.Quiet}, unrevised); err != nil {
		return document.Node{}, err
	}
	if err := recordTask(ctx, q, org, made, task); err != nil {
		return document.Node{}, err
	}
	if err := give(ctx, q, org, author, made, d.Given.Shares); err != nil {
		return document.Node{}, err
	}
	memory, err := underMemory(ctx, q, org, row.ID)
	if err != nil {
		return document.Node{}, err
	}
	return made, planWakes(ctx, q, org, made, memory)
}

// underMemory says whether the page id is under the bots' memory.
func underMemory(ctx context.Context, q *queries, org grn.GRN, id pgtype.UUID) (bool, error) {
	up, err := ancestors(ctx, q, org, id)
	if err != nil {
		return false, err
	}
	for _, a := range up {
		if a.Reserved.String == string(document.ReservedMemory) {
			return true, nil
		}
	}
	return false, nil
}

// ChangeNode implements document.NodeStore. The page's row is locked
// while the change is merged, so two editors' changes are applied one
// after the other and the second is merged into the first.
func (s *Store) ChangeNode(ctx context.Context, org grn.GRN, editor, id string, c document.NodeChange) (document.Node, error) {
	return s.change(ctx, org, editor, id, c, "")
}

// change changes a page the call reaches; a bot's home page itself is
// not changed.
func (s *Store) change(ctx context.Context, org grn.GRN, editor, id string, c document.NodeChange, reach string) (document.Node, error) {
	var next document.Node
	err := s.tx(ctx, org, "change page", func(q *queries) error {
		cur, err := lock(ctx, q, org, id, reach)
		if err != nil {
			return err
		}
		if cur.ID == reach {
			return document.ErrReserved
		}
		next, err = s.changeHeld(ctx, q, org, editor, cur, c)
		return err
	})
	return next, err
}

// changeHeld changes cur, which q's transaction holds locked.
func (s *Store) changeHeld(ctx context.Context, q *queries, org grn.GRN, editor string, cur document.Node, c document.NodeChange) (document.Node, error) {
	old := func(v int) (string, error) {
		was, err := s.versionAt(ctx, q, org, cur, v, nil)
		// A version below the current one is missing only where the
		// pushes of an editor took it over before each change was kept,
		// or longer ago than the changes are: what was read there has
		// changed since.
		if errors.Is(err, document.ErrHistory) || errors.Is(err, document.ErrVersion) && v < cur.Version {
			return "", document.ErrConflict
		}
		return was.Body, err
	}
	next, err := document.ApplyNode(cur, editor, c, old)
	if err != nil {
		return document.Node{}, err
	}
	return next, s.keep(ctx, q, org, cur, &next, write{kind: kindEdit})
}

// planWakes keeps the wakes a meeting owes at its start, replacing what
// it owed before: one for each person or bot it calls on, while the
// start is still to come. A meeting in the bots' memory owes none.
// What a later move or trash changes is read again when the wake is
// taken, so nothing is planned for it here.
func planWakes(ctx context.Context, q *queries, org grn.GRN, n document.Node, inMemory bool) error {
	pid, err := nodeID(n.ID)
	if err != nil {
		return err
	}
	if err := q.DeleteNodeWakes(ctx, pid); err != nil {
		return pgxerr.Classify(err, "forget a meeting's wakes", nil, nil)
	}
	at, ok := document.Starts(n)
	if !ok || n.IsTemplate() || !at.After(time.Now()) || inMemory {
		return nil
	}
	for _, who := range document.CalledOn(n) {
		if _, err := grn.Parse(who); err != nil {
			continue
		}
		if err := q.insertWake(ctx, org, pid, who, pgtype.Timestamptz{Time: at, Valid: true}); err != nil {
			return err
		}
	}
	return nil
}

// SetProperties implements document.NodeStore.
func (s *Store) SetProperties(ctx context.Context, org grn.GRN, editor, id string, over int, patch map[string]json.RawMessage) (document.Node, error) {
	return s.AssignPage(ctx, org, editor, id, over, patch, document.Given{})
}

// AssignPage implements document.TaskStore.
func (s *Store) AssignPage(ctx context.Context, org grn.GRN, editor, id string, over int, patch map[string]json.RawMessage, given document.Given) (document.Node, error) {
	var next document.Node
	err := s.tx(ctx, org, "set properties", func(q *queries) error {
		if err := holdReach(ctx, q, org, id, given); err != nil {
			return err
		}
		cur, in, err := lockUnder(ctx, q, org, id)
		if err != nil {
			return err
		}
		patch, err := given.Values(patch)
		if err != nil {
			return err
		}
		if next, err = document.ApplyProperties(cur, in, editor, over, patch); err != nil {
			return err
		}
		if err := checkRoom(ctx, q, org, next.Properties); err != nil {
			return err
		}
		_, status := patch[string(cowork.PropertyStatus)]
		if err := s.keep(ctx, q, org, cur, &next, write{kind: kindProperties, status: status}); err != nil {
			return err
		}
		if err := give(ctx, q, org, editor, cur, given.Shares); err != nil {
			return err
		}
		memory, err := underMemory(ctx, q, org, mustID(cur.ID))
		if err != nil {
			return err
		}
		return planWakes(ctx, q, org, next, memory)
	})
	return next, err
}

func mustID(id string) pgtype.UUID {
	pid, _ := nodeID(id)
	return pid
}

// ChangeLegacy applies a deprecated node change's body, values and
// sheet in one transaction, so a refused part leaves none of it. A
// client's version guards the values and the sheet, which are replaced
// whole, and the body, which is merged over it.
func (s *Store) ChangeLegacy(ctx context.Context, org grn.GRN, editor, id string, c document.LegacyChange) (document.Node, error) {
	var next document.Node
	err := s.tx(ctx, org, "change page", func(q *queries) error {
		if err := holdReach(ctx, q, org, id, c.Given); err != nil {
			return err
		}
		if c.Sheet != nil {
			if err := q.LockMoves(ctx, org.String()); err != nil {
				return pgxerr.Classify(err, "lock moves", nil, nil)
			}
		}
		cur, in, err := lockUnder(ctx, q, org, id)
		if err != nil {
			return err
		}
		if len(c.Patch) > 0 || c.Sheet != nil {
			if err := document.CheckVersion(cur, c.Version); err != nil {
				return err
			}
		}
		next = cur
		if c.Body != nil {
			held, err := s.changeHeld(ctx, q, org, editor, next, document.NodeChange{Body: c.Body, Version: c.Version})
			switch {
			case err == nil:
				next = held
			case !errors.Is(err, document.ErrNoChange):
				return err
			}
		}
		if len(c.Patch) > 0 {
			patch, err := c.Given.Values(c.Patch)
			if err != nil {
				return err
			}
			set, err := document.ApplyProperties(next, in, editor, 0, patch)
			switch {
			case err == nil:
				if err := checkRoom(ctx, q, org, set.Properties); err != nil {
					return err
				}
				if err := s.keep(ctx, q, org, next, &set, write{kind: kindProperties}); err != nil {
					return err
				}
				if err := give(ctx, q, org, editor, cur, c.Given.Shares); err != nil {
					return err
				}
				next = set
			case !errors.Is(err, document.ErrNoChange):
				return err
			}
		}
		if c.Sheet != nil {
			if err := document.CheckDrawerWrite(next); err != nil {
				return err
			}
			set, err := document.ApplySheet(next, in, editor, c.Sheet(next.Sheet), next.Version)
			// The same sheet over a page it did not make a drawer still
			// changes what the page is.
			if errors.Is(err, document.ErrNoChange) && next.OwnSheet {
				set, err = next, nil
				set.Editor, set.Version = editor, next.Version+1
			}
			switch {
			case err == nil:
				// A write of a drawer says the page is one.
				set.OwnSheet = false
				if err := s.keep(ctx, q, org, next, &set, write{kind: kindSheet}); err != nil {
					return err
				}
				loses, err := answered(ctx, q, org, c.Writable)
				if err != nil {
					return err
				}
				if err := s.refit(ctx, q, org, set, write{loses: loses}); err != nil {
					return err
				}
				next = set
			case !errors.Is(err, document.ErrNoChange):
				return err
			}
		}
		if next.Version == cur.Version {
			return document.ErrNoChange
		}
		memory, err := underMemory(ctx, q, org, mustID(cur.ID))
		if err != nil {
			return err
		}
		return planWakes(ctx, q, org, next, memory)
	})
	return next, err
}

// ChangeSheet implements document.NodeStore. The values the children
// hold that the new properties no longer read are dropped from those
// the editor may write.
func (s *Store) ChangeSheet(ctx context.Context, org grn.GRN, editor, id string, sheet cowork.Sheet, version int, writable map[string]string) (document.Node, error) {
	var next document.Node
	err := s.tx(ctx, org, "change sheet", func(q *queries) error {
		if err := q.LockMoves(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "lock moves", nil, nil)
		}
		cur, in, err := lockUnder(ctx, q, org, id)
		if err != nil {
			return err
		}
		if next, err = document.ApplySheet(cur, in, editor, sheet, version); err != nil {
			return err
		}
		if err := s.keep(ctx, q, org, cur, &next, write{kind: kindSheet}); err != nil {
			return err
		}
		loses, err := answered(ctx, q, org, writable)
		if err != nil {
			return err
		}
		return s.refit(ctx, q, org, next, write{loses: loses})
	})
	return next, err
}

// answered is which children a caller asked about may lose a value: the
// ones among writable, each while its reach is the one it was answered
// for. One restricted or shared otherwise since keeps what it has. The
// organization's lock (LockMoves) is held, so the reach stays as it is
// read.
func answered(ctx context.Context, q *queries, org grn.GRN, writable map[string]string) (func(id string) bool, error) {
	held, err := reaches(ctx, q, org, slices.Collect(maps.Keys(writable)))
	return func(id string) bool {
		reach, asked := writable[id]
		return asked && held[id] == reach
	}, err
}

// refit keeps, in each child of the page in that with.loses names, the
// values the properties of its sheet hold. A child that loses one
// changed with the sheet, by who changed that and for what they did:
// with is the write that changed it. Any other child keeps what it has:
// it is shown none of it while no property defines it (document.Shown),
// and has it again where one does.
func (s *Store) refit(ctx context.Context, q *queries, org grn.GRN, in document.Node, with write) error {
	rows, err := q.ChildProperties(ctx, db.ChildPropertiesParams{OrgGrn: org.String(), Parent: mustID(in.ID)})
	if err != nil {
		return pgxerr.Classify(err, "read children", nil, nil)
	}
	for _, r := range rows {
		id := uuidString(r.ID)
		if with.loses == nil || !with.loses(id) {
			continue
		}
		held, err := q.childProperties(ctx, org, id, r.KeyVersion, r.Properties, r.PropertiesSealed)
		if err != nil {
			return err
		}
		// Without the child's own sheet first, so that only a child that
		// may lose a value is read whole.
		if len(document.Fit(&in, nil, held)) == len(held) {
			continue
		}
		cur, err := readHeld(ctx, q, org, r.ID)
		if err != nil {
			return err
		}
		if len(document.Fit(&in, cur.Sheet, held)) == len(held) {
			continue
		}
		next := cur
		next.Properties, next.Editor, next.Version = document.Fit(&in, cur.Sheet, cur.Properties), in.Editor, cur.Version+1
		if err := s.keep(ctx, q, org, cur, &next, write{kind: kindProperties, why: with.why, quiet: true}); err != nil {
			return err
		}
	}
	return nil
}

// reaches answers the reach of each of the pages ids, by its ID.
func reaches(ctx context.Context, q *queries, org grn.GRN, ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	uuids := make([]pgtype.UUID, len(ids))
	for i, id := range ids {
		uuids[i] = mustID(id)
	}
	rows, err := q.NodesReach(ctx, db.NodesReachParams{OrgGrn: org.String(), Ids: uuids})
	if err != nil {
		return nil, pgxerr.Classify(err, "read who the pages reach", nil, nil)
	}
	for _, r := range rows {
		out[uuidString(r.ID)] = r.Reach
	}
	return out, nil
}

// Unfitted implements document.NodeStore.
func (s *Store) Unfitted(ctx context.Context, org grn.GRN, id string, sheet func(cur *cowork.Sheet) cowork.Sheet) (map[string]string, error) {
	in, err := s.Node(ctx, org, id)
	if err != nil {
		return nil, err
	}
	next := sheet(in.Sheet)
	in.Sheet = &next
	q := s.reads()
	rows, err := q.ReadChildProperties(ctx, db.ReadChildPropertiesParams{OrgGrn: org.String(), Parent: mustID(in.ID)})
	if err != nil {
		return nil, pgxerr.Classify(err, "read children", nil, nil)
	}
	var ids []string
	held := map[string]document.Properties{}
	for _, r := range rows {
		id := uuidString(r.ID)
		props, err := q.childProperties(ctx, org, id, r.KeyVersion, r.Properties, r.PropertiesSealed)
		if err != nil {
			return nil, err
		}
		if len(document.Fit(&in, nil, props)) != len(props) {
			held[id] = props
		}
	}
	// A child keeps what its own sheet defines, whatever its parent's says.
	own, err := s.ParentSheets(ctx, org, slices.Collect(maps.Keys(held)))
	if err != nil {
		return nil, err
	}
	for id, props := range held {
		if len(document.Fit(&in, own[id], props)) != len(props) {
			ids = append(ids, id)
		}
	}
	return reaches(ctx, q, org, ids)
}

// ParentSheets implements document.NodeStore.
func (s *Store) ParentSheets(ctx context.Context, org grn.GRN, ids []string) (map[string]*cowork.Sheet, error) {
	out := map[string]*cowork.Sheet{}
	uuids := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		if pid, err := nodeID(id); err == nil {
			uuids = append(uuids, pid)
		}
	}
	if len(uuids) == 0 {
		return out, nil
	}
	q := s.reads()
	rows, err := q.NodeSheets(ctx, db.NodeSheetsParams{OrgGrn: org.String(), Ids: uuids})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the sheets above the pages", nil, nil)
	}
	for _, r := range rows {
		if out[uuidString(r.ID)], err = q.nodeSheet(ctx, org, r); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// sameChain refuses unless the pages shared only to those listed among
// the page pid and the pages above it are the ones checked, none for the
// top: what a caller was asked about is what the write holds to. The
// organization's lock (LockMoves) is held, so they stay so.
func sameChain(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID, checked []string) error {
	var held []string
	if pid.Valid {
		rows, err := q.ListedChain(ctx, db.ListedChainParams{OrgGrn: org.String(), ID: pid})
		if err != nil {
			return pgxerr.Classify(err, "read the restrictions above the page", nil, nil)
		}
		held = uuidStrings(rows)
	}
	return sameIDs(held, checked)
}

// sameIDs refuses unless held and checked name the same pages.
func sameIDs(held, checked []string) error {
	held, checked = slices.Clone(held), slices.Clone(checked)
	slices.Sort(held)
	slices.Sort(checked)
	if !slices.Equal(held, checked) {
		return document.ErrSubtreeChanged
	}
	return nil
}

// raisesNobody refuses with ErrMoveGains where the page pid, put under
// parent, would give anybody a higher role on it than now. What is under
// it takes what it gives, so it is asked for them too. A page shared only
// to those listed gives what its list does wherever it is, and nothing is
// shared at the top. The restrictions above both places are the same or
// the caller was asked to manage the page (sameChain), so they hold a
// role as low there as here. The organization's lock (LockMoves), which a
// share takes too, is held.
func raisesNobody(ctx context.Context, q *queries, org grn.GRN, pid, parent pgtype.UUID) error {
	if !parent.Valid {
		return nil
	}
	listed, err := q.NodeListedOnly(ctx, db.NodeListedOnlyParams{ID: pid, OrgGrn: org.String()})
	if err != nil || listed {
		return pgxerr.Classify(err, "read the page's restriction", document.ErrUnknownNode, nil)
	}
	held, err := sharesReaching(ctx, q, org, pid)
	if err != nil {
		return err
	}
	joins, err := sharesReaching(ctx, q, org, parent)
	if err != nil {
		return err
	}
	everyone, err := q.CoworkDefaultRole(ctx, org.String())
	if err != nil {
		return pgxerr.Classify(err, "read the organization's default role", nil, nil)
	}
	if document.Raises(held, joins, document.ShareRole(everyone)) {
		return document.ErrMoveGains
	}
	return nil
}

// sharesReaching reads the shares that reach the page pid and what is
// under it: its own and those of the pages above it.
func sharesReaching(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID) ([]document.ShareDraft, error) {
	rows, err := q.SharesReaching(ctx, db.SharesReachingParams{OrgGrn: org.String(), ID: pid})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the shares that reach the page", nil, nil)
	}
	out := make([]document.ShareDraft, 0, len(rows))
	for _, r := range rows {
		out = append(out, document.ShareDraft{Recipient: r.RecipientGrn, Role: document.ShareRole(r.Role)})
	}
	return out, nil
}

// keepsManagers runs change and refuses it with ErrNoManager where it
// leaves a page shared only to those listed, pid or one under it, with
// nobody to manage it that had somebody before (ADR-0373 decision 6).
func keepsManagers(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID, change func() error) error {
	params := db.UnmanagedWithinParams{OrgGrn: org.String(), ID: pid}
	before, err := q.UnmanagedWithin(ctx, params)
	if err != nil {
		return pgxerr.Classify(err, "read who manages the pages", nil, nil)
	}
	if err := change(); err != nil {
		return err
	}
	after, err := q.UnmanagedWithin(ctx, params)
	if err != nil {
		return pgxerr.Classify(err, "read who manages the pages", nil, nil)
	}
	if slices.ContainsFunc(after, func(id pgtype.UUID) bool { return !slices.Contains(before, id) }) {
		return document.ErrNoManager
	}
	return nil
}

// moveTo puts cur under parent, whose page is in, at position, keeping
// the values the new parent's properties read.
func (s *Store) moveTo(ctx context.Context, q *queries, org grn.GRN, editor string, cur document.Node, parent pgtype.UUID, in *document.Node, position, kind string) (document.Node, error) {
	pid, _ := nodeID(cur.ID)
	if uuidString(parent) != cur.Parent {
		fitted := cur
		fitted.Properties = document.Fit(in, cur.Sheet, cur.Properties)
		if err := q.setNodeContent(ctx, org, fitted); err != nil {
			return document.Node{}, err
		}
	}
	if err := q.MovePage(ctx, db.MovePageParams{
		OrgGrn: org.String(), ID: pid, Parent: parent, Position: position, EditorGrn: editor,
	}); err != nil {
		return document.Node{}, pgxerr.Classify(err, "move page", nil, nil)
	}
	return s.recordHeld(ctx, q, org, cur, kind)
}

// readHeld reads a page back in the transaction that changed it.
func readHeld(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID) (document.Node, error) {
	row, err := q.GetNode(ctx, db.GetNodeParams{OrgGrn: org.String(), ID: pid})
	if err != nil {
		return document.Node{}, pgxerr.Classify(err, "read page", document.ErrUnknownNode, nil)
	}
	return q.openNode(ctx, org, row)
}

// movedPage is a page as a move leaves it, and what the move changes of
// who may reach it.
type movedPage struct {
	node   document.Node
	effect document.MoveEffect
}

// move is the move itself, which MoveNode makes and PreviewMoveNode
// makes and takes back.
func (s *Store) move(ctx context.Context, q *queries, org grn.GRN, editor, id string, m document.NodeMove) (movedPage, error) {
	var none movedPage
	if err := q.LockMoves(ctx, org.String()); err != nil {
		return none, pgxerr.Classify(err, "lock moves", nil, nil)
	}
	if err := lockInOrder(ctx, q, org, id, m.Parent); err != nil {
		return none, err
	}
	cur, err := lock(ctx, q, org, id, "")
	if err != nil {
		return none, err
	}
	if cur.Reserved != "" {
		return none, document.ErrReserved
	}
	if cur.TrashedAt != nil {
		return none, document.ErrTrashed
	}
	in, err := above(ctx, q, org, m.Parent, "")
	if err != nil {
		return none, err
	}
	// A template is moved under no page, and no page under one (garam
	// ADR-0436).
	if m.Parent != "" && (cur.IsTemplate() || in.IsTemplate()) {
		return none, cowork.ErrTemplate
	}
	if err := fileable(in, cur.Kind); err != nil {
		return none, err
	}
	pid, _ := nodeID(cur.ID)
	parent, err := parentID(m.Parent, document.ErrUnknownParent)
	if err != nil {
		return none, err
	}
	was, _ := parentID(cur.Parent, document.ErrUnknownParent)
	if err := sameChain(ctx, q, org, was, m.Left); err != nil {
		return none, err
	}
	if err := sameChain(ctx, q, org, parent, m.Joined); err != nil {
		return none, err
	}
	if m.Parent != "" {
		if m.Parent == cur.ID {
			return none, document.ErrIntoSelf
		}
		up, err := ancestors(ctx, q, org, mustID(m.Parent))
		if err != nil {
			return none, err
		}
		for _, a := range up {
			if a.ID == pid {
				return none, document.ErrIntoSelf
			}
		}
	}
	if m.Parent != cur.Parent {
		// A folder already under such a place still moves among its siblings.
		if err := holdsNoFolder(in, cur); err != nil {
			return none, err
		}
		if !m.Manages {
			if err := raisesNobody(ctx, q, org, pid, parent); err != nil {
				return none, err
			}
		}
		if err := roomFor(ctx, q, org, parent); err != nil {
			return none, err
		}
	}
	position, from, to, err := positionAt(ctx, q, org, parent, m.After, pid)
	if err != nil {
		return none, err
	}
	if m.Parent == cur.Parent && cur.Position > from && (to == "" || cur.Position < to) {
		return none, document.ErrNoChange
	}
	before, err := accessOf(ctx, q, org, pid)
	if err != nil {
		return none, err
	}
	everyone, err := q.CoworkDefaultRole(ctx, org.String())
	if err != nil {
		return none, pgxerr.Classify(err, "read the organization's default role", nil, nil)
	}
	var moved document.Node
	err = keepsManagers(ctx, q, org, pid, func() error {
		moved, err = s.moveTo(ctx, q, org, editor, cur, parent, in, position, kindMove)
		return err
	})
	if err != nil {
		return none, err
	}
	after, err := accessOf(ctx, q, org, pid)
	if err != nil {
		return none, err
	}
	effect := document.EffectOf(before, after, document.ShareRole(everyone))
	if m.Confirmed != "" && m.Confirmed != effect.Stamp {
		return none, document.ErrMoveChanged
	}
	// A page that goes under a restricted page is no longer open to
	// whoever holds its link: the public links of it and of what is
	// under it are taken back, as they are where the page above is
	// restricted, and a manager publishes again what is to be public.
	if m.Parent != cur.Parent && len(m.Joined) > 0 {
		if err := q.RevokeSubtreePublications(ctx, db.RevokeSubtreePublicationsParams{OrgGrn: org.String(), ID: pid}); err != nil {
			return none, pgxerr.Classify(err, "take back the public links", nil, nil)
		}
		if moved, err = readHeld(ctx, q, org, pid); err != nil {
			return none, err
		}
	}
	return movedPage{node: moved, effect: effect}, nil
}

// accessOf reads who reaches the page pid as the pages stand.
func accessOf(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID) (document.Access, error) {
	listed, err := q.ListedChain(ctx, db.ListedChainParams{OrgGrn: org.String(), ID: pid})
	if err != nil {
		return document.Access{}, pgxerr.Classify(err, "read the restrictions above the page", nil, nil)
	}
	shares, err := sharesReaching(ctx, q, org, pid)
	return document.Access{Listed: uuidStrings(listed), Shares: shares}, err
}

// MoveNode implements document.NodeStore.
func (s *Store) MoveNode(ctx context.Context, org grn.GRN, editor, id string, m document.NodeMove) (document.Node, error) {
	var moved movedPage
	err := s.tx(ctx, org, "move page", func(q *queries) (err error) {
		moved, err = s.move(ctx, q, org, editor, id, m)
		return err
	})
	return moved.node, err
}

// errPreviewed takes back the transaction a preview moved the page in.
var errPreviewed = errors.New("a previewed move is taken back")

// PreviewMoveNode implements document.NodeStore. It makes the move in a
// transaction it rolls back, so it judges as the move does.
func (s *Store) PreviewMoveNode(ctx context.Context, org grn.GRN, editor, id string, m document.NodeMove) (document.MoveEffect, error) {
	m.Confirmed = ""
	var effect document.MoveEffect
	err := s.tx(ctx, org, "preview a page move", func(q *queries) error {
		moved, err := s.move(ctx, q, org, editor, id, m)
		if err != nil {
			return err
		}
		effect = moved.effect
		return errPreviewed
	})
	if errors.Is(err, errPreviewed) {
		return effect, nil
	}
	return document.MoveEffect{}, err
}

// TrashNode implements document.NodeStore.
func (s *Store) TrashNode(ctx context.Context, org grn.GRN, editor, id string, checked []string) (document.Node, error) {
	var trashed document.Node
	err := s.tx(ctx, org, "trash page", func(q *queries) error {
		if err := lockWhole(ctx, q, org, id); err != nil {
			return err
		}
		cur, err := lock(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		if cur.Reserved != "" {
			return document.ErrReserved
		}
		if cur.TrashedAt != nil {
			return document.ErrTrashed
		}
		pid, _ := nodeID(cur.ID)
		if err := q.keepsTasksUnder(ctx, org, pid); err != nil {
			return err
		}
		if err := sameListed(ctx, q, org, pid, checked); err != nil {
			return err
		}
		if _, err := q.SetSubtreeTrashed(ctx, db.SetSubtreeTrashedParams{Trashed: true, OrgGrn: org.String(), ID: pid}); err != nil {
			return pgxerr.Classify(err, "trash page", nil, nil)
		}
		// A page in the trash is public to nobody, and one that comes back
		// out of it is published again by who manages it then.
		if err := q.RevokeSubtreePublications(ctx, db.RevokeSubtreePublicationsParams{OrgGrn: org.String(), ID: pid}); err != nil {
			return pgxerr.Classify(err, "take back the public links", nil, nil)
		}
		if err := q.MarkTrashed(ctx, db.MarkTrashedParams{OrgGrn: org.String(), ID: pid, EditorGrn: editor}); err != nil {
			return pgxerr.Classify(err, "trash page", nil, nil)
		}
		trashed, err = s.recordHeld(ctx, q, org, cur, kindTrash)
		return err
	})
	return trashed, err
}

// RestoreNode implements document.NodeStore. A page whose parent is in
// the trash too comes back at the top, last.
func (s *Store) RestoreNode(ctx context.Context, org grn.GRN, editor, id string, asked document.NodeRestore) (document.Node, error) {
	// Who may read a held task is asked before the pages are held.
	held, err := s.heldBelow(ctx, org, id)
	if err != nil {
		return document.Node{}, err
	}
	readers, err := s.askHeld(ctx, org, held)
	if err != nil {
		return document.Node{}, err
	}
	var restored document.Node
	err = s.tx(ctx, org, "restore page", func(q *queries) error {
		if err := q.LockMoves(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "lock moves", nil, nil)
		}
		cur, err := lock(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		if cur.TrashedAt == nil {
			return document.ErrNotTrashed
		}
		pid, _ := nodeID(cur.ID)
		if err := lockSubtree(ctx, q, org, pid); err != nil {
			return err
		}
		if err := q.keepsTasksUnder(ctx, org, pid); err != nil {
			return err
		}
		// A page that went to the trash before its links were taken back
		// with it loses them on the way out.
		if err := q.RevokeSubtreePublications(ctx, db.RevokeSubtreePublicationsParams{OrgGrn: org.String(), ID: pid}); err != nil {
			return pgxerr.Classify(err, "take back the public links", nil, nil)
		}
		if cur.Parent != "" {
			p, err := readHeld(ctx, q, org, mustID(cur.Parent))
			if err != nil {
				return err
			}
			if p.TrashedAt != nil {
				// Its parent stays where it is: the page leaves it.
				if !asked.ToTop {
					return document.ErrSubtreeChanged
				}
				if err := sameChain(ctx, q, org, mustID(cur.Parent), asked.Left); err != nil {
					return err
				}
				if err := s.restoreAtTop(ctx, q, org, editor, cur, &restored); err != nil {
					return err
				}
				return s.openRows(ctx, q, org, held, readers)
			}
		}
		if _, err := q.SetSubtreeTrashed(ctx, db.SetSubtreeTrashedParams{Trashed: false, OrgGrn: org.String(), ID: pid}); err != nil {
			return pgxerr.Classify(err, "restore page", nil, nil)
		}
		if err := q.MarkTrashed(ctx, db.MarkTrashedParams{OrgGrn: org.String(), ID: pid, EditorGrn: editor}); err != nil {
			return pgxerr.Classify(err, "restore page", nil, nil)
		}
		if restored, err = s.recordHeld(ctx, q, org, cur, kindRestore); err != nil {
			return err
		}
		return s.openRows(ctx, q, org, held, readers)
	})
	return restored, err
}

// restoreAtTop takes cur and what it holds out of the trash and puts it
// last at the top.
func (s *Store) restoreAtTop(ctx context.Context, q *queries, org grn.GRN, editor string, cur document.Node, out *document.Node) error {
	pid, _ := nodeID(cur.ID)
	if err := roomFor(ctx, q, org, pgtype.UUID{}); err != nil {
		return err
	}
	last, err := lastPosition(ctx, q, org, pgtype.UUID{})
	if err != nil {
		return err
	}
	if _, err := q.SetSubtreeTrashed(ctx, db.SetSubtreeTrashedParams{Trashed: false, OrgGrn: org.String(), ID: pid}); err != nil {
		return pgxerr.Classify(err, "restore page", nil, nil)
	}
	moved, err := s.moveTo(ctx, q, org, editor, cur, pgtype.UUID{}, nil, last, kindRestore)
	*out = moved
	return err
}

// lastPosition answers a position after every child of parent.
func lastPosition(ctx context.Context, q *queries, org grn.GRN, parent pgtype.UUID) (string, error) {
	var last string
	var after document.Cursor
	for {
		afterID := zeroID
		if after.ID != "" {
			afterID = mustID(after.ID)
		}
		rows, err := q.ListPageChildren(ctx, db.ListPageChildrenParams{
			OrgGrn: org.String(), Parent: parent, AfterPosition: after.Position, AfterID: afterID, Max: document.ChildrenPerPage,
		})
		if err != nil {
			return "", pgxerr.Classify(err, "read the siblings", nil, nil)
		}
		if len(rows) == 0 {
			return document.PositionBetween(last, ""), nil
		}
		l := rows[len(rows)-1]
		last, after = l.Position, document.Cursor{Position: l.Position, ID: uuidString(l.ID)}
	}
}

// PurgeNode implements document.NodeStore.
func (s *Store) PurgeNode(ctx context.Context, org grn.GRN, editor, id string, privileged bool, checked []string) error {
	return s.tx(ctx, org, "purge page", func(q *queries) error {
		if err := lockWhole(ctx, q, org, id); err != nil {
			return err
		}
		cur, err := lock(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		if cur.Reserved != "" || cur.TrashedAt == nil {
			return document.ErrNotTrashed
		}
		if cur.Author != editor && !privileged {
			return document.ErrNotYours
		}
		pid, _ := nodeID(cur.ID)
		if err := sameListed(ctx, q, org, pid, checked); err != nil {
			return err
		}
		if err := q.keepsTasksUnder(ctx, org, pid); err != nil {
			return err
		}
		if _, err := q.LockNodeToDelete(ctx, db.LockNodeToDeleteParams{OrgGrn: org.String(), ID: pid}); err != nil {
			return pgxerr.Classify(err, "lock page", document.ErrUnknownNode, nil)
		}
		if err := s.dropHeldUnder(ctx, q, org, pid); err != nil {
			return err
		}
		_, err = q.DeleteNode(ctx, db.DeleteNodeParams{OrgGrn: org.String(), ID: pid})
		return pgxerr.Classify(err, "purge page", nil, nil)
	})
}

// Scan implements document.NodeStore.
func (s *Store) Scan(ctx context.Context, org grn.GRN, after document.Cursor, most int) ([]document.Node, error) {
	afterID := zeroID
	if after.ID != "" {
		var err error
		if afterID, err = nodeID(after.ID); err != nil {
			return nil, err
		}
	}
	q := s.reads()
	return untemplated(after, most, byChange, func(after document.Cursor) ([]document.Node, error) {
		if after.ID != "" {
			var err error
			if afterID, err = nodeID(after.ID); err != nil {
				return nil, err
			}
		}
		rows, err := q.ScanPages(ctx, db.ScanPagesParams{
			OrgGrn: org.String(), AfterID: afterID, AfterAt: pgtype.Timestamptz{Time: after.At, Valid: true}, Max: int32(most),
		})
		if err != nil {
			return nil, pgxerr.Classify(err, "scan pages", nil, nil)
		}
		return openNodes(ctx, q, org, rows, func(r db.ScanPagesRow) db.GetNodeRow { return db.GetNodeRow(r) })
	})
}

// byChange is the cursor of a list by when its pages last changed.
func byChange(n document.Node) document.Cursor {
	return document.Cursor{At: n.ChangedAt, ID: n.ID}
}

// Usage implements document.NodeStore.
func (s *Store) Usage(ctx context.Context, org grn.GRN) (int64, error) {
	used, err := s.reads().CoworkUsage(ctx, org.String())
	return used, pgxerr.Classify(err, "read Cowork usage", nil, nil)
}

// Tree implements document.NodeStore.
func (s *Store) Tree(ctx context.Context, org grn.GRN, without document.Without) ([]document.Node, error) {
	var out []document.Node
	err := s.tx(ctx, org, "read page tree", func(q *queries) error {
		var err error
		out, err = listedUpTo(document.TreeNodes, func(most int) ([]document.Node, error) {
			rows, err := q.ListPageTree(ctx, db.ListPageTreeParams{
				OrgGrn: org.String(), WithoutTasks: without.Tasks, WithoutFiles: without.Files, Max: int32(most),
			})
			if err != nil {
				return nil, pgxerr.Classify(err, "read page tree", nil, nil)
			}
			return openNodes(ctx, q, org, rows, func(r db.ListPageTreeRow) db.GetNodeRow { return db.GetNodeRow(r) })
		})
		return err
	})
	return out, err
}

// Descendants implements document.NodeStore.
func (s *Store) Descendants(ctx context.Context, org grn.GRN, id string) ([]string, error) {
	pid, err := nodeID(id)
	if err != nil {
		return nil, err
	}
	var out []string
	err = s.tx(ctx, org, "list the pages under a page", func(q *queries) error {
		ids, err := q.ListPageDescendants(ctx, db.ListPageDescendantsParams{OrgGrn: org.String(), ID: pid})
		if err != nil {
			return pgxerr.Classify(err, "list the pages under a page", nil, nil)
		}
		out = make([]string, 0, len(ids))
		for _, i := range ids {
			out = append(out, uuidString(i))
		}
		return nil
	})
	return out, err
}

// Pins implements document.NodeStore.
func (s *Store) Pins(ctx context.Context, org grn.GRN) ([]document.Node, error) {
	q := s.reads()
	rows, err := q.ListNodePins(ctx, org.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "read pins", nil, nil)
	}
	pinned, err := openNodes(ctx, q, org, rows, func(r db.ListNodePinsRow) db.GetNodeRow { return db.GetNodeRow(r) })
	return listed(pinned), err
}

// Pin implements document.NodeStore.
func (s *Store) Pin(ctx context.Context, org grn.GRN, id string, on bool) error {
	return s.tx(ctx, org, "pin page", func(q *queries) error {
		cur, err := lock(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		pid, _ := nodeID(cur.ID)
		if !on {
			return pgxerr.Classify(q.UnpinNode(ctx, db.UnpinNodeParams{NodeID: pid, OrgGrn: org.String()}), "unpin page", nil, nil)
		}
		if cur.Reserved == document.ReservedMemory || cur.TrashedAt != nil {
			return document.ErrReserved
		}
		count, err := q.CountNodePins(ctx, org.String())
		if err != nil {
			return pgxerr.Classify(err, "count pins", nil, nil)
		}
		if count >= document.MaxPins {
			return document.ErrPins
		}
		return pgxerr.Classify(q.PinNode(ctx, db.PinNodeParams{NodeID: pid, OrgGrn: org.String()}), "pin page", nil, nil)
	})
}

// RecordRun implements document.NodeStore.
func (s *Store) RecordRun(ctx context.Context, org grn.GRN, bot, id string, r document.Run) (document.Node, error) {
	var n document.Node
	err := s.tx(ctx, org, "record run", func(q *queries) error {
		cur, err := lock(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		run, err := document.ApplyRun(cur, bot, r)
		if err != nil {
			return err
		}
		pid, _ := nodeID(cur.ID)
		if err := q.insertRun(ctx, org, pid, run); err != nil {
			return err
		}
		if err := q.TrimRuns(ctx, db.TrimRunsParams{OrgGrn: org.String(), NodeID: pid, Keep: document.MaxRuns}); err != nil {
			return pgxerr.Classify(err, "trim runs", nil, nil)
		}
		// A run is a version of the page, written by the bot.
		n = cur
		n.Editor, n.Version = bot, cur.Version+1
		if err := s.keep(ctx, q, org, cur, &n, write{kind: kindRun}); err != nil {
			return err
		}
		n.Runs, err = q.runs(ctx, org, pid)
		return err
	})
	return n, err
}

// Trail implements document.NodeStore.
func (s *Store) Trail(ctx context.Context, org grn.GRN, id string) ([]document.Crumb, error) {
	n, err := s.Node(ctx, org, id)
	if err != nil {
		return nil, err
	}
	q := s.reads()
	up, err := ancestors(ctx, q, org, mustID(id))
	if err != nil {
		return nil, err
	}
	out := make([]document.Crumb, 0, len(up)+1)
	for i := len(up) - 1; i >= 0; i-- {
		title, err := q.nodeTitle(ctx, org, up[i].ID, up[i].KeyVersion, up[i].Title, up[i].TitleSealed)
		if err != nil {
			return nil, err
		}
		out = append(out, document.Crumb{ID: uuidStrings([]pgtype.UUID{up[i].ID})[0], Title: title})
	}
	return append(out, document.Crumb{ID: n.ID, Title: n.Title}), nil
}

// lockWhole takes the organization's lock and then the page id and every
// page under it, in one order and the page itself among them, for a
// delete: no page under it is restricted, moved in or made between what
// the delete reads and what it takes, and two deletes that meet wait for
// one another.
func lockWhole(ctx context.Context, q *queries, org grn.GRN, id string) error {
	pid, err := nodeID(id)
	if err != nil {
		return err
	}
	if err := q.LockMoves(ctx, org.String()); err != nil {
		return pgxerr.Classify(err, "lock moves", nil, nil)
	}
	return lockSubtree(ctx, q, org, pid)
}

// sameListed refuses unless the pages shared only to those listed among
// the page pid and the pages under it are the ones checked: the set a
// caller was asked about is the set a delete takes, or it takes none.
// The subtree is locked by then (lockWhole).
func sameListed(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID, checked []string) error {
	rows, err := q.ListedWithin(ctx, db.ListedWithinParams{OrgGrn: org.String(), ID: pid})
	if err != nil {
		return pgxerr.Classify(err, "read the restrictions under the page", nil, nil)
	}
	return sameIDs(uuidStrings(rows), checked)
}

// lockSubtree locks the page pid and every page under it. A page made
// under one of them while the first read waited is not in that read, so
// it reads until two reads agree: the pages of the second were all
// locked before it, and a locked page takes no page under it.
func lockSubtree(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID) error {
	var locked []pgtype.UUID
	for {
		rows, err := q.LockSubtree(ctx, db.LockSubtreeParams{OrgGrn: org.String(), ID: pid})
		if err != nil {
			return pgxerr.Classify(err, "lock the pages under the page", nil, nil)
		}
		if slices.Equal(rows, locked) {
			return nil
		}
		locked = rows
	}
}
