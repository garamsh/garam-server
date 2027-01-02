package document

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// An organization's Cowork is a tree of pages (ADR-0356). A page is a
// title, a body, values of its parent's properties and a sheet that
// says what its own children have, and it sits under a parent page, or
// at the top, at a position among its siblings. Its ID is its name
// everywhere; nothing addresses a page by path.

// NodeKind is what a page's body is: any kind holds children, values
// and a sheet.
type NodeKind = cowork.PageKind

// The kinds of page.
const (
	NodePage     = cowork.PageKindPage
	NodeCanvas   = cowork.PageKindCanvas
	NodeFile     = cowork.PageKindFile
	NodeChatRoom = cowork.PageKindChatRoom
)

// Reserved names a top page garam keeps for an organization; a member
// neither makes, moves, renames nor trashes it.
type Reserved string

// ReservedMemory holds the bots' memory, a home page for each bot. A
// member reaches nothing under it: a bot's memory is the bot's and its
// owner's (#2889).
const ReservedMemory Reserved = "memory"

// ReservedSkills holds the pages an organization's skills are written
// as (ADR-0429). Members read it and file pages under it.
const ReservedSkills Reserved = "skills"

// The titles of the reserved top pages.
const (
	MemoryTitle = ".memory"
	SkillsTitle = "Skills"
)

// The limits of the tree, beside MaxContentBytes for a body.
const (
	// MaxFileBytes is the most a file sent in one request holds.
	MaxFileBytes   = 8 << 20
	MaxSearchRunes = 200
	// ChildrenPerPage is how many pages a list of children answers.
	ChildrenPerPage = cowork.PageSize
	SearchResults   = 50
	// SpaceLimitBytes is what an organization's Cowork may hold: the
	// bytes of its pages, their versions and the files in the database.
	SpaceLimitBytes = 1 << 30
	// TreeNodes is the most pages a tree answers (ADR-0288).
	TreeNodes = 2000
	// MaxPins is the most pages an organization pins (ADR-0288).
	MaxPins = 20
	// ScanBatch is how many pages a search, a backlink read or the
	// agenda opens at a time.
	ScanBatch = 500
)

// Sentinel errors.
var (
	ErrNodeKind = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.page_kind", "a page is a page, canvas, file or chat_room", nil)
	ErrNodeBody = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.body", "this kind of page keeps no body", nil)
	ErrIntoSelf = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.into_itself", "a page does not move into itself or a page under it", nil)
	ErrQuery    = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.query", fmt.Sprintf("a search is 1 to %d characters", MaxSearchRunes), nil)
	ErrReserved = errorx.NewWithCode(errorx.KindPermissionDenied, "cowork.reserved",
		"garam keeps this page: it is not made, moved, renamed or deleted, nothing but a page is filed "+
			"under the skills' page and nothing under the bots' memory, and what is in the trash is restored "+
			"before it is changed", nil)
	ErrUnknownNode    = errorx.NewWithCode(errorx.KindNotFound, "cowork.unknown", "no such page", nil)
	ErrUnknownParent  = errorx.NewWithCode(errorx.KindNotFound, "cowork.unknown_parent", "no such page to go under", nil)
	ErrUnknownAfter   = errorx.NewWithCode(errorx.KindNotFound, "cowork.unknown_after", "the page to follow is not among its new siblings", nil)
	ErrSubtreeChanged = errorx.NewWithCode(errorx.KindAlreadyExists, "cowork.subtree_changed", "what the page is under or holds changed while it was checked, try again", nil)
	ErrNotTrashed     = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.not_trashed", "only a page in the trash is restored or deleted for good", nil)
	ErrTrashed        = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.trashed", "a page in the trash is restored before it is changed", nil)
	ErrNotFile        = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.not_file", "only a file page keeps a file", nil)
	ErrNoFile         = errorx.NewWithCode(errorx.KindNotFound, "cowork.no_file", "the file page has no file yet", nil)
	ErrFull           = errorx.NewWithCode(errorx.KindResourceExhausted, "cowork.full",
		fmt.Sprintf("the organization's Cowork holds at most %d GiB", SpaceLimitBytes>>30), map[string]string{"gib": strconv.Itoa(SpaceLimitBytes >> 30)})
	// ErrPageFull is a page holding as many children as one query may
	// open (ADR-0356 decision 5).
	ErrPageFull = errorx.NewWithCode(errorx.KindResourceExhausted, "cowork.page_full",
		fmt.Sprintf("a page holds at most %d children", cowork.MaxChildren), map[string]string{"max": strconv.Itoa(cowork.MaxChildren)})
	// ErrNotYours is deleting for good what another member made without
	// managing documents.
	ErrNotYours = errorx.NewWithCode(errorx.KindPermissionDenied, "cowork.not_yours",
		"only who made it or an administrator deletes it for good", nil)
	ErrPins = errorx.NewWithCode(errorx.KindResourceExhausted, "cowork.pins",
		fmt.Sprintf("an organization pins at most %d pages", MaxPins), nil)
)

// Properties are a page's values by property ID, each as JSON in the
// form its property's kind gives it, as they are kept (ADR-0363
// decision 4). A page holds a value only for a property it has.
type Properties map[string]json.RawMessage

// Values reads the properties as the values of the definitions defs:
// a value that is not of its property's kind is left out.
func (p Properties) Values(defs cowork.Defined) cowork.Values {
	out := cowork.Values{}
	for id, raw := range p {
		def, ok := defs[cowork.PropertyID(id)]
		if !ok {
			continue
		}
		if v, ok := def.Parse(raw); ok {
			out[def.ID] = v
		}
	}
	return out
}

// PropertiesOf keeps values as properties.
func PropertiesOf(v cowork.Values) Properties {
	out := Properties{}
	for id, value := range v {
		raw, err := json.Marshal(value)
		if err == nil {
			out[string(id)] = raw
		}
	}
	return out
}

// Node is one page of an organization's Cowork.
type Node struct {
	ID string
	// Parent is the ID of the page it is under, '' at the top.
	Parent string
	// Position orders it among its siblings, compared as text.
	Position string
	Title    string
	Kind     NodeKind
	// Reserved is set on a page garam keeps.
	Reserved   Reserved
	Body       string
	Properties Properties
	// Sheet is what the page says of its children, nil where it was
	// never given one.
	Sheet *cowork.Sheet
	// OwnSheet is set where the page has a sheet only for the properties
	// it keeps to itself, which does not make it a drawer. It is kept
	// with the sheet and is never answered.
	OwnSheet bool
	// Links are the IDs of the pages and views its body links.
	Links []string
	// TrashedAt is set on a page in the trash and on everything under
	// it.
	TrashedAt *time.Time
	// File is set on a file page that holds a file.
	File *FileInfo
	// Runs are the runs of the bots it was assigned to, the oldest
	// first, read where the page is read alone.
	Runs      []Run
	Author    string
	Editor    string
	Version   int
	Size      int64
	CreatedAt time.Time
	ChangedAt time.Time
	// Outside is whether outside words are in the page (garam ADR-0481
	// decision 17), true where garam cannot tell.
	Outside bool
}

// FileInfo is what a file page's file is.
type FileInfo struct {
	// ID is the file's in the store of files, '' for one kept in the
	// database.
	ID string
	// Name is what its upload called it, '' for one kept without a name,
	// which the page's title names.
	Name      string
	MediaType string
	Bytes     int
}

// NodeVersion is one version of a page.
type NodeVersion struct {
	Version    int
	Kind       string
	Title      string
	Parent     string
	Body       string
	Properties Properties
	Sheet      *cowork.Sheet
	OwnSheet   bool
	Editor     string
	// FileID is the ID of the file the page had, '' where the version
	// recorded none, which does not say that it had none.
	FileID string
	// Name is what a person or a bot called it, '' where none did.
	Name string
	// Authors are whose changes it holds, the first to change first, and
	// Causes what they were for, where any said.
	Authors []string
	// On are those of Authors that wrote on an errand, one for each
	// name and owner they had.
	On     []ErrandAuthor
	Causes []Change
	At     time.Time
}

// NodeDraft is a page to be made under Parent.
type NodeDraft struct {
	// Parent is the ID of the page it goes under, '' for the top.
	Parent string
	// After is the ID of the sibling it follows, '' to be first.
	After string
	Title string
	// Kind is a page where empty.
	Kind NodeKind
	// Body is the parent's template where nil.
	Body       *string
	Properties Properties
	// Sheet is what the new page says of its children.
	Sheet *cowork.Sheet
	// Drawer says the page is made as a drawer, as the node operations
	// make one with or without a field (garam ADR-0410).
	Drawer bool
	// Given is whom the page is shared with for the task its values make
	// of it.
	Given Given
	// TemplateOf is the page to save as a template, and FromTemplate the
	// template to start from. Where one is set, the store reads that page
	// and drafts from it in the write's own transaction (garam ADR-0436).
	TemplateOf, FromTemplate string
	// Quiet says making the page tells nobody it names: a template, and a
	// page started from one.
	Quiet bool
	// Outside is that what the draft was made from bears the mark of
	// outside words, which the page bears then too.
	Outside bool
}

// NodeChange is a change to a page's title and body: each field that
// is set is changed. A body written over Version, an earlier version,
// is merged into what others wrote since.
type NodeChange struct {
	Title   *string
	Body    *string
	Version int
}

// NodeMove names where a page goes: under Parent, ” for the top,
// after the sibling After, ” to be first.
type NodeMove struct {
	Parent string
	After  string
	// List and ListNow are the pages whose lists decided who reads the
	// page moved and the one it goes under when the caller was asked, each
	// empty for none. Where either is another by the time it moves, the
	// move refuses with ErrSubtreeChanged.
	List, ListNow string
	// Right is by what the caller changes who the page is open to, and
	// Manages whether they may: as one who manages it, or as who made it.
	// Without it the move refuses where another list would decide, and
	// with ErrMoveGains where it raises anybody's role.
	Right   ScopeRight
	Manages bool
	// Confirmed is the stamp of the effect the person confirmed, '' for
	// a move made without asking. Where the move's effect has another
	// stamp it refuses with ErrMoveChanged.
	Confirmed string
}

// NodeRestore is what the caller of a restore was asked about: whether
// the page comes back at the top, its parent being in the trash, and by
// what they change who it is open to then. Where that is another by the
// time it comes back, the restore refuses with ErrSubtreeChanged.
type NodeRestore struct {
	ToTop bool
	Right ScopeRight
}

// Cursor is where a page of a list ended: the last page's position and
// ID, or its change time and ID for a scan.
type Cursor struct {
	Position string
	At       time.Time
	ID       string
}

// Visible keeps the pages a caller may read, the policy's answer
// (ADR-0356 decision 9). A list, a view, a search and the agenda
// open pages and keep what it lets through.
type Visible func(ctx context.Context, pages []Node) ([]Node, error)

// Everything is the Visible of a caller who reads every page of the
// organization.
func Everything(_ context.Context, pages []Node) ([]Node, error) { return pages, nil }

// Without is what a list of pages leaves out: Tasks each task and what
// is under it, Files each file under a page and what is under that, a
// file at the top staying.
type Without struct {
	Tasks, Files bool
}

// Crumb is one page on the way from the top down to a page.
type Crumb struct {
	ID    string
	Title string
}

// NodeStore keeps the organizations' Cowork pages. Every method is
// scoped to one organization, and a page of another answers as unknown.
type NodeStore interface {
	RoomStore
	ShareStore
	VersionStore
	TaskStore
	ErrandStore
	FileStore
	// Children answers a page of the children of the page parent, '' for
	// the top, outside the trash, by position, after the cursor, less
	// what without leaves out.
	Children(ctx context.Context, org grn.GRN, parent string, without Without, after Cursor, limit int) ([]Node, error)
	// AllChildren answers every child of parent outside the trash, with
	// no body, for a view to filter and sort.
	AllChildren(ctx context.Context, org grn.GRN, parent string) ([]Node, error)
	// Templates answers every template outside the trash, with no body, in
	// no order (garam ADR-0436). No other list holds one.
	Templates(ctx context.Context, org grn.GRN) ([]Node, error)
	// Drawers answers the ids of org's drawers, never nil. Each is told
	// by its sheet, so the answer opens the sheets of the pages at the top.
	Drawers(ctx context.Context, org grn.GRN) ([]string, error)
	// Recent answers the pages that changed last, with no body, after the
	// cursor: none in the trash or the bots' memory, no task and nothing
	// under one, none of drawers, which are Drawers' answer, and no file
	// under a page that is none of them.
	Recent(ctx context.Context, org grn.GRN, drawers []string, after Cursor, limit int) ([]Node, error)
	// Files answers the pages that are files, the latest changed first
	// and then by the greater ID, with no body, after the cursor: none
	// in the trash or the bots' memory.
	Files(ctx context.Context, org grn.GRN, after Cursor, limit int) ([]Node, error)
	// Trash answers the pages in the trash whose parent is not, and none
	// of the bots' memory, which has no trash.
	Trash(ctx context.Context, org grn.GRN) ([]Node, error)
	// PageTitles answers, by the id asked, the title of each page of ids
	// that a member reaches and that is outside the trash; a page that is
	// neither, or whose title does not open, is left out. Who may read
	// each is the caller's to ask.
	PageTitles(ctx context.Context, org grn.GRN, ids []string) (map[string]string, error)
	// MarkedPages answers, by its ID, of each page of ids that is there
	// whether outside words are in it.
	MarkedPages(ctx context.Context, org grn.GRN, ids []string) (map[string]bool, error)
	// Node answers a page with its body and its runs.
	Node(ctx context.Context, org grn.GRN, id string) (Node, error)
	CreateNode(ctx context.Context, org grn.GRN, author string, d NodeDraft) (Node, error)
	// ChangeNode changes the title and the body over a version.
	ChangeNode(ctx context.Context, org grn.GRN, editor, id string, c NodeChange) (Node, error)
	// SetProperties sets and clears values over a version, null clearing
	// one; a version that is not the latest is ErrConflict, and 0 names
	// none and writes over the latest.
	SetProperties(ctx context.Context, org grn.GRN, editor, id string, version int, patch map[string]json.RawMessage) (Node, error)
	// ChangeLegacy applies what a deprecated node change writes, its
	// body, values and sheet, as one transaction.
	ChangeLegacy(ctx context.Context, org grn.GRN, editor, id string, c LegacyChange) (Node, error)
	// ChangeSheet replaces a page's sheet over a version.
	// writable is as LegacyChange's.
	ChangeSheet(ctx context.Context, org grn.GRN, editor, id string, sheet cowork.Sheet, version int, writable map[string]string) (Node, error)
	// Unfitted answers the pages under the page id that hold a value the
	// sheet would no longer define: the ones a change to it would take
	// values from, so the caller asks which of them the editor may write.
	// Each is with its reach, who the lists and shares of it and of the
	// pages above it are for, which the change holds the answer to.
	Unfitted(ctx context.Context, org grn.GRN, id string, sheet func(cur *cowork.Sheet) cowork.Sheet) (map[string]string, error)
	// ParentSheets answers the sheet of each of the pages ids, by its ID,
	// nil for one with none.
	ParentSheets(ctx context.Context, org grn.GRN, ids []string) (map[string]*cowork.Sheet, error)
	MoveNode(ctx context.Context, org grn.GRN, editor, id string, m NodeMove) (Node, error)
	// PreviewMoveNode answers what MoveNode would change of who may
	// reach the page, and refuses what it would refuse. It changes
	// nothing.
	PreviewMoveNode(ctx context.Context, org grn.GRN, editor, id string, m NodeMove) (MoveEffect, error)
	// TrashNode marks a page and everything under it trashed. checked
	// is the pages shared only to those listed, itself or under it, that
	// the caller was asked about; where they, read in the same
	// transaction, are others, it refuses with ErrSubtreeChanged. The
	// public links of all of them are taken back.
	TrashNode(ctx context.Context, org grn.GRN, editor, id string, checked []string) (Node, error)
	// RestoreNode clears the mark on a page in the trash and on what is
	// under it.
	RestoreNode(ctx context.Context, org grn.GRN, editor, id string, asked NodeRestore) (Node, error)
	// PurgeNode deletes for good a page in the trash and what it holds.
	// privileged lets it delete what another member made. checked is as
	// TrashNode's.
	PurgeNode(ctx context.Context, org grn.GRN, editor, id string, privileged bool, checked []string) error
	// Versions and Version read a page's past. reach is the home page of
	// the bot whose memory the page is in, "" outside it.
	Versions(ctx context.Context, org grn.GRN, id, reach string) ([]NodeVersion, error)
	Version(ctx context.Context, org grn.GRN, id, reach string, version int) (NodeVersion, error)
	// Scan answers up to max pages outside the trash and the bots'
	// memory, the latest change first, after the cursor, with their
	// bodies: what a search, a backlink read and the agenda open.
	Scan(ctx context.Context, org grn.GRN, after Cursor, max int) ([]Node, error)
	// Usage answers the bytes the organization's Cowork holds.
	Usage(ctx context.Context, org grn.GRN) (int64, error)
	// Tree answers every page outside the trash and the memory, by
	// position, without bodies; the reserved page is in it, what it
	// holds is not. It is less what without leaves out.
	Tree(ctx context.Context, org grn.GRN, without Without) ([]Node, error)
	// Descendants answers the IDs of every page under the page id that
	// is outside the trash.
	Descendants(ctx context.Context, org grn.GRN, id string) ([]string, error)
	// Trail answers the pages from the top down to the page id, itself
	// last. It asks nothing of who reads: a caller names a page above
	// only to one who may read it.
	Trail(ctx context.Context, org grn.GRN, id string) ([]Crumb, error)
	// Pins answers the pinned pages outside the trash, first pinned first.
	Pins(ctx context.Context, org grn.GRN) ([]Node, error)
	// Pin pins a page, or unpins it with on false; neither is a version.
	Pin(ctx context.Context, org grn.GRN, id string, on bool) error
	// RecordRun records a run of bot on the page id assigned to it.
	RecordRun(ctx context.Context, org grn.GRN, bot, id string, r Run) (Node, error)
	// TakeWakes takes up to max of the meetings' wakes whose time came,
	// each once whichever process takes it (ADR-0295). Where ready fails
	// for a wake's organization, its wakes are left for a later call.
	TakeWakes(ctx context.Context, max int, ready func(context.Context, grn.GRN) error) ([]PlannedWake, error)
	MemoryStore
}

// MemoryStore keeps each bot's own home page under the bots' memory,
// made the first time it is reached. A page it is given is the home or
// under it, and any other answers as unknown (ADR-0295).
type MemoryStore interface {
	// MemoryOf answers the identifier of the bot in whose memory the page
	// id is and the ID of its home page, both "" for a page that is in
	// none.
	MemoryOf(ctx context.Context, org grn.GRN, id string) (bot, home string, err error)
	// Home answers the ID of the bot's home page, made if it is not.
	Home(ctx context.Context, org, bot grn.GRN) (string, error)
	// Memory answers the pages under the page parent of the bot's
	// memory, the home where parent is empty, by position and without
	// their bodies.
	Memory(ctx context.Context, org, bot grn.GRN, parent string) ([]Node, error)
	// SearchMemory answers the pages of the bot's memory whose title or
	// body holds query, the latest change first.
	SearchMemory(ctx context.Context, org, bot grn.GRN, query string) ([]Node, error)
	MemoryNode(ctx context.Context, org, bot grn.GRN, id string) (Node, error)
	// Remember makes a page in the bot's memory, of which the bot is the
	// author.
	Remember(ctx context.Context, org, bot grn.GRN, d NodeDraft) (Node, error)
	ChangeMemory(ctx context.Context, org, bot grn.GRN, id string, c NodeChange) (Node, error)
	// Forget deletes a page of the bot's memory and what it holds for
	// good: the memory has no trash, which members read.
	Forget(ctx context.Context, org, bot grn.GRN, id string) error
	// ForgetMoved forgets those of moved that are as their version says
	// and hold nothing that stays, and answers the ones it kept. One that
	// is not there is neither.
	ForgetMoved(ctx context.Context, org, bot grn.GRN, moved []MovedPage) ([]string, error)
	// Remembered answers what is under the home pages of bots, each of
	// its own organization, with the bodies, the oldest first, after the
	// cursor.
	Remembered(ctx context.Context, bots []grn.GRN, after listfilter.Cursor, max int) ([]Remembered, error)
	// ForgetOf forgets a page of the memory of whichever of bots it is
	// in, or answers ErrUnknownNode.
	ForgetOf(ctx context.Context, bots []grn.GRN, id string) error
}

// MovedPage is a page of a bot's memory the bot's PC wrote, as the
// version it read.
type MovedPage struct {
	ID      string
	Version int
}

// Remembered is a page of a bot's memory with where it is in it: the
// titles above it, the top one first.
type Remembered struct {
	Bot       grn.GRN
	ID        string
	Path      []string
	Title     string
	Body      string
	Version   int
	CreatedAt time.Time
	ChangedAt time.Time
	// Outside is whether outside words are in the page (garam ADR-0481
	// decision 17), true where garam cannot tell.
	Outside bool
}

// PlannedWake is a meeting's call on someone it names, due at its
// start.
type PlannedWake struct {
	Org  grn.GRN
	Node string
	Who  string
	At   time.Time
}

// Title checks a title a member gives a page: empty is allowed.
func Title(s string) (string, error) {
	s = strings.TrimSpace(s)
	if err := cowork.CheckTitle(s); err != nil || !text(s) {
		return "", cowork.ErrTitle
	}
	return s, nil
}

// Valid checks a kind of page.
func ValidKind(k NodeKind) error {
	if !slices.Contains(cowork.PageKinds, k) {
		return ErrNodeKind
	}
	return nil
}

// BodyOf checks a body for a page of kind k: a file keeps none, a
// canvas is a canvas, and the rest are markdown.
func BodyOf(k NodeKind, body string) error {
	switch k {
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

// SheetOf is the sheet of a page whose sheet may be nil: its own, or
// the sheet of a page nobody has given one.
func (n Node) SheetOf() cowork.Sheet {
	if n.Sheet != nil {
		return *n.Sheet
	}
	return cowork.NewSheet()
}

// Defined are the properties a page under in has, own being its sheet:
// the built-in ones, what in's sheet defines and what own keeps to the
// page. A nil in is the top.
func Defined(in *Node, own *cowork.Sheet) cowork.Defined {
	var parent *cowork.Sheet
	if in != nil {
		parent = in.Sheet
	}
	return cowork.PageDefinitions(parent, own)
}

// Prepare checks a draft author wrote against the page it goes under,
// in, nil for the top, and answers it with the defaults filled: the
// parent's template as body.
func (d NodeDraft) Prepare(in *Node) (NodeDraft, error) {
	if in != nil && in.IsTemplate() {
		return NodeDraft{}, cowork.ErrTemplate
	}
	title, err := Title(d.Title)
	if err != nil {
		return NodeDraft{}, err
	}
	d.Title = title
	if err := CheckNamed(d.Properties); err != nil {
		return NodeDraft{}, err
	}
	if err := checkDeclared(d.Sheet); err != nil {
		return NodeDraft{}, err
	}
	if d.Kind == "" {
		d.Kind = NodePage
	}
	if err := ValidKind(d.Kind); err != nil {
		return NodeDraft{}, err
	}
	if d.Body == nil {
		body := ""
		if in != nil && in.Sheet != nil && d.Kind == NodePage {
			body, d.Outside = in.Sheet.Template, d.Outside || in.Sheet.Template != "" && in.Outside
		}
		d.Body = &body
	}
	if err := BodyOf(d.Kind, *d.Body); err != nil {
		return NodeDraft{}, err
	}
	props, err := checkValues(Defined(in, d.Sheet), nil, d.Properties)
	if err != nil {
		return NodeDraft{}, err
	}
	d.Properties = props
	if d.Drawer && tasked(d.Properties) {
		return NodeDraft{}, cowork.ErrFolder
	}
	if d.Sheet != nil {
		// A draft has no reserved name: only Cowork itself makes those.
		if err := cowork.CheckFolder(d.Kind, "", tasked(d.Properties), holdsFolder(in), *d.Sheet, nil); err != nil {
			return NodeDraft{}, err
		}
		if err := d.Sheet.Check(nil); err != nil {
			return NodeDraft{}, err
		}
	}
	return d, nil
}

// holdsFolder says whether a folder may stand under in, the top where
// nil (garam ADR-0439 decision 6).
func holdsFolder(in *Node) bool {
	return in == nil || cowork.HoldsFolder(in.Kind, string(in.Reserved))
}

// CheckDrawerWrite refuses a write of a drawer's sheet, which holds no
// mark for [cowork.CheckFolder] to read, over a page that is not a
// drawer and is a to-do or a schedule (garam ADR-0410).
func CheckDrawerWrite(cur Node) error {
	drawer := cur.Sheet != nil && !cur.OwnSheet
	if !drawer && tasked(cur.Properties) {
		return cowork.ErrFolder
	}
	return nil
}

// tasked says whether values make their page a to-do or a schedule.
func tasked(values Properties) bool {
	held := make(map[cowork.PropertyID]json.RawMessage, len(values))
	for id, v := range values {
		held[cowork.PropertyID(id)] = v
	}
	return cowork.Tasked(held)
}

// checkValues applies a patch of values over cur by the properties
// defs: null clears one, and anything else is checked by its kind. cur
// is not changed.
func checkValues(defs cowork.Defined, cur Properties, patch map[string]json.RawMessage) (Properties, error) {
	raws := make(map[cowork.PropertyID]json.RawMessage, len(patch))
	for k, v := range patch {
		raws[cowork.PropertyID(k)] = v
	}
	next, err := defs.Patch(cur.Values(defs), raws)
	if err != nil {
		return nil, err
	}
	out := PropertiesOf(next)
	// A value the page keeps that its definitions no longer read, the
	// property gone or of another kind, stays as it was unless the patch
	// names it: only a move or a sheet change drops it.
	for id, raw := range cur {
		if _, read := out[id]; read {
			continue
		}
		if _, patched := patch[id]; !patched {
			out[id] = raw
		}
	}
	return out, nil
}

// LegacyChange is what a deprecated node change writes: a body over
// Version, values by property ID, and a sheet made from the one the
// page has.
type LegacyChange struct {
	Body *string
	// Version is the one the client read, or 0 where it named none.
	Version int
	Patch   map[string]json.RawMessage
	Sheet   func(cur *cowork.Sheet) cowork.Sheet
	// Writable is the children the editor may write, each with the reach
	// Unfitted answered it with before they were asked about. A value the sheet
	// stops defining is erased, as a version, in those alone: any other
	// child keeps it, out of sight, since the editor cannot see that it is
	// there and was asked nothing about it. So does one whose reach is
	// another by the time the change is made.
	Writable map[string]string
	// Given is whom the page is shared with for the task Patch gives.
	Given Given
}

// CheckVersion refuses a write over version where cur has moved on:
// ErrConflict for an older one, ErrVersion for one cur never had. 0
// names none and passes.
func CheckVersion(cur Node, version int) error {
	switch {
	case version == 0 || version == cur.Version:
		return nil
	case version < 0 || version > cur.Version:
		return ErrVersion
	}
	return ErrConflict
}

// ApplyProperties answers the page cur with patch applied by editor,
// its parent in, and whether anything changed.
//
// A version above 0 is the one the write was made over, and a page that
// has moved on is ErrConflict.
func ApplyProperties(cur Node, in *Node, editor string, version int, patch map[string]json.RawMessage) (Node, error) {
	if cur.Reserved != "" || cur.TrashedAt != nil {
		return Node{}, ErrReserved
	}
	if err := CheckVersion(cur, version); err != nil {
		return Node{}, err
	}
	if err := CheckNamed(patch); err != nil {
		return Node{}, err
	}
	props, err := checkValues(Defined(in, cur.Sheet), cur.Properties, patch)
	if err != nil {
		return Node{}, err
	}
	if sameJSON(props, cur.Properties) {
		return Node{}, ErrNoChange
	}
	next := cur
	next.Properties = props
	next.Editor = editor
	next.Version = cur.Version + 1
	return next, nil
}

// ApplySheet answers the page cur with its sheet replaced over
// version, the page in the sheet's children's properties being cur's. A
// sheet that says nothing of the drawer mark keeps cur's, and one that
// newly marks the page gets the list as its first view (ADR-0388). A
// value of a property of the page's own that the sheet takes away goes
// with it, in being the page cur is under (garam ADR-0409).
func ApplySheet(cur Node, in *Node, editor string, sheet cowork.Sheet, version int) (Node, error) {
	// Marking the memory page is refused as any marking out of place is,
	// ahead of the refusal of every write to it.
	if cur.Reserved != "" && sheet.Marked() {
		return Node{}, cowork.ErrFolder
	}
	if cur.Reserved != "" || cur.TrashedAt != nil {
		return Node{}, ErrReserved
	}
	if version != cur.Version {
		return Node{}, ErrConflict
	}
	sheet = sheet.Keep(cur.Sheet)
	if err := cowork.CheckFolder(cur.Kind, string(cur.Reserved), tasked(cur.Properties), holdsFolder(in), sheet, cur.Sheet); err != nil {
		return Node{}, err
	}
	sheet = sheet.AddList(cur.Sheet)
	// No property of its own is kept one way, so a write of an empty
	// list over a page that never had one changes nothing.
	if len(sheet.Own) == 0 && cur.Sheet != nil && cur.Sheet.Own == nil {
		sheet.Own = nil
	}
	// Unmarked is kept one way, so a write that says false over a page
	// never marked changes nothing.
	if !sheet.Marked() {
		sheet.SetMark(nil)
	}
	if err := checkDeclared(&sheet); err != nil {
		return Node{}, err
	}
	if err := sheet.Check(cur.Sheet); err != nil {
		return Node{}, err
	}
	if cur.Sheet != nil && sameJSON(sheet, *cur.Sheet) {
		return Node{}, ErrNoChange
	}
	next := cur
	var parent *cowork.Sheet
	if in != nil {
		parent = in.Sheet
	}
	next.Properties = withoutRemoved(cur.Properties, parent, cur.Sheet, &sheet)
	next.Sheet = &sheet
	next.OwnSheet = cowork.MadeForOwn(cur.OwnSheet, cur.Sheet, sheet)
	next.Editor = editor
	next.Version = cur.Version + 1
	return next, nil
}

// withoutRemoved is cowork.WithoutRemoved over properties as they are
// kept.
func withoutRemoved(p Properties, parent, old, next *cowork.Sheet) Properties {
	if old == nil || len(old.Own) == 0 {
		return p
	}
	values := make(map[cowork.PropertyID]json.RawMessage, len(p))
	for id, raw := range p {
		values[cowork.PropertyID(id)] = raw
	}
	out := Properties{}
	for id, raw := range cowork.WithoutRemoved(values, parent, old, next) {
		out[string(id)] = raw
	}
	return out
}

// Fit keeps the values of v that a page under in whose sheet is own
// holds, for a page moved under another page or a page whose parent's
// sheet changed.
func Fit(in *Node, own *cowork.Sheet, v Properties) Properties {
	defs := Defined(in, own)
	return PropertiesOf(defs.Fit(v.Values(defs)))
}

// FitOver fits v to what a page under parent whose sheet is own holds,
// over cur: a value of cur's that the page does not read stays as it is,
// out of sight (Shown).
func FitOver(parent *Node, own *cowork.Sheet, v, cur Properties) Properties {
	out, read := Fit(parent, own, v), Fit(parent, own, cur)
	for id, raw := range cur {
		_, shown := read[id]
		_, put := out[id]
		if !shown && !put {
			out[id] = raw
		}
	}
	return out
}

// Shown are the values of v that a reader of the page is shown: the ones
// the sheet of the page above it or its own sheet, own, defines. A value
// kept for a page whose column an editor who may not write it took away
// is not among them.
func Shown(parent, own *cowork.Sheet, v Properties) Properties {
	return Fit(&Node{Sheet: parent}, own, v)
}

// ApplyNode answers cur with c applied by editor, and whether anything
// changed. old answers what a version of its body said, for a body
// written over an earlier version.
func ApplyNode(cur Node, editor string, c NodeChange, old func(version int) (string, error)) (Node, error) {
	if cur.Reserved != "" {
		return Node{}, ErrReserved
	}
	if cur.TrashedAt != nil {
		return Node{}, ErrTrashed
	}
	next := cur
	changed := false
	if c.Title != nil {
		title, err := Title(*c.Title)
		if err != nil {
			return Node{}, err
		}
		if title != cur.Title {
			// A title is replaced whole, so it cannot be merged: a
			// page that has moved on since the editor read it is
			// theirs to read again.
			if err := CheckVersion(cur, c.Version); err != nil {
				return Node{}, err
			}
			next.Title, changed = title, true
		}
	}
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
			if err := BodyOf(cur.Kind, merged); err != nil {
				return Node{}, err
			}
			next.Body, changed = merged, true
		}
	}
	if !changed {
		return Node{}, ErrNoChange
	}
	next.Links = Links(next.Body)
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
