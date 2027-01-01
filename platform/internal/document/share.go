package document

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// A page is shared with people and bots, an organization's page is also
// published, and a personal page, which lives on its owner's PC, is
// shared through a copy of it kept here (ADR-0299). A recipient reads a
// shared page and comments on it; editing is the sharer's to allow.
// Moving a page to another organization does not exist.

// ShareRole is what a recipient may do with a shared page.
type ShareRole string

// The roles of a recipient. A copy of a personal page is shared with
// comment or edit alone; a page of an organization takes the four of
// ADR-0363 decision 9, each holding what the one before it does.
const (
	// RoleView reads the page.
	RoleView ShareRole = "view"
	// RoleComment reads the page and comments on it, the default of a
	// copy.
	RoleComment ShareRole = "comment"
	// RoleEdit also changes its body, the default of a page.
	RoleEdit ShareRole = "edit"
	// RoleManage also shares and publishes it. A bot never holds it.
	RoleManage ShareRole = "manage"
)

// The limits of sharing.
const (
	// MaxShares is the most recipients one page has.
	MaxShares = 50
	// MaxSourceRunes is the longest node ID a PC names its page by.
	MaxSourceRunes = 100
	// PersonalLimitBytes is what a person's shared copies and their
	// comments may hold, the Free plan's limit, until the plans of a
	// personal space are set (#2888).
	PersonalLimitBytes = 100 << 20
	// SharedPages is the most pages a list of what is shared with one
	// recipient answers, the latest shared first.
	SharedPages = 500
	// tokenBytes is the randomness of a public link.
	tokenBytes = 16
)

// Sentinel errors of sharing.
var (
	ErrNotShareable = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.not_shareable",
		"only a page, a schedule or a to-do outside the trash is shared, published or exported", nil)
	ErrRecipient = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.recipient",
		"a page is shared with a person or an active bot of an organization the sharer is in, never with the sharer", nil)
	ErrShares = errorx.NewWithCode(errorx.KindResourceExhausted, "cowork.shares",
		fmt.Sprintf("a page is shared with at most %d people and bots", MaxShares), map[string]string{"max": strconv.Itoa(MaxShares)})
	ErrRole = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.role",
		"a person or a team is given view, comment, edit or manage on a page, and a bot any but manage", nil)
	// ErrNoManager is a list that leaves its own page, shared only to
	// those listed, with nobody to manage it (ADR-0363 decision 9), or a
	// move that leaves the page moved or one under it so: who manages is
	// who the lists of the page and of every such page above it all give
	// manage (ADR-0373 decision 6).
	ErrNoManager = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.no_manager",
		"a page shared only to those listed keeps a person who can manage it: list one with manage on it and on the pages above it", nil)
	// ErrManyAskers is a task under no page by a bot its organization
	// runs, while it holds chat turns of more than one person (ADR-0434).
	ErrManyAskers = errorx.NewWithCode(errorx.KindFailedPrecondition, "cowork.many_askers",
		"the bot is answering more than one person, so none is taken as who asked for this: ask again after the other answer, or say which page it goes under", nil)
	// ErrAsker is a task under no page asked for by someone who may not
	// make a page there (ADR-0434).
	ErrAsker = errorx.NewWithCode(errorx.KindPermissionDenied, "cowork.asker",
		"whoever asked for this in the chat may not make a page here", nil)
	// ErrPageOnly is an act on a page and what is under it by someone who
	// has the page alone.
	ErrPageOnly = errorx.NewWithCode(errorx.KindPermissionDenied, "cowork.page_only",
		"only this page is shared with you: you may change what it says, and not move it, delete it or put a page under it", nil)
	// ErrMoveGains is a move that would give anybody more on the page than
	// they hold, by someone who does not manage it (ADR-0373).
	ErrMoveGains = errorx.NewWithCode(errorx.KindPermissionDenied, "cowork.move_gains",
		"moving this page there would give someone more on it than they have: ask someone who manages it to move it", nil)
	// ErrUnknownShare is a share that does not exist or is not the
	// caller's: the answer is the same.
	ErrUnknownShare = errorx.NewWithCode(errorx.KindNotFound, "cowork.unknown_share", "nothing is shared with you here", nil)
	ErrReadOnly     = errorx.NewWithCode(errorx.KindPermissionDenied, "cowork.read_only",
		"you may read and comment on this page: its owner allows editing", nil)
	ErrUnknownCopy = errorx.NewWithCode(errorx.KindNotFound, "cowork.unknown_copy", "this page is not shared", nil)
	ErrCopySource  = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.copy_source",
		fmt.Sprintf("a shared page is named by its node ID on the PC, 1 to %d characters", MaxSourceRunes), nil)
	// ErrCopyVersion is a write over a version of a shared copy that is
	// not its latest: the copy keeps no history to merge it against.
	ErrCopyVersion = errorx.NewWithCode(errorx.KindAborted, "cowork.copy_version",
		"the shared page changed since you read it: read it again and write over the latest", nil)
	// ErrCopyComments is a deletion that names a revision of the copy's
	// comments that is not the latest (garam ADR-0379).
	ErrCopyComments = errorx.NewWithCode(errorx.KindAlreadyExists, "cowork.copy_comments",
		"something was said on the shared page since you read its comments: read them again", nil)
	ErrPersonalFull = errorx.NewWithCode(errorx.KindResourceExhausted, "cowork.personal_full",
		fmt.Sprintf("shared personal pages hold at most %d MiB", PersonalLimitBytes>>20),
		map[string]string{"mib": strconv.Itoa(PersonalLimitBytes >> 20)})
	ErrUnpublished = errorx.NewWithCode(errorx.KindNotFound, "cowork.unpublished", "no page is published at this link", nil)
)

// Shareable says whether a page of kind k is shared, published and
// exported: a page outside the trash and the memory.
func Shareable(k NodeKind, trashed, inMemory bool) error {
	if k != NodePage || trashed || inMemory {
		return ErrNotShareable
	}
	return nil
}

// ValidOnPage checks the role of a share of an organization's page:
// view, comment, edit or manage, edit where none is named. A bot never
// holds manage.
func (r ShareRole) ValidOnPage(bot bool) (ShareRole, error) {
	role, err := cowork.ParseRole(string(r))
	if err != nil || (bot && role == cowork.RoleManage) {
		return "", ErrRole
	}
	return ShareRole(role), nil
}

// Valid checks the role of a share of a personal page's copy; empty is
// the default.
func (r ShareRole) Valid() (ShareRole, error) {
	switch r {
	case "":
		return RoleComment, nil
	case RoleComment, RoleEdit:
		return r, nil
	}
	return "", ErrRole
}

// Recipient is a person or a bot a page may be shared with. Org is the
// slug of the organization through which the sharer reaches them.
type Recipient struct {
	ID   string
	Name string
	Bot  bool
	Org  string
}

// ShareDraft is one recipient a page is to be shared with.
type ShareDraft struct {
	Recipient string
	Role      ShareRole
	// PageOnly shares the page and nothing under it, which giving a task
	// does (garam ADR-0377). Unsaid is a draft that does not say which: a
	// client from before there were two sends a list back so.
	PageOnly bool
	Unsaid   bool
}

// Share is a page shared with one recipient.
type Share struct {
	ID        string
	Recipient string
	// Name is the recipient's nickname or the bot's name, empty where
	// neither is kept any more.
	Name string
	Bot  bool
	Role ShareRole
	// PageOnly is a share of the page and nothing under it.
	PageOnly bool
	By       string
	At       time.Time
}

// Publication is an organization's page made public: whoever holds
// Token reads it.
type Publication struct {
	Token string
	By    string
	At    time.Time
}

// Own is the access a page holds of its own, the zero value for none.
type Own struct {
	// Access is a page shared with someone or shared only to those listed.
	Access bool
	// Shared is one shared with anybody but who asked.
	Shared bool
}

// Sharing is who an organization's page is shared with, whether it is
// published, and who it may be shared with: the organization's members
// and active bots.
type Sharing struct {
	// ListedOnly is whether only those listed reach the page and the
	// pages under it.
	ListedOnly bool
	// ListedAbove is the nearest page above this one that only those
	// listed reach, empty where none is.
	ListedAbove string
	Shares      []Share
	Publication *Publication
	Recipients  []Recipient
}

// Copy is the copy of a personal page kept here while it is shared.
// Source is the page's node ID on its owner's PC.
type Copy struct {
	ID        string
	Owner     string
	Source    string
	Name      string
	Body      string
	Version   int
	Editor    string
	Size      int64
	ChangedAt time.Time
	SyncedAt  time.Time
	Shares    []Share
	Comments  []Comment
	// Said is the state of its comments.
	Said CommentsState
}

// CopyWrite is what the owner's PC sends of a shared page: its name and
// body, written over Version, the copy's version the PC last read, or 0
// where the copy is made.
type CopyWrite struct {
	Name    string
	Body    string
	Version int
}

// SharedKind is where a shared page lives.
type SharedKind string

// The kinds of shared page.
const (
	// SharedNode is an organization's page.
	SharedNode SharedKind = "node"
	// SharedCopy is a personal page's copy.
	SharedCopy SharedKind = "copy"
)

// SharedPage is a page as one of its recipients reads it. Org is the
// slug of the organization of a node; Owner is who shared it: the
// copy's owner, or who shared the node.
type SharedPage struct {
	Share string
	Kind  SharedKind
	// Node is the ID of the organization's page a node share names, and
	// empty for a copy: what the policy service is asked on.
	Node      string
	Org       string
	OrgName   string
	Owner     string
	OwnerName string
	Name      string
	Body      string
	Version   int
	Role      ShareRole
	ChangedAt time.Time
	SharedAt  time.Time
	Comments  []Comment
	// Said is the state of its comments.
	Said CommentsState
}

// PublishedPage is a published page as anyone reads it.
type PublishedPage struct {
	Org       grn.GRN
	Name      string
	Body      string
	OrgName   string
	ChangedAt time.Time
}

// ShareStore keeps who pages are shared with, what is published, the
// copies of shared personal pages and what is said about them.
type ShareStore interface {
	CommentStore

	// Sharing answers who an organization's page is shared with.
	Sharing(ctx context.Context, org grn.GRN, id string) (Sharing, error)
	// SetShares makes shares who the page is shared with, by is who
	// shares it, and listedOnly, where it is given, whether only those
	// listed reach it. A page left shared only to those listed with no
	// person to manage it is ErrNoManager; one under it that is left so is
	// not asked about, and keeps its list.
	SetShares(ctx context.Context, org grn.GRN, by, id string, shares []ShareDraft, listedOnly *bool) (Sharing, error)
	// Own answers which of the pages ids hold access of their own: the
	// ones shared with someone or shared only to those listed, and of
	// each whether anybody but caller is among those it is shared with.
	Own(ctx context.Context, org grn.GRN, caller string, ids []string) (map[string]Own, error)
	// ManagerCandidates answers at most most of the members who may
	// manage the page id, by their role in the organization or by a share
	// of the page or of one above it. Whether each does is the policy
	// service's to say.
	ManagerCandidates(ctx context.Context, org grn.GRN, id string, most int) ([]grn.GRN, error)
	// ListedAbove answers the pages shared only to those listed among the
	// page id and the pages above it, the nearest first: the restrictions
	// that reach the page. The top, the empty ID, has none.
	ListedAbove(ctx context.Context, org grn.GRN, id string) ([]string, error)
	// ListedUnder answers the pages shared only to those listed among the
	// page id and the pages under it.
	ListedUnder(ctx context.Context, org grn.GRN, id string) ([]string, error)
	// Publish publishes a page, or answers it as it was published. checked
	// is what ListedAbove answered before the caller was asked; where the
	// restrictions that reach the page are others by then, it refuses with
	// ErrSubtreeChanged.
	Publish(ctx context.Context, org grn.GRN, by, id string, checked []string) (Publication, error)
	// Unpublish takes a page off its public link.
	Unpublish(ctx context.Context, org grn.GRN, id string) error
	// Published answers the page published at token, unless it is under a
	// restriction it was not published under.
	Published(ctx context.Context, token string) (PublishedPage, error)
	// Copies answers the owner's shared copies, without bodies, and the
	// bytes they hold.
	Copies(ctx context.Context, owner string) ([]Copy, int64, error)
	// Copy answers one copy with its body, shares and comments.
	Copy(ctx context.Context, owner, source string) (Copy, error)
	// PutCopy makes the copy of the page source or brings it in step.
	PutCopy(ctx context.Context, owner, source string, w CopyWrite) (Copy, error)
	// DeleteCopy deletes a copy, which stops sharing its page. Where kept
	// is given it is the revision of the comments the owner has kept, and
	// ErrCopyComments refuses one that is not the copy's.
	DeleteCopy(ctx context.Context, owner, source string, kept *int64) error
	// SetCopyShares makes shares who the copy is shared with.
	SetCopyShares(ctx context.Context, owner, source string, shares []ShareDraft) (Copy, error)
	// Recipients answers who the owner may share a personal page with:
	// the people and active bots of the organizations the owner is in.
	Recipients(ctx context.Context, owner string) ([]Recipient, error)

	// SharedWith answers the pages shared with recipient, without
	// bodies or comments, the latest shared first.
	SharedWith(ctx context.Context, recipient string) ([]SharedPage, error)
	// SharedPage answers one page shared with recipient.
	SharedPage(ctx context.Context, recipient, share string) (SharedPage, error)
	// ChangeShared writes a shared page's body as a recipient who may
	// edit it, over version.
	ChangeShared(ctx context.Context, recipient, share, body string, version int) (SharedPage, error)
}

// Raises says whether a page that held gives to, by its own shares and
// those of the pages above it, gives anybody more once those of joins
// reach it in place of the ones above it. Every member holds everyone, so
// a share that gives a person or a team no more raises nobody; a bot
// holds it not. Recipients are compared as they are named: whoever has
// the role by a team and is given it by name counts as raised.
func Raises(held, joins []ShareDraft, everyone ShareRole) bool {
	has := make(map[string]int, len(held))
	for _, s := range held {
		has[s.Recipient] = max(has[s.Recipient], s.Role.rank())
	}
	for _, s := range joins {
		most := has[s.Recipient]
		if g, err := grn.Parse(s.Recipient); err == nil && g.ServiceType != "bot" {
			most = max(most, everyone.rank())
		}
		if s.Role.rank() > most {
			return true
		}
	}
	return false
}

// rank is the place of the role among the four, the weakest 1 and none 0.
func (r ShareRole) rank() int {
	return slices.Index(cowork.Roles, cowork.Role(r)) + 1
}

// ShareDrafts checks who a page is to be shared with: each once, at
// most MaxShares, each a GRN other than the sharer, each role a role.
// The store checks each is someone the sharer may share with.
func ShareDrafts(sharer string, in []ShareDraft) ([]ShareDraft, error) {
	out := make([]ShareDraft, 0, len(in))
	seen := map[string]bool{}
	for _, d := range in {
		if _, err := grn.Parse(d.Recipient); err != nil || d.Recipient == sharer || seen[d.Recipient] {
			return nil, ErrRecipient
		}
		role, err := d.Role.Valid()
		if err != nil {
			return nil, err
		}
		seen[d.Recipient] = true
		out = append(out, ShareDraft{Recipient: d.Recipient, Role: role})
	}
	if len(out) > MaxShares {
		return nil, ErrShares
	}
	return out, nil
}

// PageShareDrafts checks who an organization's page is to be shared
// with: each once, at most MaxShares, the sharer allowed among them,
// a role of a page's four and a bot never manage. A recipient is a
// person, a bot or a team, told by its GRN, who may hold one share of the
// page with what is under it beside one of it alone, which is never
// manage. held is who it is shared with now.
func PageShareDrafts(in []ShareDraft, held []Share) ([]ShareDraft, error) {
	out := make([]ShareDraft, 0, len(in))
	type place struct {
		recipient string
		pageOnly  bool
	}
	seen := map[place]bool{}
	for _, d := range in {
		g, err := grn.Parse(d.Recipient)
		if err != nil {
			return nil, ErrRecipient
		}
		role, err := d.Role.ValidOnPage(g.ServiceType == "bot")
		if err != nil {
			return nil, err
		}
		alone := d.PageOnly || d.Unsaid && heldAlone(d.Recipient, role, held, seen[place{d.Recipient, false}])
		if alone && role == RoleManage {
			// A page alone is managed by nobody, and one that is to be
			// shared with what is under it says so.
			return nil, ErrRole
		}
		d = ShareDraft{Recipient: d.Recipient, Role: role, PageOnly: alone}
		if seen[place{d.Recipient, d.PageOnly}] {
			return nil, ErrRecipient
		}
		seen[place{d.Recipient, d.PageOnly}] = true
		out = append(out, d)
	}
	if len(out) > MaxShares {
		return nil, ErrShares
	}
	return out, nil
}

// heldAlone says whether a draft that does not say how far it reaches is
// for the share the recipient holds of the page alone, so a client that
// knows of no such share does not widen one by sending it back. Of two
// held it is the one of its role, or the one that is left where whole,
// their other share, is in the list already.
func heldAlone(recipient string, role ShareRole, held []Share, whole bool) bool {
	var alone, all ShareRole
	for _, s := range held {
		switch {
		case s.Recipient != recipient:
		case s.PageOnly:
			alone = s.Role
		default:
			all = s.Role
		}
	}
	if alone == "" {
		return false
	}
	return all == "" || whole || role == alone && role != all
}

// Managed says whether a page shared only to those listed has someone
// to manage it: a person or a team listed with manage.
func Managed(shares []ShareDraft) bool {
	for _, d := range shares {
		if d.Role != RoleManage {
			continue
		}
		if g, err := grn.Parse(d.Recipient); err == nil && g.ServiceType != "bot" {
			return true
		}
	}
	return false
}

// CopySource checks the node ID a PC names its shared page by.
func CopySource(s string) (string, error) {
	if s == "" || utf8.RuneCountInString(s) > MaxSourceRunes || strings.ContainsAny(s, "/\\") || !text(s) ||
		strings.ContainsAny(s, "\n\r\t") {
		return "", ErrCopySource
	}
	return s, nil
}

// Valid checks what a PC sends of a shared page: a name a node takes
// and a markdown body.
func (w CopyWrite) Valid() (CopyWrite, error) {
	name, err := Title(w.Name)
	if err != nil {
		return CopyWrite{}, err
	}
	w.Name = name
	if err := Content(FormatMarkdown, w.Body); err != nil {
		return CopyWrite{}, err
	}
	if w.Version < 0 {
		return CopyWrite{}, ErrCopyVersion
	}
	return w, nil
}

// NewToken draws the token of a public link.
func NewToken() (string, error) {
	b := make([]byte, tokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", errorx.Wrap(err, "draw a public link", errorx.KindInternal)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// ErrOutsideList is a share of a page under one shared only to those
// listed with recipients that are not on that list, by name or through a
// team: a page under a
// restricted one is shared only to the principals of its list
// (ADR-0356 decision 9). It names the recipients that are not.
func ErrOutsideList(recipients []string) error {
	return errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.outside_list",
		"a page under one shared only to those listed is shared only to those on that list",
		map[string]string{"recipients": strings.Join(recipients, ",")})
}
