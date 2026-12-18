package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"path"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ document.NodeStore = (*Store)(nil)

// nodeID reads a node's identifier; one that is no UUID names no node.
func nodeID(id string) (pgtype.UUID, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return pgtype.UUID{}, document.ErrUnknownNode
	}
	return pgtype.UUID{Bytes: u, Valid: true}, nil
}

// nodeFromRow reads a node off a row of the node queries, which share
// one shape.
func nodeFromRow(r db.GetNodeRow) (document.Node, error) {
	n := document.Node{
		ID: uuidString(r.ID), Path: r.Path, Parent: r.Parent, Name: r.Name, Type: document.NodeType(r.Type),
		Reserved: document.Reserved(r.Reserved.String), Body: r.Body,
		Author: r.AuthorGrn, Editor: r.EditorGrn, Version: int(r.Version), Size: r.Size,
		CreatedAt: r.CreatedAt.Time, ChangedAt: r.ChangedAt.Time,
	}
	if r.TrashedFrom.Valid {
		from := r.TrashedFrom.String
		n.TrashedFrom = &from
	}
	props, err := decodeProperties(r.Properties)
	if err != nil {
		return document.Node{}, err
	}
	n.Properties = props
	if n.Drawer, err = decodeDrawer(r.Drawer); err != nil {
		return document.Node{}, err
	}
	if n.Schedule, err = decodeNullable[document.Schedule](r.Schedule); err != nil {
		return document.Node{}, err
	}
	if n.Todo, err = decodeNullable[document.Todo](r.Todo); err != nil {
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
		return nil, errorx.Wrap(err, "read node properties", errorx.KindInternal)
	}
	return p, nil
}

func decodeDrawer(b []byte) (*document.Drawer, error) { return decodeNullable[document.Drawer](b) }

// decodeNullable reads a column that is null where the node has none of
// what it keeps: a drawer, a schedule or a to-do.
func decodeNullable[T any](b []byte) (*T, error) {
	if len(b) == 0 {
		return nil, nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, errorx.Wrap(err, "read node", errorx.KindInternal)
	}
	return &v, nil
}

func encode(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, errorx.Wrap(err, "write node", errorx.KindInternal)
	}
	return b, nil
}

// encodeNullable is a drawer, a schedule or a to-do as its column keeps
// it: null where none.
func encodeNullable[T any](v *T) ([]byte, error) {
	if v == nil {
		return nil, nil
	}
	return encode(v)
}

// columns are what a node's row keeps beside its body, as it keeps them.
type columns struct{ props, drawer, schedule, todo []byte }

func encodeColumns(props document.Properties, d *document.Drawer, sc *document.Schedule, td *document.Todo) (columns, error) {
	var c columns
	var err error
	if c.props, err = encode(props); err != nil {
		return columns{}, err
	}
	if c.drawer, err = encodeNullable(d); err != nil {
		return columns{}, err
	}
	if c.schedule, err = encodeNullable(sc); err != nil {
		return columns{}, err
	}
	c.todo, err = encodeNullable(td)
	return c, err
}

// size is the bytes the columns keep.
func (c columns) size() int { return len(c.props) + len(c.drawer) + len(c.schedule) + len(c.todo) }

// roomAt refuses a schedule whose room is not a chat room of the
// organization outside the trash.
func roomAt(ctx context.Context, q *db.Queries, org grn.GRN, sc *document.Schedule) error {
	if sc == nil || sc.Room == "" {
		return nil
	}
	id, err := nodeID(sc.Room)
	if err != nil {
		return document.ErrRoom
	}
	row, err := q.GetNode(ctx, db.GetNodeParams{OrgGrn: org.String(), ID: id})
	if err != nil {
		return pgxerr.Classify(err, "read the room", document.ErrRoom, nil)
	}
	if document.NodeType(row.Type) != document.NodeChatRoom || document.InTrash(row.Path) || document.InMemory(row.Path) {
		return document.ErrRoom
	}
	return nil
}

// tx runs fn in one transaction, with the organization's reserved
// drawers made first.
func (s *Store) tx(ctx context.Context, org grn.GRN, what string, fn func(q *db.Queries) error) error {
	t, err := s.pool.Begin(ctx)
	if err != nil {
		return pgxerr.Classify(err, "begin "+what, nil, nil)
	}
	defer func() { _ = t.Rollback(ctx) }()
	q := s.q.WithTx(t)
	if err := ensureReserved(ctx, q, org); err != nil {
		return err
	}
	if err := fn(q); err != nil {
		return err
	}
	if err := t.Commit(ctx); err != nil {
		return pgxerr.Classify(err, "commit "+what, nil, nil)
	}
	return nil
}

func ensureReserved(ctx context.Context, q *db.Queries, org grn.GRN) error {
	d, err := encode(document.DefaultDrawer())
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.EnsureReservedNodes(ctx, db.EnsureReservedNodesParams{OrgGrn: org.String(), Drawer: d}),
		"make the reserved drawers", nil, nil)
}

// drawerAt locks the drawer at p and answers what it says of its
// children: nil for the top. A path in the bots' memory the call does
// not reach (document.Reaches) is refused, and one that is not a drawer
// is refused as one.
func drawerAt(ctx context.Context, q *db.Queries, org grn.GRN, p, reach string) (*document.Drawer, error) {
	if p == "" {
		return nil, nil
	}
	if !document.Reaches(p, reach) {
		return nil, document.ErrReserved
	}
	row, err := q.LockNodeAtPath(ctx, db.LockNodeAtPathParams{OrgGrn: org.String(), Path: p})
	if err != nil {
		return nil, pgxerr.Classify(err, "read drawer", document.ErrUnknownPath, nil)
	}
	if document.NodeType(row.Type) != document.NodeDrawer {
		return nil, document.ErrNotDrawer
	}
	return decodeDrawer(row.Drawer)
}

// lock locks a node of the organization and reads it; one in the bots'
// memory the call does not reach answers as unknown.
func lock(ctx context.Context, q *db.Queries, org grn.GRN, id, reach string) (document.Node, error) {
	pid, err := nodeID(id)
	if err != nil {
		return document.Node{}, err
	}
	row, err := q.LockNode(ctx, db.LockNodeParams{OrgGrn: org.String(), ID: pid})
	if err != nil {
		return document.Node{}, pgxerr.Classify(err, "lock node", document.ErrUnknownNode, nil)
	}
	n, err := nodeFromRow(db.GetNodeRow(row))
	if err != nil {
		return document.Node{}, err
	}
	return n, hidden(n, reach)
}

// hidden refuses, as unknown, a node in the bots' memory the call does
// not reach. The memory drawer itself is the tree's.
func hidden(n document.Node, reach string) error {
	if n.Reserved == "" && !document.Reaches(n.Path, reach) {
		return document.ErrUnknownNode
	}
	return nil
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

// freeName is name, or name with the lowest " (n)" that no node in the
// drawer at parent has.
func freeName(ctx context.Context, q *db.Queries, org grn.GRN, parent, name string) (string, error) {
	for i := 1; ; i++ {
		try := name
		if i > 1 {
			try = name + " (" + strconv.Itoa(i) + ")"
		}
		taken, err := q.PathTaken(ctx, db.PathTakenParams{OrgGrn: org.String(), Path: document.Join(parent, try)})
		if err != nil {
			return "", pgxerr.Classify(err, "read path", nil, nil)
		}
		if !taken {
			return try, nil
		}
	}
}

// drawerHeight is how many levels of drawers a drawer at p holds below
// it, 0 where it holds none.
func drawerHeight(ctx context.Context, q *db.Queries, org grn.GRN, p string) (int, error) {
	deepest, err := q.DrawerDepthUnder(ctx, db.DrawerDepthUnderParams{OrgGrn: org.String(), Path: p})
	if err != nil {
		return 0, pgxerr.Classify(err, "read drawer depth", nil, nil)
	}
	if deepest == 0 {
		return 0, nil
	}
	return int(deepest) - document.Depth(p), nil
}

// version keeps the node's row as it now stands as its current version.
func version(ctx context.Context, q *db.Queries, id pgtype.UUID, kind, editor string) error {
	return pgxerr.Classify(q.InsertNodeVersion(ctx, db.InsertNodeVersionParams{NodeID: id, Kind: kind, EditorGrn: editor}),
		"keep the version", nil, nil)
}

func refreshSize(ctx context.Context, q *db.Queries, id pgtype.UUID) (int64, error) {
	size, err := q.RefreshNodeSize(ctx, id)
	return size, pgxerr.Classify(err, "count node size", nil, nil)
}

// Children implements document.NodeStore.
func (s *Store) Children(ctx context.Context, org grn.GRN, parent string, f listfilter.Filter) ([]document.Node, error) {
	return s.children(ctx, org, parent, f, "")
}

func (s *Store) children(ctx context.Context, org grn.GRN, parent string, f listfilter.Filter, reach string) ([]document.Node, error) {
	var out []document.Node
	err := s.tx(ctx, org, "list nodes", func(q *db.Queries) error {
		if _, err := drawerAt(ctx, q, org, parent, reach); err != nil {
			return err
		}
		rows, err := q.ListNodeChildren(ctx, db.ListNodeChildrenParams{
			OrgGrn: org.String(), Parent: parent, After: f.After.ID, Max: pgxtype.Rows(f.Limit),
		})
		if err != nil {
			return pgxerr.Classify(err, "list nodes", nil, nil)
		}
		out = make([]document.Node, 0, len(rows))
		for _, r := range rows {
			n, err := nodeFromRow(db.GetNodeRow(r))
			if err != nil {
				return err
			}
			out = append(out, n)
		}
		return nil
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
		return document.Node{}, pgxerr.Classify(err, "read node", document.ErrUnknownNode, nil)
	}
	n, err := nodeFromRow(row)
	if err != nil {
		return document.Node{}, err
	}
	return n, hidden(n, reach)
}

// CreateNode implements document.NodeStore.
func (s *Store) CreateNode(ctx context.Context, org grn.GRN, author string, d document.NodeDraft) (document.Node, error) {
	return s.create(ctx, org, author, d, "", nil)
}

// create makes a node, with first run in the same transaction before
// it.
func (s *Store) create(ctx context.Context, org grn.GRN, author string, d document.NodeDraft, reach string, first func(q *db.Queries) error) (document.Node, error) {
	var made document.Node
	err := s.tx(ctx, org, "create node", func(q *db.Queries) error {
		if first != nil {
			if err := first(q); err != nil {
				return err
			}
		}
		var err error
		made, err = create(ctx, q, org, author, d, reach)
		return err
	})
	return made, err
}

// create makes a node in the transaction of q, in the bots' memory
// only in the drawer reach.
func create(ctx context.Context, q *db.Queries, org grn.GRN, author string, d document.NodeDraft, reach string) (document.Node, error) {
	parent, err := document.CleanPath(d.Parent)
	if err != nil {
		return document.Node{}, err
	}
	if document.InTrash(parent) {
		return document.Node{}, document.ErrReserved
	}
	in, err := drawerAt(ctx, q, org, parent, reach)
	if err != nil {
		return document.Node{}, err
	}
	d, err = d.Prepare(in, author, time.Now())
	if err != nil {
		return document.Node{}, err
	}
	if err := roomAt(ctx, q, org, d.Schedule); err != nil {
		return document.Node{}, err
	}
	p := document.Join(parent, d.Name)
	if d.Type == document.NodeDrawer {
		if err := document.CheckDrawerDepth(p, 0); err != nil {
			return document.Node{}, err
		}
	}
	cols, err := encodeColumns(d.Properties, d.Drawer, d.Schedule, d.Todo)
	if err != nil {
		return document.Node{}, err
	}
	if err := fits(ctx, q, org, int64(2*(len(*d.Body)+cols.size()))); err != nil {
		return document.Node{}, err
	}
	row, err := q.InsertNode(ctx, db.InsertNodeParams{
		OrgGrn: org.String(), Path: p, Parent: parent, Name: d.Name, Type: string(d.Type), Body: *d.Body,
		Properties: cols.props, Drawer: cols.drawer, Schedule: cols.schedule, Todo: cols.todo, AuthorGrn: author,
	})
	if err != nil {
		return document.Node{}, pgxerr.Classify(err, "create node", nil, document.ErrTaken)
	}
	size, err := refreshSize(ctx, q, row.ID)
	if err != nil {
		return document.Node{}, err
	}
	if err := version(ctx, q, row.ID, "create", author); err != nil {
		return document.Node{}, err
	}
	made := document.Node{
		ID: uuidString(row.ID), Path: p, Parent: parent, Name: d.Name, Type: d.Type, Body: *d.Body,
		Properties: d.Properties, Drawer: d.Drawer, Schedule: d.Schedule, Todo: d.Todo,
		Author: author, Editor: author, Version: 1, Size: size,
		CreatedAt: row.CreatedAt.Time, ChangedAt: row.ChangedAt.Time,
	}
	return made, planWakes(ctx, q, made)
}

// ChangeNode implements document.NodeStore. The node's row is locked
// while the change is merged, so two editors' changes are applied one
// after the other and the second is merged into the first. A drawer
// whose fields change keeps, in each of its children, the values its
// fields still hold.
func (s *Store) ChangeNode(ctx context.Context, org grn.GRN, editor, id string, c document.NodeChange) (document.Node, error) {
	return s.change(ctx, org, editor, id, c, "")
}

// change changes a node the call reaches; the drawer reach itself is
// not changed.
func (s *Store) change(ctx context.Context, org grn.GRN, editor, id string, c document.NodeChange, reach string) (document.Node, error) {
	var next document.Node
	err := s.tx(ctx, org, "change node", func(q *db.Queries) error {
		cur, err := lock(ctx, q, org, id, reach)
		if err != nil {
			return err
		}
		next, err = s.changeHeld(ctx, q, org, editor, cur, c, reach)
		return err
	})
	return next, err
}

// rewrite keeps next, a change to cur, in cur's row and as a version of
// kind, with the time it changed and its new size.
func rewrite(ctx context.Context, q *db.Queries, org grn.GRN, cur document.Node, next *document.Node, kind string) error {
	cols, err := encodeColumns(next.Properties, next.Drawer, next.Schedule, next.Todo)
	if err != nil {
		return err
	}
	// The node's row takes its new size and a version of that size is
	// kept beside it.
	if err := fits(ctx, q, org, int64(2*(len(next.Body)+cols.size()))-cur.Size); err != nil {
		return err
	}
	pid, _ := nodeID(cur.ID)
	at, err := q.UpdateNode(ctx, db.UpdateNodeParams{
		OrgGrn: org.String(), ID: pid, Body: next.Body, Properties: cols.props, Drawer: cols.drawer,
		Schedule: cols.schedule, Todo: cols.todo, EditorGrn: next.Editor, Version: int32(next.Version),
	})
	if err != nil {
		return pgxerr.Classify(err, "change node", document.ErrUnknownNode, nil)
	}
	next.ChangedAt = at.Time
	if next.Size, err = refreshSize(ctx, q, pid); err != nil {
		return err
	}
	return version(ctx, q, pid, kind, next.Editor)
}

// changeHeld changes cur, which q's transaction holds locked, where the
// drawer reach is all it reaches; reach itself is not changed. A page's
// or canvas's new body is made its Yjs state's by one update, so the
// people editing it receive it (ADR-0337 decision 3).
func (s *Store) changeHeld(ctx context.Context, q *db.Queries, org grn.GRN, editor string, cur document.Node, c document.NodeChange, reach string) (document.Node, error) {
	if cur.Reserved != "" || document.InTrash(cur.Path) || cur.Path == reach {
		return document.Node{}, document.ErrReserved
	}
	in, err := drawerAt(ctx, q, org, cur.Parent, reach)
	if err != nil {
		return document.Node{}, err
	}
	pid, _ := nodeID(cur.ID)
	old := func(v int) (string, error) {
		body, err := q.NodeVersionBody(ctx, db.NodeVersionBodyParams{NodeID: pid, Version: int32(v)})
		err = pgxerr.Classify(err, "read the version", document.ErrVersion, nil)
		// A version below the current one is missing only where an
		// editor's later pushes took it over (ADR-0337 decision 5):
		// what was read there has changed since.
		if errors.Is(err, document.ErrVersion) && v < cur.Version {
			return "", document.ErrConflict
		}
		return body, err
	}
	next, err := document.ApplyNode(cur, in, editor, c, old)
	if err != nil {
		return document.Node{}, err
	}
	if c.Schedule != nil {
		if err := roomAt(ctx, q, org, next.Schedule); err != nil {
			return document.Node{}, err
		}
	}
	if err := rewrite(ctx, q, org, cur, &next, "edit"); err != nil {
		return document.Node{}, err
	}
	if next.Body != cur.Body {
		if err := s.liveText(ctx, q, org, next); err != nil {
			return document.Node{}, err
		}
	}
	if c.Drawer != nil && next.Type == document.NodeDrawer {
		if err := refit(ctx, q, org, next.Path, next.Drawer); err != nil {
			return document.Node{}, err
		}
	}
	return next, planWakes(ctx, q, next)
}

// planWakes keeps the wakes a meeting owes at its start, replacing what
// it owed before: one for each person or bot it calls on, while the
// start is still to come. A meeting in the bots' memory owes none.
// What a later move or trash changes is read again when the wake is
// taken, so nothing is planned for it here.
func planWakes(ctx context.Context, q *db.Queries, n document.Node) error {
	if n.Type != document.NodeSchedule {
		return nil
	}
	pid, err := nodeID(n.ID)
	if err != nil {
		return err
	}
	if err := q.DeleteNodeWakes(ctx, pid); err != nil {
		return pgxerr.Classify(err, "forget a meeting's wakes", nil, nil)
	}
	at, ok := document.Starts(n)
	if !ok || !at.After(time.Now()) || document.InMemory(n.Path) {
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

// refit keeps, in each child of the drawer at p, the values the
// drawer's fields hold.
func refit(ctx context.Context, q *db.Queries, org grn.GRN, p string, d *document.Drawer) error {
	rows, err := q.ChildProperties(ctx, db.ChildPropertiesParams{OrgGrn: org.String(), Parent: p})
	if err != nil {
		return pgxerr.Classify(err, "read children", nil, nil)
	}
	for _, r := range rows {
		props, err := decodeProperties(r.Properties)
		if err != nil {
			return err
		}
		kept := d.Fit(props)
		if len(kept) == len(props) {
			continue
		}
		b, err := encode(kept)
		if err != nil {
			return err
		}
		if err := q.SetNodeProperties(ctx, db.SetNodePropertiesParams{ID: r.ID, Properties: b}); err != nil {
			return pgxerr.Classify(err, "change child properties", nil, nil)
		}
		if _, err := refreshSize(ctx, q, r.ID); err != nil {
			return err
		}
	}
	return nil
}

// relocate moves cur and what it holds to name in the drawer at parent,
// whose drawer is in, keeping the properties that drawer's fields hold,
// and records it as a version of kind. trashedFrom is set on cur, and
// cleared where nil.
func relocate(ctx context.Context, q *db.Queries, org grn.GRN, editor string, cur document.Node, parent, name string, in *document.Drawer, kind string, trashedFrom *string) (document.Node, error) {
	to := document.Join(parent, name)
	if cur.Type == document.NodeDrawer {
		height, err := drawerHeight(ctx, q, org, cur.Path)
		if err != nil {
			return document.Node{}, err
		}
		if err := document.CheckDrawerDepth(to, height); err != nil {
			return document.Node{}, err
		}
	}
	props := cur.Properties
	if !document.InTrash(to) {
		props = in.Fit(cur.Properties)
	}
	b, err := encode(props)
	if err != nil {
		return document.Node{}, err
	}
	if to != cur.Path {
		if _, err := q.MoveSubtree(ctx, db.MoveSubtreeParams{
			OrgGrn: org.String(), OldPath: cur.Path, NewPath: to, NewParent: parent, NewName: name,
		}); err != nil {
			return document.Node{}, pgxerr.Classify(err, "move node", nil, document.ErrTaken)
		}
	}
	pid, _ := nodeID(cur.ID)
	var from pgtype.Text
	if trashedFrom != nil {
		from = pgtype.Text{String: *trashedFrom, Valid: true}
	}
	if err := q.MarkMoved(ctx, db.MarkMovedParams{OrgGrn: org.String(), ID: pid, TrashedFrom: from, Properties: b, EditorGrn: editor}); err != nil {
		return document.Node{}, pgxerr.Classify(err, "move node", nil, nil)
	}
	size, err := refreshSize(ctx, q, pid)
	if err != nil {
		return document.Node{}, err
	}
	if err := version(ctx, q, pid, kind, editor); err != nil {
		return document.Node{}, err
	}
	row, err := q.GetNode(ctx, db.GetNodeParams{OrgGrn: org.String(), ID: pid})
	if err != nil {
		return document.Node{}, pgxerr.Classify(err, "read node", document.ErrUnknownNode, nil)
	}
	n, err := nodeFromRow(row)
	n.Size = size
	return n, err
}

// MoveNode implements document.NodeStore.
func (s *Store) MoveNode(ctx context.Context, org grn.GRN, editor, id string, m document.NodeMove) (document.Node, error) {
	var moved document.Node
	err := s.tx(ctx, org, "move node", func(q *db.Queries) error {
		cur, err := lock(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		if cur.Reserved != "" || document.InTrash(cur.Path) {
			return document.ErrReserved
		}
		parent, err := document.CleanPath(m.Parent)
		if err != nil {
			return err
		}
		if document.InTrash(parent) {
			return document.ErrReserved
		}
		if document.Within(parent, cur.Path) {
			return document.ErrIntoItself
		}
		name := cur.Name
		if m.Name != "" {
			if name, err = document.NodeName(m.Name); err != nil {
				return err
			}
		}
		if parent == cur.Parent && name == cur.Name {
			return document.ErrNoChange
		}
		in, err := drawerAt(ctx, q, org, parent, "")
		if err != nil {
			return err
		}
		moved, err = relocate(ctx, q, org, editor, cur, parent, name, in, "move", nil)
		return err
	})
	return moved, err
}

// TrashNode implements document.NodeStore.
func (s *Store) TrashNode(ctx context.Context, org grn.GRN, editor, id string) (document.Node, error) {
	var trashed document.Node
	err := s.tx(ctx, org, "trash node", func(q *db.Queries) error {
		cur, err := lock(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		if cur.Reserved != "" || document.InTrash(cur.Path) {
			return document.ErrReserved
		}
		name, err := freeName(ctx, q, org, document.TrashPath, cur.Name)
		if err != nil {
			return err
		}
		trashed, err = relocate(ctx, q, org, editor, cur, document.TrashPath, name, nil, "trash", &cur.Parent)
		return err
	})
	return trashed, err
}

// RestoreNode implements document.NodeStore.
func (s *Store) RestoreNode(ctx context.Context, org grn.GRN, editor, id string) (document.Node, error) {
	var restored document.Node
	err := s.tx(ctx, org, "restore node", func(q *db.Queries) error {
		cur, err := lock(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		if cur.Parent != document.TrashPath || cur.TrashedFrom == nil {
			return document.ErrNotTrashed
		}
		parent := *cur.TrashedFrom
		in, err := drawerAt(ctx, q, org, parent, "")
		if err != nil {
			// The drawer it was in is gone or is no drawer now: it
			// comes back at the top.
			if !errorx.IsKind(err, errorx.KindNotFound) && !errors.Is(err, document.ErrNotDrawer) {
				return err
			}
			parent, in = "", nil
		}
		if parent != "" && cur.Type == document.NodeDrawer {
			height, err := drawerHeight(ctx, q, org, cur.Path)
			if err != nil {
				return err
			}
			if document.CheckDrawerDepth(document.Join(parent, cur.Name), height) != nil {
				parent, in = "", nil
			}
		}
		name, err := freeName(ctx, q, org, parent, cur.Name)
		if err != nil {
			return err
		}
		restored, err = relocate(ctx, q, org, editor, cur, parent, name, in, "restore", nil)
		return err
	})
	return restored, err
}

// PurgeNode implements document.NodeStore.
func (s *Store) PurgeNode(ctx context.Context, org grn.GRN, editor, id string, privileged bool) error {
	return s.tx(ctx, org, "purge node", func(q *db.Queries) error {
		cur, err := lock(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		if cur.Reserved != "" || !document.InTrash(cur.Path) {
			return document.ErrNotTrashed
		}
		if cur.Author != editor && !privileged {
			return document.ErrNotYours
		}
		_, err = q.DeleteSubtree(ctx, db.DeleteSubtreeParams{OrgGrn: org.String(), Path: cur.Path})
		return pgxerr.Classify(err, "purge node", nil, nil)
	})
}

func versionFromRow(r db.GetNodeVersionRow) (document.NodeVersion, error) {
	props, err := decodeProperties(r.Properties)
	if err != nil {
		return document.NodeVersion{}, err
	}
	dr, err := decodeDrawer(r.Drawer)
	if err != nil {
		return document.NodeVersion{}, err
	}
	sc, err := decodeNullable[document.Schedule](r.Schedule)
	if err != nil {
		return document.NodeVersion{}, err
	}
	td, err := decodeNullable[document.Todo](r.Todo)
	if err != nil {
		return document.NodeVersion{}, err
	}
	return document.NodeVersion{
		Version: int(r.Version), Kind: r.Kind, Path: r.Path, Body: r.Body, Properties: props, Drawer: dr,
		Schedule: sc, Todo: td, Editor: r.EditorGrn, At: r.At.Time,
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

// Search implements document.NodeStore.
func (s *Store) Search(ctx context.Context, org grn.GRN, under, query string) ([]document.Node, error) {
	return s.search(ctx, org, under, query, "")
}

func (s *Store) search(ctx context.Context, org grn.GRN, under, query, reach string) ([]document.Node, error) {
	under, err := document.CleanPath(under)
	if err != nil {
		return nil, err
	}
	if !document.Reaches(under, reach) {
		return nil, document.ErrReserved
	}
	rows, err := s.q.SearchNodes(ctx, db.SearchNodesParams{
		OrgGrn: org.String(), Under: under, Query: query, Reach: reach, Max: document.SearchResults,
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "search nodes", nil, nil)
	}
	out := make([]document.Node, 0, len(rows))
	for _, r := range rows {
		n, err := nodeFromRow(db.GetNodeRow(r))
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// PutFile implements document.NodeStore. The file's media type is read
// from the node's name.
func (s *Store) PutFile(ctx context.Context, org grn.GRN, editor, id string, data []byte) (document.Node, error) {
	if len(data) > document.MaxFileBytes {
		return document.Node{}, document.ErrFileSize
	}
	var n document.Node
	err := s.tx(ctx, org, "put file", func(q *db.Queries) error {
		cur, err := lock(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		if cur.Type != document.NodeFile {
			return document.ErrNotFile
		}
		if document.InTrash(cur.Path) {
			return document.ErrReserved
		}
		had := 0
		if cur.File != nil {
			had = cur.File.Bytes
		}
		if err := fits(ctx, q, org, int64(len(data)-had)); err != nil {
			return err
		}
		media := mime.TypeByExtension(path.Ext(cur.Name))
		if media == "" {
			media = "application/octet-stream"
		}
		pid, _ := nodeID(cur.ID)
		if err := q.PutNodeFile(ctx, db.PutNodeFileParams{NodeID: pid, MediaType: media, Data: data}); err != nil {
			return pgxerr.Classify(err, "keep file", nil, nil)
		}
		if err := q.TouchNodeFile(ctx, db.TouchNodeFileParams{ID: pid, EditorGrn: editor}); err != nil {
			return pgxerr.Classify(err, "change node", nil, nil)
		}
		if _, err := refreshSize(ctx, q, pid); err != nil {
			return err
		}
		if err := version(ctx, q, pid, "file", editor); err != nil {
			return err
		}
		row, err := q.GetNode(ctx, db.GetNodeParams{OrgGrn: org.String(), ID: pid})
		if err != nil {
			return pgxerr.Classify(err, "read node", document.ErrUnknownNode, nil)
		}
		n, err = nodeFromRow(row)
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
	if n.Type != document.NodeFile {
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
	err := s.tx(ctx, org, "read node tree", func(q *db.Queries) error {
		rows, err := q.ListNodeTree(ctx, db.ListNodeTreeParams{OrgGrn: org.String(), Max: document.TreeNodes})
		if err != nil {
			return pgxerr.Classify(err, "read node tree", nil, nil)
		}
		out = make([]document.Node, 0, len(rows))
		for _, r := range rows {
			n, err := nodeFromRow(db.GetNodeRow(r))
			if err != nil {
				return err
			}
			out = append(out, n)
		}
		return nil
	})
	return out, err
}

// Pins implements document.NodeStore.
func (s *Store) Pins(ctx context.Context, org grn.GRN) ([]document.Node, error) {
	rows, err := s.q.ListNodePins(ctx, org.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "read pins", nil, nil)
	}
	out := make([]document.Node, 0, len(rows))
	for _, r := range rows {
		n, err := nodeFromRow(db.GetNodeRow(r))
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// Pin implements document.NodeStore.
func (s *Store) Pin(ctx context.Context, org grn.GRN, id string, on bool) error {
	return s.tx(ctx, org, "pin node", func(q *db.Queries) error {
		cur, err := lock(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		pid, _ := nodeID(cur.ID)
		if !on {
			return pgxerr.Classify(q.UnpinNode(ctx, db.UnpinNodeParams{NodeID: pid, OrgGrn: org.String()}), "unpin node", nil, nil)
		}
		if cur.Reserved != "" || document.InTrash(cur.Path) {
			return document.ErrReserved
		}
		count, err := q.CountNodePins(ctx, org.String())
		if err != nil {
			return pgxerr.Classify(err, "count pins", nil, nil)
		}
		if count >= document.MaxPins {
			return document.ErrPins
		}
		return pgxerr.Classify(q.PinNode(ctx, db.PinNodeParams{NodeID: pid, OrgGrn: org.String()}), "pin node", nil, nil)
	})
}

// RecordRun implements document.NodeStore.
func (s *Store) RecordRun(ctx context.Context, org grn.GRN, bot, id string, r document.TodoRun) (document.Node, error) {
	var next document.Node
	err := s.tx(ctx, org, "record run", func(q *db.Queries) error {
		cur, err := lock(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		if next, err = document.ApplyRun(cur, bot, r); err != nil {
			return err
		}
		return rewrite(ctx, q, org, cur, &next, "run")
	})
	return next, err
}

// MySchedule implements document.NodeStore.
func (s *Store) MySchedule(ctx context.Context, org grn.GRN, me string, now time.Time) ([]document.Node, error) {
	rows, err := s.q.ListMySchedule(ctx, db.ListMyScheduleParams{
		OrgGrn: org.String(), Me: me, Now: pgtype.Timestamptz{Time: now, Valid: true}, Max: document.MyItems,
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "read my schedule", nil, nil)
	}
	out := make([]document.Node, 0, len(rows))
	for _, r := range rows {
		n, err := nodeFromRow(db.GetNodeRow(r))
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// MyTodos implements document.NodeStore.
func (s *Store) MyTodos(ctx context.Context, org grn.GRN, me string) ([]document.Node, error) {
	rows, err := s.q.ListMyTodos(ctx, db.ListMyTodosParams{OrgGrn: org.String(), Me: me, Max: document.MyItems})
	if err != nil {
		return nil, pgxerr.Classify(err, "read my to-dos", nil, nil)
	}
	out := make([]document.Node, 0, len(rows))
	for _, r := range rows {
		n, err := nodeFromRow(db.GetNodeRow(r))
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// Backlinks implements document.NodeStore by the index of the nodes a
// body links.
func (s *Store) Backlinks(ctx context.Context, org grn.GRN, id string) ([]document.Node, error) {
	if _, err := s.Node(ctx, org, id); err != nil {
		return nil, err
	}
	rows, err := s.q.ListNodeBacklinks(ctx, db.ListNodeBacklinksParams{
		OrgGrn: org.String(), Target: id, Max: document.ChildrenPerPage,
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list backlinks", nil, nil)
	}
	out := make([]document.Node, 0, len(rows))
	for _, r := range rows {
		n, err := nodeFromRow(db.GetNodeRow(r))
		if err != nil {
			return nil, err
		}
		if n.ID != id {
			out = append(out, n)
		}
	}
	return out, nil
}
