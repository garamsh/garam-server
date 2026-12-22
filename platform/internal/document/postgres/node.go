package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"mime"
	"path"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	policyfeedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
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

// nodeFromRow reads a page off a row of the page queries, which share
// one shape.
func nodeFromRow(r db.GetNodeRow) (document.Node, error) {
	n := document.Node{
		ID: uuidString(r.ID), Parent: uuidString(r.ParentID), Position: r.Position, Title: r.Title,
		Kind: document.NodeKind(r.Kind), Reserved: document.Reserved(r.Reserved.String), Body: r.Body,
		Links: r.Links, Author: r.AuthorGrn, Editor: r.EditorGrn, Version: int(r.Version), Size: r.Size,
		CreatedAt: r.CreatedAt.Time, ChangedAt: r.ChangedAt.Time,
	}
	if r.TrashedAt.Valid {
		at := r.TrashedAt.Time
		n.TrashedAt = &at
	}
	var err error
	if n.Properties, err = decodeProperties(r.Properties); err != nil {
		return document.Node{}, err
	}
	if n.Sheet, err = decodeSheet(r.Sheet); err != nil {
		return document.Node{}, err
	}
	if r.MediaType != "" {
		n.File = &document.FileInfo{MediaType: r.MediaType, Bytes: int(r.FileBytes)}
	}
	return n, nil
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

// decodeSheet reads the sheet column, null where the page never was
// given one.
func decodeSheet(b []byte) (*cowork.Sheet, error) {
	if len(b) == 0 {
		return nil, nil
	}
	var s cowork.Sheet
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, errorx.Wrap(err, "read page sheet", errorx.KindInternal)
	}
	return &s, nil
}

func encode(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, errorx.Wrap(err, "write page", errorx.KindInternal)
	}
	return b, nil
}

func encodeSheet(s *cowork.Sheet) ([]byte, error) {
	if s == nil {
		return nil, nil
	}
	return encode(s)
}

// columns are what a page's row keeps beside its body, as it keeps
// them.
type columns struct{ props, sheet []byte }

func encodeColumns(props document.Properties, sheet *cowork.Sheet) (columns, error) {
	var c columns
	var err error
	if props == nil {
		props = document.Properties{}
	}
	if c.props, err = encode(props); err != nil {
		return columns{}, err
	}
	c.sheet, err = encodeSheet(sheet)
	return c, err
}

// size is the bytes the columns keep.
func (c columns) size() int { return len(c.props) + len(c.sheet) }

// tx runs fn in one transaction, with the bots' memory page made first.
func (s *Store) tx(ctx context.Context, org grn.GRN, what string, fn func(q *db.Queries) error) error {
	t, err := s.pool.Begin(ctx)
	if err != nil {
		return pgxerr.Classify(err, "begin "+what, nil, nil)
	}
	defer func() { _ = t.Rollback(ctx) }()
	q := s.q.WithTx(t)
	if err := pgxerr.Classify(q.EnsureMemoryPage(ctx, org.String()), "make the memory page", nil, nil); err != nil {
		return err
	}
	if err := fn(q); err != nil {
		return err
	}
	if err := policyfeedpg.Record(ctx, t); err != nil {
		return err
	}
	if err := t.Commit(ctx); err != nil {
		return pgxerr.Classify(err, "commit "+what, nil, nil)
	}
	return nil
}

// ancestors answers the pages above id, the nearest first.
func ancestors(ctx context.Context, q *db.Queries, org grn.GRN, id pgtype.UUID) ([]db.PageAncestorsRow, error) {
	rows, err := q.PageAncestors(ctx, db.PageAncestorsParams{OrgGrn: org.String(), ID: id})
	return rows, pgxerr.Classify(err, "read the pages above", nil, nil)
}

// hidden refuses, as unknown, a page the call does not reach: a member
// reaches nothing in the bots' memory, and a bot reaches only its home
// page and what is under it. The memory page itself is the members'
// tree's.
func hidden(ctx context.Context, q *db.Queries, org grn.GRN, n document.Node, reach string) error {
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
func lock(ctx context.Context, q *db.Queries, org grn.GRN, id, reach string) (document.Node, error) {
	pid, err := nodeID(id)
	if err != nil {
		return document.Node{}, err
	}
	row, err := q.LockNode(ctx, db.LockNodeParams{OrgGrn: org.String(), ID: pid})
	if err != nil {
		return document.Node{}, pgxerr.Classify(err, "lock page", document.ErrUnknownNode, nil)
	}
	n, err := nodeFromRow(db.GetNodeRow(row))
	if err != nil {
		return document.Node{}, err
	}
	// A write answers the page as it stands, with the runs it keeps.
	if n.Runs, err = runsOf(ctx, q, org, pid); err != nil {
		return document.Node{}, err
	}
	return n, hidden(ctx, q, org, n, reach)
}

// above locks and reads the page a page goes under, nil for the top: a
// page the call does not reach, in the trash or of no such ID refuses.
func above(ctx context.Context, q *db.Queries, org grn.GRN, id, reach string) (*document.Node, error) {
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
	if p.Reserved != "" {
		return nil, document.ErrReserved
	}
	return &p, nil
}

// fits refuses a write that would take the organization past its
// Cowork's limit: grow is what the write adds.
func fits(ctx context.Context, q *db.Queries, org grn.GRN, grow int64) error {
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
func checkRoom(ctx context.Context, q *db.Queries, org grn.GRN, props document.Properties) error {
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

// version keeps the page's row as it now stands as its current version.
func version(ctx context.Context, q *db.Queries, id pgtype.UUID, kind, editor string) error {
	return pgxerr.Classify(q.InsertNodeVersion(ctx, db.InsertNodeVersionParams{NodeID: id, Kind: kind, EditorGrn: editor}),
		"keep the version", nil, nil)
}

func refreshSize(ctx context.Context, q *db.Queries, id pgtype.UUID) (int64, error) {
	size, err := q.RefreshNodeSize(ctx, id)
	return size, pgxerr.Classify(err, "count page size", nil, nil)
}

// roomFor refuses a page under a page that holds as many children as
// a query opens.
func roomFor(ctx context.Context, q *db.Queries, org grn.GRN, parent pgtype.UUID) error {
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
func positionAt(ctx context.Context, q *db.Queries, org grn.GRN, parent pgtype.UUID, after string, moving pgtype.UUID) (position, from, to string, err error) {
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
	return document.PositionBetween(row.AfterPosition, row.BeforePosition), row.AfterPosition, row.BeforePosition, nil
}

// Children implements document.NodeStore.
func (s *Store) Children(ctx context.Context, org grn.GRN, parent string, after document.Cursor, limit int) ([]document.Node, error) {
	var out []document.Node
	err := s.tx(ctx, org, "list pages", func(q *db.Queries) error {
		pid, err := parentID(parent, document.ErrUnknownNode)
		if err != nil {
			return err
		}
		if parent != "" {
			p, err := lock(ctx, q, org, parent, "")
			if err != nil {
				return err
			}
			if p.Reserved != "" {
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
			OrgGrn: org.String(), Parent: pid, AfterPosition: after.Position, AfterID: afterID, Max: int32(limit),
		})
		if err != nil {
			return pgxerr.Classify(err, "list pages", nil, nil)
		}
		out, err = nodesOf(rows, func(r db.ListPageChildrenRow) db.GetNodeRow { return db.GetNodeRow(r) })
		return err
	})
	return out, err
}

// nodesOf reads pages off rows of a page query.
func nodesOf[R any](rows []R, row func(R) db.GetNodeRow) ([]document.Node, error) {
	out := make([]document.Node, 0, len(rows))
	for _, r := range rows {
		n, err := nodeFromRow(row(r))
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// AllChildren implements document.NodeStore: the children a view opens,
// at most as many as a page may hold.
func (s *Store) AllChildren(ctx context.Context, org grn.GRN, parent string) ([]document.Node, error) {
	var out []document.Node
	var after document.Cursor
	for {
		batch, err := s.Children(ctx, org, parent, after, document.ChildrenPerPage)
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

// Trash implements document.NodeStore.
func (s *Store) Trash(ctx context.Context, org grn.GRN) ([]document.Node, error) {
	var out []document.Node
	err := s.tx(ctx, org, "list the trash", func(q *db.Queries) error {
		rows, err := q.ListPageTrash(ctx, db.ListPageTrashParams{OrgGrn: org.String(), Max: document.TreeNodes})
		if err != nil {
			return pgxerr.Classify(err, "list the trash", nil, nil)
		}
		out, err = nodesOf(rows, func(r db.ListPageTrashRow) db.GetNodeRow { return db.GetNodeRow(r) })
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
	row, err := s.q.GetNode(ctx, db.GetNodeParams{OrgGrn: org.String(), ID: pid})
	if err != nil {
		return document.Node{}, pgxerr.Classify(err, "read page", document.ErrUnknownNode, nil)
	}
	n, err := nodeFromRow(row)
	if err != nil {
		return document.Node{}, err
	}
	if err := hidden(ctx, s.q, org, n, reach); err != nil {
		return document.Node{}, err
	}
	runs, err := runsOf(ctx, s.q, org, pid)
	n.Runs = runs
	return n, err
}

func runsOf(ctx context.Context, q *db.Queries, org grn.GRN, id pgtype.UUID) ([]document.Run, error) {
	rows, err := q.ListRuns(ctx, db.ListRunsParams{OrgGrn: org.String(), NodeID: id})
	if err != nil {
		return nil, pgxerr.Classify(err, "read runs", nil, nil)
	}
	out := make([]document.Run, 0, len(rows))
	for _, r := range rows {
		out = append(out, document.Run{Bot: r.Bot, At: r.At.Time, Outcome: document.RunOutcome(r.Outcome), Note: r.Note})
	}
	return out, nil
}

// CreateNode implements document.NodeStore.
func (s *Store) CreateNode(ctx context.Context, org grn.GRN, author string, d document.NodeDraft) (document.Node, error) {
	var made document.Node
	err := s.tx(ctx, org, "create page", func(q *db.Queries) error {
		var err error
		made, err = create(ctx, q, org, author, d, "")
		return err
	})
	return made, err
}

// create makes a page in the transaction of q, in the bots' memory
// only under the home page reach.
func create(ctx context.Context, q *db.Queries, org grn.GRN, author string, d document.NodeDraft, reach string) (document.Node, error) {
	in, err := above(ctx, q, org, d.Parent, reach)
	if err != nil {
		return document.Node{}, err
	}
	d, err = d.Prepare(in)
	if err != nil {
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
	links := document.Links(*d.Body)
	cols, err := encodeColumns(d.Properties, d.Sheet)
	if err != nil {
		return document.Node{}, err
	}
	if err := fits(ctx, q, org, int64(2*(len(d.Title)+len(*d.Body)+cols.size()))); err != nil {
		return document.Node{}, err
	}
	row, err := q.InsertNode(ctx, db.InsertNodeParams{
		OrgGrn: org.String(), Parent: parent, Position: position, Title: d.Title, Kind: string(d.Kind), Body: *d.Body,
		Properties: cols.props, Sheet: cols.sheet, Links: links, AuthorGrn: author,
	})
	if err != nil {
		return document.Node{}, pgxerr.Classify(err, "create page", nil, nil)
	}
	size, err := refreshSize(ctx, q, row.ID)
	if err != nil {
		return document.Node{}, err
	}
	if err := version(ctx, q, row.ID, "create", author); err != nil {
		return document.Node{}, err
	}
	made := document.Node{
		ID: uuidString(row.ID), Parent: d.Parent, Position: position, Title: d.Title, Kind: d.Kind, Body: *d.Body,
		Properties: d.Properties, Sheet: d.Sheet, Links: links, Author: author, Editor: author, Version: 1, Size: size,
		CreatedAt: row.CreatedAt.Time, ChangedAt: row.ChangedAt.Time,
	}
	memory, err := underMemory(ctx, q, org, row.ID)
	if err != nil {
		return document.Node{}, err
	}
	return made, planWakes(ctx, q, made, memory)
}

// underMemory says whether the page id is under the bots' memory.
func underMemory(ctx context.Context, q *db.Queries, org grn.GRN, id pgtype.UUID) (bool, error) {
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

// rewrite keeps next, a change to cur, in cur's row and as a version of
// kind, with the time it changed and its new size.
func rewrite(ctx context.Context, q *db.Queries, org grn.GRN, cur document.Node, next *document.Node, kind string) error {
	cols, err := encodeColumns(next.Properties, next.Sheet)
	if err != nil {
		return err
	}
	// The page's row takes its new size and a version of that size is
	// kept beside it.
	grow := int64(2*(len(next.Title)+len(next.Body)+cols.size())) - cur.Size
	if err := fits(ctx, q, org, grow); err != nil {
		return err
	}
	pid, _ := nodeID(cur.ID)
	at, err := q.UpdateNode(ctx, db.UpdateNodeParams{
		OrgGrn: org.String(), ID: pid, Title: next.Title, Body: next.Body, Properties: cols.props, Sheet: cols.sheet,
		Links: document.Links(next.Body), EditorGrn: next.Editor, Version: int32(next.Version),
	})
	if err != nil {
		return pgxerr.Classify(err, "change page", document.ErrUnknownNode, nil)
	}
	next.ChangedAt = at.Time
	if next.Size, err = refreshSize(ctx, q, pid); err != nil {
		return err
	}
	return version(ctx, q, pid, kind, next.Editor)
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
	err := s.tx(ctx, org, "change page", func(q *db.Queries) error {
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

// changeHeld changes cur, which q's transaction holds locked. A page's
// or canvas's new body is made its Yjs state's by one update, so the
// people editing it receive it (ADR-0338 decision 3).
func (s *Store) changeHeld(ctx context.Context, q *db.Queries, org grn.GRN, editor string, cur document.Node, c document.NodeChange) (document.Node, error) {
	pid, _ := nodeID(cur.ID)
	old := func(v int) (string, error) {
		body, err := q.NodeVersionBody(ctx, db.NodeVersionBodyParams{NodeID: pid, Version: int32(v)})
		err = pgxerr.Classify(err, "read the version", document.ErrVersion, nil)
		// A version below the current one is missing only where an
		// editor's later pushes took it over (ADR-0338 decision 5):
		// what was read there has changed since.
		if errors.Is(err, document.ErrVersion) && v < cur.Version {
			return "", document.ErrConflict
		}
		return body, err
	}
	next, err := document.ApplyNode(cur, editor, c, old)
	if err != nil {
		return document.Node{}, err
	}
	if err := rewrite(ctx, q, org, cur, &next, "edit"); err != nil {
		return document.Node{}, err
	}
	if next.Body != cur.Body {
		if err := s.liveText(ctx, q, next); err != nil {
			return document.Node{}, err
		}
	}
	return next, nil
}

// planWakes keeps the wakes a meeting owes at its start, replacing what
// it owed before: one for each person or bot it calls on, while the
// start is still to come. A meeting in the bots' memory owes none.
// What a later move or trash changes is read again when the wake is
// taken, so nothing is planned for it here.
func planWakes(ctx context.Context, q *db.Queries, n document.Node, inMemory bool) error {
	pid, err := nodeID(n.ID)
	if err != nil {
		return err
	}
	if err := q.DeleteNodeWakes(ctx, pid); err != nil {
		return pgxerr.Classify(err, "forget a meeting's wakes", nil, nil)
	}
	at, ok := document.Starts(n)
	if !ok || !at.After(time.Now()) || inMemory {
		return nil
	}
	for _, who := range document.CalledOn(n) {
		if _, err := grn.Parse(who); err != nil {
			continue
		}
		err := q.InsertNodeWake(ctx, db.InsertNodeWakeParams{NodeID: pid, Who: who, At: pgtype.Timestamptz{Time: at, Valid: true}})
		if err != nil {
			return pgxerr.Classify(err, "plan a meeting's wake", nil, nil)
		}
	}
	return nil
}

// SetProperties implements document.NodeStore.
func (s *Store) SetProperties(ctx context.Context, org grn.GRN, editor, id string, over int, patch map[string]json.RawMessage) (document.Node, error) {
	var next document.Node
	err := s.tx(ctx, org, "set properties", func(q *db.Queries) error {
		cur, err := lock(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		var in *document.Node
		if cur.Parent != "" {
			p, err := lock(ctx, q, org, cur.Parent, "")
			if err != nil {
				return err
			}
			in = &p
		}
		if next, err = document.ApplyProperties(cur, in, editor, over, patch); err != nil {
			return err
		}
		if err := checkRoom(ctx, q, org, next.Properties); err != nil {
			return err
		}
		if err := rewrite(ctx, q, org, cur, &next, "edit"); err != nil {
			return err
		}
		memory, err := underMemory(ctx, q, org, mustID(cur.ID))
		if err != nil {
			return err
		}
		return planWakes(ctx, q, next, memory)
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
	err := s.tx(ctx, org, "change page", func(q *db.Queries) error {
		if c.Sheet != nil {
			if err := q.LockMoves(ctx, org.String()); err != nil {
				return pgxerr.Classify(err, "lock moves", nil, nil)
			}
		}
		cur, err := lock(ctx, q, org, id, "")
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
			var in *document.Node
			if next.Parent != "" {
				p, err := lock(ctx, q, org, next.Parent, "")
				if err != nil {
					return err
				}
				in = &p
			}
			set, err := document.ApplyProperties(next, in, editor, 0, c.Patch)
			switch {
			case err == nil:
				if err := checkRoom(ctx, q, org, set.Properties); err != nil {
					return err
				}
				if err := rewrite(ctx, q, org, next, &set, "edit"); err != nil {
					return err
				}
				next = set
			case !errors.Is(err, document.ErrNoChange):
				return err
			}
		}
		if c.Sheet != nil {
			set, err := document.ApplySheet(next, editor, c.Sheet(next.Sheet), next.Version)
			switch {
			case err == nil:
				if err := rewrite(ctx, q, org, next, &set, "edit"); err != nil {
					return err
				}
				if err := refit(ctx, q, org, editor, set, c.Writable); err != nil {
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
		return planWakes(ctx, q, next, memory)
	})
	return next, err
}

// ChangeSheet implements document.NodeStore. The values the children
// hold that the new properties no longer read are dropped from those
// the editor may write.
func (s *Store) ChangeSheet(ctx context.Context, org grn.GRN, editor, id string, sheet cowork.Sheet, version int, writable map[string]string) (document.Node, error) {
	var next document.Node
	err := s.tx(ctx, org, "change sheet", func(q *db.Queries) error {
		if err := q.LockMoves(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "lock moves", nil, nil)
		}
		cur, err := lock(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		if next, err = document.ApplySheet(cur, editor, sheet, version); err != nil {
			return err
		}
		if err := rewrite(ctx, q, org, cur, &next, "edit"); err != nil {
			return err
		}
		return refit(ctx, q, org, editor, next, writable)
	})
	return next, err
}

// refit keeps, in each child of the page in that is among writable, the
// values the properties of its sheet hold, and leaves a version by
// editor of each one it takes a value from. Any other child keeps what
// it has: it is shown none of it while no property defines it
// (document.Shown), and has it again where one does. A child whose reach
// is another than the one writable was answered for keeps it too: it was
// restricted, or shared otherwise, since. The organization's lock
// (LockMoves) is held, so the reach stays as it is read.
func refit(ctx context.Context, q *db.Queries, org grn.GRN, editor string, in document.Node, writable map[string]string) error {
	pid, _ := nodeID(in.ID)
	rows, err := q.ChildProperties(ctx, db.ChildPropertiesParams{OrgGrn: org.String(), Parent: pid})
	if err != nil {
		return pgxerr.Classify(err, "read children", nil, nil)
	}
	held, err := reaches(ctx, q, org, slices.Collect(maps.Keys(writable)))
	if err != nil {
		return err
	}
	for _, r := range rows {
		id := uuidString(r.ID)
		if reach, asked := writable[id]; !asked || held[id] != reach {
			continue
		}
		props, err := decodeProperties(r.Properties)
		if err != nil {
			return err
		}
		kept := document.Fit(&in, props)
		if len(kept) == len(props) {
			continue
		}
		b, err := encode(kept)
		if err != nil {
			return err
		}
		if err := q.SetNodeProperties(ctx, db.SetNodePropertiesParams{OrgGrn: org.String(), ID: r.ID, Properties: b, EditorGrn: editor}); err != nil {
			return pgxerr.Classify(err, "change child properties", nil, nil)
		}
		if _, err := refreshSize(ctx, q, r.ID); err != nil {
			return err
		}
		if err := version(ctx, q, r.ID, "edit", editor); err != nil {
			return err
		}
	}
	return nil
}

// reaches answers the reach of each of the pages ids, by its ID.
func reaches(ctx context.Context, q *db.Queries, org grn.GRN, ids []string) (map[string]string, error) {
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
	rows, err := s.q.ReadChildProperties(ctx, db.ReadChildPropertiesParams{OrgGrn: org.String(), Parent: mustID(in.ID)})
	if err != nil {
		return nil, pgxerr.Classify(err, "read children", nil, nil)
	}
	var ids []string
	for _, r := range rows {
		props, err := decodeProperties(r.Properties)
		if err != nil {
			return nil, err
		}
		if len(document.Fit(&in, props)) != len(props) {
			ids = append(ids, uuidString(r.ID))
		}
	}
	return reaches(ctx, s.q, org, ids)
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
	rows, err := s.q.NodeSheets(ctx, db.NodeSheetsParams{OrgGrn: org.String(), Ids: uuids})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the sheets above the pages", nil, nil)
	}
	for _, r := range rows {
		if out[uuidString(r.ID)], err = decodeSheet(r.Sheet); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// sameChain refuses unless the pages shared only to those listed among
// the page pid and the pages above it are the ones checked, none for the
// top: what a caller was asked about is what the write holds to. The
// organization's lock (LockMoves) is held, so they stay so.
func sameChain(ctx context.Context, q *db.Queries, org grn.GRN, pid pgtype.UUID, checked []string) error {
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

// keepsManagers runs change and refuses it with ErrNoManager where it
// leaves a page shared only to those listed, pid or one under it, with
// nobody to manage it that had somebody before (ADR-0373 decision 6).
func keepsManagers(ctx context.Context, q *db.Queries, org grn.GRN, pid pgtype.UUID, change func() error) error {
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
func moveTo(ctx context.Context, q *db.Queries, org grn.GRN, editor string, cur document.Node, parent pgtype.UUID, in *document.Node, position, kind string) (document.Node, error) {
	props := cur.Properties
	if uuidString(parent) != cur.Parent {
		props = document.Fit(in, cur.Properties)
	}
	b, err := encode(props)
	if err != nil {
		return document.Node{}, err
	}
	pid, _ := nodeID(cur.ID)
	if err := q.MovePage(ctx, db.MovePageParams{
		OrgGrn: org.String(), ID: pid, Parent: parent, Position: position, Properties: b, EditorGrn: editor,
	}); err != nil {
		return document.Node{}, pgxerr.Classify(err, "move page", nil, nil)
	}
	if _, err := refreshSize(ctx, q, pid); err != nil {
		return document.Node{}, err
	}
	if err := version(ctx, q, pid, kind, editor); err != nil {
		return document.Node{}, err
	}
	return readHeld(ctx, q, org, pid)
}

// readHeld reads a page back in the transaction that changed it.
func readHeld(ctx context.Context, q *db.Queries, org grn.GRN, pid pgtype.UUID) (document.Node, error) {
	row, err := q.GetNode(ctx, db.GetNodeParams{OrgGrn: org.String(), ID: pid})
	if err != nil {
		return document.Node{}, pgxerr.Classify(err, "read page", document.ErrUnknownNode, nil)
	}
	return nodeFromRow(row)
}

// MoveNode implements document.NodeStore.
func (s *Store) MoveNode(ctx context.Context, org grn.GRN, editor, id string, m document.NodeMove) (document.Node, error) {
	var moved document.Node
	err := s.tx(ctx, org, "move page", func(q *db.Queries) error {
		if err := q.LockMoves(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "lock moves", nil, nil)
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
		in, err := above(ctx, q, org, m.Parent, "")
		if err != nil {
			return err
		}
		pid, _ := nodeID(cur.ID)
		parent, err := parentID(m.Parent, document.ErrUnknownParent)
		if err != nil {
			return err
		}
		was, _ := parentID(cur.Parent, document.ErrUnknownParent)
		if err := sameChain(ctx, q, org, was, m.Left); err != nil {
			return err
		}
		if err := sameChain(ctx, q, org, parent, m.Joined); err != nil {
			return err
		}
		if m.Parent != "" {
			if m.Parent == cur.ID {
				return document.ErrIntoSelf
			}
			up, err := ancestors(ctx, q, org, mustID(m.Parent))
			if err != nil {
				return err
			}
			for _, a := range up {
				if a.ID == pid {
					return document.ErrIntoSelf
				}
			}
		}
		if m.Parent != cur.Parent {
			if err := roomFor(ctx, q, org, parent); err != nil {
				return err
			}
		}
		position, from, to, err := positionAt(ctx, q, org, parent, m.After, pid)
		if err != nil {
			return err
		}
		if m.Parent == cur.Parent && cur.Position > from && (to == "" || cur.Position < to) {
			return document.ErrNoChange
		}
		err = keepsManagers(ctx, q, org, pid, func() error {
			moved, err = moveTo(ctx, q, org, editor, cur, parent, in, position, "move")
			return err
		})
		if err != nil || m.Parent == cur.Parent {
			return err
		}
		// A page that goes under a restricted page is no longer open to
		// whoever holds its link: the public links of it and of what is
		// under it are taken back, as they are where the page above is
		// restricted, and a manager publishes again what is to be public.
		if len(m.Joined) == 0 {
			return nil
		}
		if err := q.RevokeSubtreePublications(ctx, db.RevokeSubtreePublicationsParams{OrgGrn: org.String(), ID: pid}); err != nil {
			return pgxerr.Classify(err, "take back the public links", nil, nil)
		}
		moved, err = readHeld(ctx, q, org, pid)
		return err
	})
	return moved, err
}

// TrashNode implements document.NodeStore.
func (s *Store) TrashNode(ctx context.Context, org grn.GRN, editor, id string, checked []string) (document.Node, error) {
	var trashed document.Node
	err := s.tx(ctx, org, "trash page", func(q *db.Queries) error {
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
		if err := version(ctx, q, pid, "trash", editor); err != nil {
			return err
		}
		trashed, err = readHeld(ctx, q, org, pid)
		return err
	})
	return trashed, err
}

// RestoreNode implements document.NodeStore. A page whose parent is in
// the trash too comes back at the top, last.
func (s *Store) RestoreNode(ctx context.Context, org grn.GRN, editor, id string, asked document.NodeRestore) (document.Node, error) {
	var restored document.Node
	err := s.tx(ctx, org, "restore page", func(q *db.Queries) error {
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
				return restoreAtTop(ctx, q, org, editor, cur, &restored)
			}
		}
		if _, err := q.SetSubtreeTrashed(ctx, db.SetSubtreeTrashedParams{Trashed: false, OrgGrn: org.String(), ID: pid}); err != nil {
			return pgxerr.Classify(err, "restore page", nil, nil)
		}
		if err := q.MarkTrashed(ctx, db.MarkTrashedParams{OrgGrn: org.String(), ID: pid, EditorGrn: editor}); err != nil {
			return pgxerr.Classify(err, "restore page", nil, nil)
		}
		if err := version(ctx, q, pid, "restore", editor); err != nil {
			return err
		}
		restored, err = readHeld(ctx, q, org, pid)
		return err
	})
	return restored, err
}

// restoreAtTop takes cur and what it holds out of the trash and puts it
// last at the top.
func restoreAtTop(ctx context.Context, q *db.Queries, org grn.GRN, editor string, cur document.Node, out *document.Node) error {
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
	moved, err := moveTo(ctx, q, org, editor, cur, pgtype.UUID{}, nil, last, "restore")
	*out = moved
	return err
}

// lastPosition answers a position after every child of parent.
func lastPosition(ctx context.Context, q *db.Queries, org grn.GRN, parent pgtype.UUID) (string, error) {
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
	return s.tx(ctx, org, "purge page", func(q *db.Queries) error {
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
		_, err = q.DeleteNode(ctx, db.DeleteNodeParams{OrgGrn: org.String(), ID: pid})
		return pgxerr.Classify(err, "purge page", nil, nil)
	})
}

func versionFromRow(r db.GetNodeVersionRow) (document.NodeVersion, error) {
	props, err := decodeProperties(r.Properties)
	if err != nil {
		return document.NodeVersion{}, err
	}
	sheet, err := decodeSheet(r.Sheet)
	if err != nil {
		return document.NodeVersion{}, err
	}
	return document.NodeVersion{
		Version: int(r.Version), Kind: r.Kind, Title: r.Title, Parent: uuidString(r.ParentID), Body: r.Body,
		Properties: props, Sheet: sheet, Editor: r.EditorGrn, At: r.At.Time,
	}, nil
}

// Versions implements document.NodeStore: newest first, without their
// bodies.
func (s *Store) Versions(ctx context.Context, org grn.GRN, id string) ([]document.NodeVersion, error) {
	if _, err := s.Node(ctx, org, id); err != nil {
		return nil, err
	}
	pid, _ := nodeID(id)
	rows, err := s.q.ListNodeVersions(ctx, db.ListNodeVersionsParams{OrgGrn: org.String(), NodeID: pid})
	if err != nil {
		return nil, pgxerr.Classify(err, "list versions", nil, nil)
	}
	out := make([]document.NodeVersion, 0, len(rows))
	for _, r := range rows {
		v, err := versionFromRow(db.GetNodeVersionRow(r))
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Version implements document.NodeStore.
func (s *Store) Version(ctx context.Context, org grn.GRN, id string, v int) (document.NodeVersion, error) {
	if _, err := s.Node(ctx, org, id); err != nil {
		return document.NodeVersion{}, err
	}
	pid, _ := nodeID(id)
	row, err := s.q.GetNodeVersion(ctx, db.GetNodeVersionParams{OrgGrn: org.String(), NodeID: pid, Version: int32(v)})
	if err != nil {
		return document.NodeVersion{}, pgxerr.Classify(err, "read version", document.ErrVersion, nil)
	}
	return versionFromRow(row)
}

// Scan implements document.NodeStore.
func (s *Store) Scan(ctx context.Context, org grn.GRN, after document.Cursor, max int) ([]document.Node, error) {
	afterID := zeroID
	if after.ID != "" {
		var err error
		if afterID, err = nodeID(after.ID); err != nil {
			return nil, err
		}
	}
	rows, err := s.q.ScanPages(ctx, db.ScanPagesParams{
		OrgGrn: org.String(), AfterID: afterID, AfterAt: pgtype.Timestamptz{Time: after.At, Valid: true}, Max: int32(max),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "scan pages", nil, nil)
	}
	return nodesOf(rows, func(r db.ScanPagesRow) db.GetNodeRow { return db.GetNodeRow(r) })
}

// PutFile implements document.NodeStore. The file's media type is read
// from the page's title.
func (s *Store) PutFile(ctx context.Context, org grn.GRN, editor, id string, over int, data []byte) (document.Node, error) {
	if len(data) > document.MaxFileBytes {
		return document.Node{}, document.ErrFileSize
	}
	var n document.Node
	err := s.tx(ctx, org, "put file", func(q *db.Queries) error {
		cur, err := lock(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		if cur.Kind != document.NodeFile {
			return document.ErrNotFile
		}
		if cur.TrashedAt != nil {
			return document.ErrTrashed
		}
		if err := document.CheckVersion(cur, over); err != nil {
			return err
		}
		had := 0
		if cur.File != nil {
			had = cur.File.Bytes
		}
		if err := fits(ctx, q, org, int64(len(data)-had)); err != nil {
			return err
		}
		media := mime.TypeByExtension(path.Ext(cur.Title))
		if media == "" {
			media = "application/octet-stream"
		}
		pid, _ := nodeID(cur.ID)
		if err := q.PutNodeFile(ctx, db.PutNodeFileParams{NodeID: pid, MediaType: media, Data: data}); err != nil {
			return pgxerr.Classify(err, "keep file", nil, nil)
		}
		if err := q.TouchNodeFile(ctx, db.TouchNodeFileParams{ID: pid, EditorGrn: editor}); err != nil {
			return pgxerr.Classify(err, "change page", nil, nil)
		}
		if _, err := refreshSize(ctx, q, pid); err != nil {
			return err
		}
		if err := version(ctx, q, pid, "file", editor); err != nil {
			return err
		}
		n, err = readHeld(ctx, q, org, pid)
		return err
	})
	return n, err
}

// File implements document.NodeStore.
func (s *Store) File(ctx context.Context, org grn.GRN, id string) (document.Node, []byte, error) {
	n, err := s.Node(ctx, org, id)
	if err != nil {
		return document.Node{}, nil, err
	}
	if n.Kind != document.NodeFile {
		return document.Node{}, nil, document.ErrNotFile
	}
	pid, _ := nodeID(id)
	row, err := s.q.GetNodeFile(ctx, db.GetNodeFileParams{OrgGrn: org.String(), NodeID: pid})
	if err != nil {
		return document.Node{}, nil, pgxerr.Classify(err, "read file", document.ErrNoFile, nil)
	}
	return n, row.Data, nil
}

// Usage implements document.NodeStore.
func (s *Store) Usage(ctx context.Context, org grn.GRN) (int64, error) {
	used, err := s.q.CoworkUsage(ctx, org.String())
	return used, pgxerr.Classify(err, "read Cowork usage", nil, nil)
}

// Tree implements document.NodeStore.
func (s *Store) Tree(ctx context.Context, org grn.GRN) ([]document.Node, error) {
	var out []document.Node
	err := s.tx(ctx, org, "read page tree", func(q *db.Queries) error {
		rows, err := q.ListPageTree(ctx, db.ListPageTreeParams{OrgGrn: org.String(), Max: document.TreeNodes})
		if err != nil {
			return pgxerr.Classify(err, "read page tree", nil, nil)
		}
		out, err = nodesOf(rows, func(r db.ListPageTreeRow) db.GetNodeRow { return db.GetNodeRow(r) })
		return err
	})
	return out, err
}

// Pins implements document.NodeStore.
func (s *Store) Pins(ctx context.Context, org grn.GRN) ([]document.Node, error) {
	rows, err := s.q.ListNodePins(ctx, org.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "read pins", nil, nil)
	}
	return nodesOf(rows, func(r db.ListNodePinsRow) db.GetNodeRow { return db.GetNodeRow(r) })
}

// Pin implements document.NodeStore.
func (s *Store) Pin(ctx context.Context, org grn.GRN, id string, on bool) error {
	return s.tx(ctx, org, "pin page", func(q *db.Queries) error {
		cur, err := lock(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		pid, _ := nodeID(cur.ID)
		if !on {
			return pgxerr.Classify(q.UnpinNode(ctx, db.UnpinNodeParams{NodeID: pid, OrgGrn: org.String()}), "unpin page", nil, nil)
		}
		if cur.Reserved != "" || cur.TrashedAt != nil {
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
	err := s.tx(ctx, org, "record run", func(q *db.Queries) error {
		cur, err := lock(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		run, err := document.ApplyRun(cur, bot, r)
		if err != nil {
			return err
		}
		pid, _ := nodeID(cur.ID)
		if err := q.InsertRun(ctx, db.InsertRunParams{
			OrgGrn: org.String(), NodeID: pid, Bot: run.Bot, At: pgtype.Timestamptz{Time: run.At, Valid: true}, Outcome: string(run.Outcome), Note: run.Note,
		}); err != nil {
			return pgxerr.Classify(err, "record run", nil, nil)
		}
		if err := q.TrimRuns(ctx, db.TrimRunsParams{OrgGrn: org.String(), NodeID: pid, Keep: document.MaxRuns}); err != nil {
			return pgxerr.Classify(err, "trim runs", nil, nil)
		}
		// A run is a version of the page, written by the bot.
		n = cur
		n.Editor, n.Version = bot, cur.Version+1
		if err := rewrite(ctx, q, org, cur, &n, "run"); err != nil {
			return err
		}
		n.Runs, err = runsOf(ctx, q, org, pid)
		return err
	})
	return n, err
}

// Trail implements document.NodeStore.
func (s *Store) Trail(ctx context.Context, org grn.GRN, id string) ([]string, error) {
	n, err := s.Node(ctx, org, id)
	if err != nil {
		return nil, err
	}
	up, err := ancestors(ctx, s.q, org, mustID(id))
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(up)+1)
	for i := len(up) - 1; i >= 0; i-- {
		out = append(out, up[i].Title)
	}
	return append(out, n.Title), nil
}

// lockWhole takes the organization's lock and then the page id and every
// page under it, in one order and the page itself among them, for a
// delete: no page under it is restricted, moved in or made between what
// the delete reads and what it takes, and two deletes that meet wait for
// one another.
func lockWhole(ctx context.Context, q *db.Queries, org grn.GRN, id string) error {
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
func sameListed(ctx context.Context, q *db.Queries, org grn.GRN, pid pgtype.UUID, checked []string) error {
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
func lockSubtree(ctx context.Context, q *db.Queries, org grn.GRN, pid pgtype.UUID) error {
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
