package document

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// An organization's Cowork is a tree of nodes (ADR-0287). Every node is
// a markdown body plus properties, and its path, the names from the top
// joined by "/", is its key. Only a drawer holds children; a drawer is a
// folder and a database at once, whose fields its children's properties
// follow.

// NodeType is what a node is. The seven are fixed for the first release.
type NodeType string

// The types of node.
const (
	NodeDrawer   NodeType = "drawer"
	NodePage     NodeType = "page"
	NodeChatRoom NodeType = "chat_room"
	NodeSchedule NodeType = "schedule"
	NodeTodo     NodeType = "todo"
	NodeFile     NodeType = "file"
	NodeCanvas   NodeType = "canvas"
)

// NodeTypes are the types a node may be.
var NodeTypes = []NodeType{NodeDrawer, NodePage, NodeChatRoom, NodeSchedule, NodeTodo, NodeFile, NodeCanvas}

// Reserved names a drawer the platform keeps at the top of every
// organization's Cowork; a member neither makes, moves, renames nor
// trashes one.
type Reserved string

// The reserved drawers.
const (
	// ReservedTrash holds what was deleted until it is deleted for good
	// or restored.
	ReservedTrash Reserved = "trash"
	// ReservedMemory holds the bots' memory. A member reaches nothing
	// under it: a bot's memory is the bot's and its owner's (#2889).
	ReservedMemory Reserved = "memory"
)

// The paths of the reserved drawers. A name a member gives never starts
// with a dot, so neither can be taken.
const (
	TrashPath  = ".trash"
	MemoryPath = ".memory"
)

// ReservedPaths are the reserved drawers by path.
var ReservedPaths = map[string]Reserved{TrashPath: ReservedTrash, MemoryPath: ReservedMemory}

// FieldKind is what a drawer field holds.
type FieldKind string

// The kinds of field.
const (
	FieldText     FieldKind = "text"
	FieldNumber   FieldKind = "number"
	FieldDate     FieldKind = "date"
	FieldPerson   FieldKind = "person"
	FieldSelect   FieldKind = "select"
	FieldCheckbox FieldKind = "checkbox"
)

// FieldKinds are the kinds a field may be.
var FieldKinds = []FieldKind{FieldText, FieldNumber, FieldDate, FieldPerson, FieldSelect, FieldCheckbox}

// View is how a drawer shows its children.
type View string

// The views of a drawer.
const (
	ViewList     View = "list"
	ViewTable    View = "table"
	ViewBoard    View = "board"
	ViewCalendar View = "calendar"
)

// Views are the views a drawer may have.
var Views = []View{ViewList, ViewTable, ViewBoard, ViewCalendar}

// The limits of the tree, beside MaxContentBytes for a body.
const (
	// MaxDrawerDepth is how deep drawers nest: a drawer at the top is
	// at depth 1, and none is deeper than 3. The reserved trash is not
	// counted, so a deleted drawer keeps what it held.
	MaxDrawerDepth  = 3
	MaxNameRunes    = 100
	MaxFields       = 30
	MaxFieldRunes   = 50
	MaxOptions      = 50
	MaxOptionRunes  = 50
	MaxTextRunes    = 1000
	MaxFileBytes    = 8 << 20
	MaxSearchRunes  = 200
	ChildrenPerPage = 200
	SearchResults   = 50
	// SpaceLimitBytes is what an organization's Cowork may hold: the
	// bytes of its nodes, their versions and their files.
	SpaceLimitBytes = 1 << 30
	// TreeNodes is the most nodes a tree answers (ADR-0288).
	TreeNodes = 2000
	// MaxPins is the most nodes an organization pins (ADR-0288).
	MaxPins = 20
)

// Sentinel errors.
var (
	ErrNodeName = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.name",
		fmt.Sprintf("a name is 1 to %d characters on one line, with no \"/\", and does not start with \".\"", MaxNameRunes),
		map[string]string{"max": strconv.Itoa(MaxNameRunes)})
	ErrNodeType  = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.type", "a node is a drawer, page, chat_room, schedule, todo, file or canvas", nil)
	ErrNodeBody  = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.body", "this type of node keeps no body", nil)
	ErrPath      = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.path", "a path is names joined by \"/\"", nil)
	ErrNotDrawer = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.not_drawer", "only a drawer holds other nodes", nil)
	ErrDepth     = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.depth",
		fmt.Sprintf("drawers nest at most %d deep", MaxDrawerDepth), map[string]string{"max": strconv.Itoa(MaxDrawerDepth)})
	ErrIntoItself = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.into_itself", "a drawer does not move into itself or what it holds", nil)
	ErrField      = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.field",
		fmt.Sprintf("a drawer has at most %d fields, each with a name of 1 to %d characters unique in the drawer and a kind of text, number, date, person, select or checkbox; a select has 1 to %d options", MaxFields, MaxFieldRunes, MaxOptions), nil)
	ErrView     = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.view", "a drawer's view is list, table, board or calendar", nil)
	ErrProperty = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.property",
		"a property is one of the drawer's fields and holds what its kind holds", nil)
	ErrQuery    = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.query", fmt.Sprintf("a search is 1 to %d characters", MaxSearchRunes), nil)
	ErrReserved = errorx.NewWithCode(errorx.KindPermissionDenied, "cowork.reserved",
		"the trash and the bots' memory are kept by garam: they are not made, moved, renamed or deleted, "+
			"nothing is filed in the memory here, and what is in the trash is restored before it is changed", nil)
	ErrUnknownNode = errorx.NewWithCode(errorx.KindNotFound, "cowork.unknown", "no such node", nil)
	ErrUnknownPath = errorx.NewWithCode(errorx.KindNotFound, "cowork.unknown_parent", "no drawer at this path", nil)
	ErrTaken       = errorx.NewWithCode(errorx.KindAlreadyExists, "cowork.taken", "the drawer holds a node of this name", nil)
	ErrNotTrashed  = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.not_trashed", "only a node in the trash is restored or deleted for good", nil)
	ErrNotFile     = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.not_file", "only a file node keeps a file", nil)
	ErrFileSize    = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.file_size",
		fmt.Sprintf("a file is at most %d MiB", MaxFileBytes>>20), map[string]string{"mib": strconv.Itoa(MaxFileBytes >> 20)})
	ErrNoFile = errorx.NewWithCode(errorx.KindNotFound, "cowork.no_file", "the file node has no file yet", nil)
	ErrFull   = errorx.NewWithCode(errorx.KindResourceExhausted, "cowork.full",
		fmt.Sprintf("the organization's Cowork holds at most %d GiB", SpaceLimitBytes>>30), map[string]string{"gib": strconv.Itoa(SpaceLimitBytes >> 30)})
	// ErrNotYours is deleting for good what another member made without
	// managing documents.
	ErrNotYours = errorx.NewWithCode(errorx.KindPermissionDenied, "cowork.not_yours",
		"only who made it or an administrator deletes it for good", nil)
	ErrPins = errorx.NewWithCode(errorx.KindResourceExhausted, "cowork.pins",
		fmt.Sprintf("an organization pins at most %d nodes", MaxPins), nil)
)

// Field is one column of a drawer's children.
type Field struct {
	Name    string    `json:"name"`
	Kind    FieldKind `json:"kind"`
	Options []string  `json:"options,omitempty"`
}

// Drawer is what a drawer node says of its children: the fields their
// properties follow, the type and the template a new child takes where
// it names none, and how it shows them.
type Drawer struct {
	Fields      []Field  `json:"fields"`
	DefaultType NodeType `json:"defaultType"`
	Template    string   `json:"template"`
	View        View     `json:"view"`
}

// DefaultDrawer is the drawer a new drawer is when it says nothing of
// itself: no fields, pages, no template, a list.
func DefaultDrawer() Drawer {
	return Drawer{Fields: []Field{}, DefaultType: NodePage, View: ViewList}
}

// Properties are a node's values of its drawer's fields, by field name.
type Properties map[string]any

// Node is one node of an organization's Cowork.
type Node struct {
	ID     string
	Path   string
	Parent string
	Name   string
	Type   NodeType
	// Reserved is set on the two drawers garam keeps.
	Reserved   Reserved
	Body       string
	Properties Properties
	// Drawer is set on a drawer and on nothing else.
	Drawer *Drawer
	// TrashedFrom is the path of the drawer it was in before it went to
	// the trash, '' for the top; set on what was deleted and on nothing
	// under it.
	TrashedFrom *string
	// File is set on a file node that holds a file.
	File *FileInfo
	// Schedule is set on a schedule and Todo on a to-do, and neither on
	// anything else (ADR-0294).
	Schedule  *Schedule
	Todo      *Todo
	Author    string
	Editor    string
	Version   int
	Size      int64
	CreatedAt time.Time
	ChangedAt time.Time
}

// FileInfo is what a file node's file is.
type FileInfo struct {
	MediaType string
	Bytes     int
}

// NodeVersion is one version of a node.
type NodeVersion struct {
	Version    int
	Kind       string
	Path       string
	Body       string
	Properties Properties
	Drawer     *Drawer
	Schedule   *Schedule
	Todo       *Todo
	Editor     string
	At         time.Time
}

// NodeDraft is a node to be made in the drawer at Parent.
type NodeDraft struct {
	Parent string
	Name   string
	// Type is the drawer's default type where empty.
	Type NodeType
	// Body is the drawer's template where nil.
	Body       *string
	Properties Properties
	// Drawer is what a new drawer says of its children, the default
	// drawer where nil.
	Drawer *Drawer
	// Schedule is a new schedule's, from the next whole hour where nil;
	// Todo a new to-do's, planned and its author's where nil.
	Schedule *Schedule
	Todo     *Todo
}

// NodeChange is a change to a node: each field that is set is changed.
// A body written over Version, an earlier version, is merged into what
// others wrote since.
type NodeChange struct {
	Body       *string
	Version    int
	Properties Properties
	Drawer     *Drawer
	// Schedule and Todo replace a schedule's or a to-do's own fields
	// whole; a to-do's runs are kept.
	Schedule *Schedule
	Todo     *Todo
}

// NodeMove names where a node goes: a drawer and the name it takes
// there, its own where empty.
type NodeMove struct {
	Parent string
	Name   string
}

// NodeStore keeps the organizations' Cowork nodes. Every method is
// scoped to one organization, and a node of another answers as unknown.
type NodeStore interface {
	RoomStore
	ShareStore
	// Children answers a page of the nodes in the drawer at parent, ''
	// for the top, by name; after is the name the page before ended at.
	Children(ctx context.Context, org grn.GRN, parent string, f listfilter.Filter) ([]Node, error)
	// Node answers a node with its body.
	Node(ctx context.Context, org grn.GRN, id string) (Node, error)
	CreateNode(ctx context.Context, org grn.GRN, author string, d NodeDraft) (Node, error)
	ChangeNode(ctx context.Context, org grn.GRN, editor, id string, c NodeChange) (Node, error)
	MoveNode(ctx context.Context, org grn.GRN, editor, id string, m NodeMove) (Node, error)
	// TrashNode moves a node and what it holds to the trash.
	TrashNode(ctx context.Context, org grn.GRN, editor, id string) (Node, error)
	// RestoreNode moves a node in the trash back to where it was, or to
	// the top where that drawer is gone.
	RestoreNode(ctx context.Context, org grn.GRN, editor, id string) (Node, error)
	// PurgeNode deletes for good a node in the trash and what it holds.
	// privileged lets it delete what another member made.
	PurgeNode(ctx context.Context, org grn.GRN, editor, id string, privileged bool) error
	Versions(ctx context.Context, org grn.GRN, id string) ([]NodeVersion, error)
	Version(ctx context.Context, org grn.GRN, id string, version int) (NodeVersion, error)
	// Search answers the nodes under the path under, '' for the whole
	// space, whose name or body holds query, the latest change first.
	Search(ctx context.Context, org grn.GRN, under, query string) ([]Node, error)
	PutFile(ctx context.Context, org grn.GRN, editor, id string, data []byte) (Node, error)
	File(ctx context.Context, org grn.GRN, id string) (Node, []byte, error)
	// Usage answers the bytes the organization's Cowork holds.
	Usage(ctx context.Context, org grn.GRN) (int64, error)
	// Tree answers every node outside the trash and the memory, by path,
	// without bodies; the two reserved drawers are in it, what they hold
	// is not.
	Tree(ctx context.Context, org grn.GRN) ([]Node, error)
	// Pins answers the pinned nodes outside the trash, first pinned first.
	Pins(ctx context.Context, org grn.GRN) ([]Node, error)
	// Pin pins a node, or unpins it with on false; neither is a version.
	Pin(ctx context.Context, org grn.GRN, id string, on bool) error
	// MySchedule answers the schedules outside the trash and the memory
	// that me attends, or made naming no attendee, not over by now, the
	// earliest first (ADR-0294).
	MySchedule(ctx context.Context, org grn.GRN, me string, now time.Time) ([]Node, error)
	// MyTodos answers the to-dos outside the trash and the memory that
	// are not done and are assigned to me or that me answers for, the
	// earliest due first and the undated last.
	MyTodos(ctx context.Context, org grn.GRN, me string) ([]Node, error)
	// RecordRun records a run of bot on the to-do id assigned to it.
	RecordRun(ctx context.Context, org grn.GRN, bot, id string, r TodoRun) (Node, error)
	// Backlinks answers the nodes outside the trash and the memory whose
	// body links the node id, by path (ADR-0295).
	Backlinks(ctx context.Context, org grn.GRN, id string) ([]Node, error)
	// TakeWakes takes up to max of the meetings' wakes whose time came,
	// each once whichever process takes it (ADR-0295).
	TakeWakes(ctx context.Context, max int) ([]PlannedWake, error)
	MemoryStore
}

// MemoryStore keeps each bot's own drawer in the bots' memory, at
// MemoryOf its identifier, made the first time it is reached. A path it
// is given is in that drawer, empty for the drawer itself, and a node
// outside it answers as unknown (ADR-0295).
type MemoryStore interface {
	// Memory answers the nodes in the drawer at parent of the bot's
	// memory, by name and without their bodies, or those under it whose
	// name or body holds query where query is not empty.
	Memory(ctx context.Context, org, bot grn.GRN, parent, query string) ([]Node, error)
	MemoryNode(ctx context.Context, org, bot grn.GRN, id string) (Node, error)
	// Remember makes a node in the bot's memory, of which the bot is the
	// author.
	Remember(ctx context.Context, org, bot grn.GRN, d NodeDraft) (Node, error)
	ChangeMemory(ctx context.Context, org, bot grn.GRN, id string, c NodeChange) (Node, error)
	// Forget deletes a node of the bot's memory and what it holds for
	// good: the memory has no trash, which members read.
	Forget(ctx context.Context, org, bot grn.GRN, id string) error
}

// PlannedWake is a meeting's call on someone it names, due at its
// start.
type PlannedWake struct {
	Org  grn.GRN
	Node string
	Who  string
	At   time.Time
}

// MemoryOf is the path of a bot's own drawer in the bots' memory.
func MemoryOf(bot string) string { return Join(MemoryPath, bot) }

// Reaches says whether a call that reaches the memory drawer reach,
// empty for none, reaches the path p: anything outside the bots'
// memory, and in it reach and what reach holds.
func Reaches(p, reach string) bool {
	return !InMemory(p) || reach != "" && Within(p, reach)
}

// NodeName checks a name a member gives a node.
func NodeName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > MaxNameRunes || strings.ContainsAny(s, "/\n\r\t") ||
		strings.HasPrefix(s, ".") || !text(s) {
		return "", ErrNodeName
	}
	return s, nil
}

// CleanPath checks a path a caller names: ” for the top, or names
// joined by "/". A reserved drawer's path is a path.
func CleanPath(p string) (string, error) {
	p = strings.Trim(p, "/")
	if p == "" {
		return "", nil
	}
	if utf8.RuneCountInString(p) > 1000 {
		return "", ErrPath
	}
	for i, seg := range strings.Split(p, "/") {
		if i == 0 && ReservedPaths[seg] != "" {
			continue
		}
		if n, err := NodeName(seg); err != nil || n != seg {
			return "", ErrPath
		}
	}
	return p, nil
}

// Join is the path of name in the drawer at parent.
func Join(parent, name string) string {
	if parent == "" {
		return name
	}
	return parent + "/" + name
}

// Depth is how many names a path has.
func Depth(p string) int {
	if p == "" {
		return 0
	}
	return strings.Count(p, "/") + 1
}

// Within says whether p is under or at the path at.
func Within(p, at string) bool {
	return at == "" || p == at || strings.HasPrefix(p, at+"/")
}

// InTrash says whether a path is the trash or under it.
func InTrash(p string) bool { return Within(p, TrashPath) }

// InMemory says whether a path is the bots' memory or under it.
func InMemory(p string) bool { return Within(p, MemoryPath) }

// CheckDrawerDepth refuses a drawer at path p whose own drawers reach
// height more below it (0 for a drawer holding none). The trash counts
// nothing.
func CheckDrawerDepth(p string, height int) error {
	if InTrash(p) {
		return nil
	}
	if Depth(p)+height > MaxDrawerDepth {
		return ErrDepth
	}
	return nil
}

// Valid checks a node type.
func (t NodeType) Valid() error {
	if !slices.Contains(NodeTypes, t) {
		return ErrNodeType
	}
	return nil
}

// Valid checks a drawer and answers it with its names trimmed and its
// defaults filled.
func (d Drawer) Valid() (Drawer, error) {
	if d.DefaultType == "" {
		d.DefaultType = NodePage
	}
	if err := d.DefaultType.Valid(); err != nil {
		return Drawer{}, err
	}
	if d.View == "" {
		d.View = ViewList
	}
	if !slices.Contains(Views, d.View) {
		return Drawer{}, ErrView
	}
	if err := BodyOf(d.DefaultType, d.Template); err != nil {
		return Drawer{}, err
	}
	if len(d.Fields) > MaxFields {
		return Drawer{}, ErrField
	}
	fields := make([]Field, 0, len(d.Fields))
	seen := map[string]bool{}
	for _, f := range d.Fields {
		f.Name = strings.TrimSpace(f.Name)
		if f.Name == "" || utf8.RuneCountInString(f.Name) > MaxFieldRunes || !text(f.Name) || seen[f.Name] ||
			!slices.Contains(FieldKinds, f.Kind) {
			return Drawer{}, ErrField
		}
		seen[f.Name] = true
		if f.Kind == FieldSelect {
			if len(f.Options) == 0 || len(f.Options) > MaxOptions {
				return Drawer{}, ErrField
			}
			for _, o := range f.Options {
				if o == "" || utf8.RuneCountInString(o) > MaxOptionRunes || !text(o) {
					return Drawer{}, ErrField
				}
			}
		} else if len(f.Options) > 0 {
			return Drawer{}, ErrField
		}
		fields = append(fields, f)
	}
	d.Fields = fields
	return d, nil
}

// field is the drawer's field of that name.
func (d Drawer) field(name string) (Field, bool) {
	i := slices.IndexFunc(d.Fields, func(f Field) bool { return f.Name == name })
	if i < 0 {
		return Field{}, false
	}
	return d.Fields[i], true
}

// Check refuses properties that name no field of the drawer or hold
// what their field does not. A nil drawer, the top's, has no fields.
func (d *Drawer) Check(p Properties) error {
	for k, v := range p {
		if d == nil {
			return ErrProperty
		}
		f, ok := d.field(k)
		if !ok || !f.holds(v) {
			return ErrProperty
		}
	}
	return nil
}

// Fit keeps the properties the drawer's fields hold and drops the rest,
// for a node moved into it or a drawer whose fields changed.
func (d *Drawer) Fit(p Properties) Properties {
	out := Properties{}
	if d == nil {
		return out
	}
	for k, v := range p {
		if f, ok := d.field(k); ok && f.holds(v) {
			out[k] = v
		}
	}
	return out
}

// holds says whether a value decoded from JSON is one the field keeps.
// A null is no value, and a field without one is absent rather than
// null, so null is refused.
func (f Field) holds(v any) bool {
	switch f.Kind {
	case FieldText:
		s, ok := v.(string)
		return ok && utf8.RuneCountInString(s) <= MaxTextRunes && text(s)
	case FieldNumber:
		n, ok := number(v)
		return ok && !math.IsNaN(n) && !math.IsInf(n, 0)
	case FieldDate:
		s, ok := v.(string)
		if !ok {
			return false
		}
		if _, err := time.Parse(time.DateOnly, s); err == nil {
			return true
		}
		_, err := time.Parse(time.RFC3339, s)
		return err == nil
	case FieldPerson:
		s, ok := v.(string)
		if !ok {
			return false
		}
		_, err := grn.Parse(s)
		return err == nil
	case FieldSelect:
		s, ok := v.(string)
		return ok && slices.Contains(f.Options, s)
	case FieldCheckbox:
		_, ok := v.(bool)
		return ok
	}
	return false
}

// number reads a JSON number, which arrives as a float64 or, from a
// decoder that keeps numbers, a json.Number.
func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

// BodyOf checks a body for a node of type t: a file keeps none, a
// canvas is a canvas, and the rest are markdown.
func BodyOf(t NodeType, body string) error {
	switch t {
	case NodeFile:
		if body != "" {
			return ErrNodeBody
		}
		return nil
	case NodeCanvas:
		if body == "" {
			return nil
		}
		return Content(FormatCanvas, body)
	}
	return Content(FormatMarkdown, body)
}

// Prepare checks a draft author wrote at now against the drawer it goes
// into, whose drawer is in, and answers it with the defaults filled: the
// drawer's type and its template as body, a new drawer's own default
// drawer, and a new schedule's or to-do's own fields.
func (d NodeDraft) Prepare(in *Drawer, author string, now time.Time) (NodeDraft, error) {
	name, err := NodeName(d.Name)
	if err != nil {
		return NodeDraft{}, err
	}
	d.Name = name
	if d.Type == "" {
		d.Type = NodePage
		if in != nil {
			d.Type = in.DefaultType
		}
	}
	if err := d.Type.Valid(); err != nil {
		return NodeDraft{}, err
	}
	if d.Body == nil {
		body := ""
		if in != nil && in.DefaultType == d.Type {
			body = in.Template
		}
		d.Body = &body
	}
	if err := BodyOf(d.Type, *d.Body); err != nil {
		return NodeDraft{}, err
	}
	if d.Properties == nil {
		d.Properties = Properties{}
	}
	if err := in.Check(d.Properties); err != nil {
		return NodeDraft{}, err
	}
	switch {
	case d.Type == NodeDrawer && d.Drawer == nil:
		dr := DefaultDrawer()
		d.Drawer = &dr
	case d.Type == NodeDrawer:
		dr, err := d.Drawer.Valid()
		if err != nil {
			return NodeDraft{}, err
		}
		d.Drawer = &dr
	case d.Drawer != nil:
		return NodeDraft{}, ErrNotDrawer
	}
	if err := d.prepareItem(author, now); err != nil {
		return NodeDraft{}, err
	}
	return d, nil
}

// ApplyNode answers cur with c applied by editor, its drawer being in,
// and whether anything changed. old answers what a version of its body
// said, for a body written over an earlier version.
func ApplyNode(cur Node, in *Drawer, editor string, c NodeChange, old func(version int) (string, error)) (Node, error) {
	if cur.Reserved != "" || InTrash(cur.Path) {
		return Node{}, ErrReserved
	}
	next := cur
	changed := false
	if c.Body != nil {
		merged := *c.Body
		if c.Version != 0 && c.Version != cur.Version {
			if c.Version < 0 || c.Version > cur.Version {
				return Node{}, ErrVersion
			}
			base, err := old(c.Version)
			if err != nil {
				return Node{}, err
			}
			if merged, err = Merge(base, merged, cur.Body); err != nil {
				return Node{}, err
			}
		}
		if merged != cur.Body {
			if err := BodyOf(cur.Type, merged); err != nil {
				return Node{}, err
			}
			next.Body, changed = merged, true
		}
	}
	if c.Properties != nil {
		if err := in.Check(c.Properties); err != nil {
			return Node{}, err
		}
		if !sameJSON(c.Properties, cur.Properties) {
			next.Properties, changed = c.Properties, true
		}
	}
	if c.Drawer != nil {
		if cur.Type != NodeDrawer {
			return Node{}, ErrNotDrawer
		}
		dr, err := c.Drawer.Valid()
		if err != nil {
			return Node{}, err
		}
		if !sameJSON(dr, cur.Drawer) {
			next.Drawer, changed = &dr, true
		}
	}
	itemChanged, err := applyItem(&next, editor, c)
	if err != nil {
		return Node{}, err
	}
	if !changed && !itemChanged {
		return Node{}, ErrNoChange
	}
	next.Editor = editor
	next.Version = cur.Version + 1
	return next, nil
}

// sameJSON says whether two values encode alike, which is how they are
// kept.
func sameJSON(a, b any) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(x) == string(y)
}

// Query checks a search.
func Query(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > MaxSearchRunes || !text(s) {
		return "", ErrQuery
	}
	return s, nil
}
