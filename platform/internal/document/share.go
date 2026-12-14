package document

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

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

// The roles of a recipient.
const (
	// RoleComment reads the page and comments on it, the default.
	RoleComment ShareRole = "comment"
	// RoleEdit also changes its body.
	RoleEdit ShareRole = "edit"
)

// The limits of sharing.
const (
	// MaxShares is the most recipients one page has.
	MaxShares = 50
	// MaxCommentBytes is the longest comment.
	MaxCommentBytes = 8 << 10
	// PageComments is how many of a page's latest comments a read of it
	// answers, oldest first.
	PageComments = 200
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
	ErrRole    = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.role", "a recipient may comment or edit", nil)
	ErrComment = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.comment",
		fmt.Sprintf("a comment is 1 byte to %d KiB of text", MaxCommentBytes>>10), map[string]string{"kib": strconv.Itoa(MaxCommentBytes >> 10)})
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
	ErrPersonalFull = errorx.NewWithCode(errorx.KindResourceExhausted, "cowork.personal_full",
		fmt.Sprintf("shared personal pages hold at most %d MiB", PersonalLimitBytes>>20),
		map[string]string{"mib": strconv.Itoa(PersonalLimitBytes >> 20)})
	ErrUnpublished = errorx.NewWithCode(errorx.KindNotFound, "cowork.unpublished", "no page is published at this link", nil)
)

// Shareable says whether a node of type t, at path p, is shared,
// published and exported: a markdown page outside the trash and the
// memory.
func Shareable(t NodeType, p string) error {
	switch t {
	case NodePage, NodeSchedule, NodeTodo:
	default:
		return ErrNotShareable
	}
	if InTrash(p) || InMemory(p) {
		return ErrNotShareable
	}
	return nil
}

// Valid checks a role; empty is the default.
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
	By   string
	At   time.Time
}

// Publication is an organization's page made public: whoever holds
// Token reads it.
type Publication struct {
	Token string
	By    string
	At    time.Time
}

// Sharing is who an organization's page is shared with, whether it is
// published, and who it may be shared with: the organization's members
// and active bots.
type Sharing struct {
	Shares      []Share
	Publication *Publication
	Recipients  []Recipient
}

// Comment is one thing said about a shared page.
type Comment struct {
	ID     string
	Author string
	// Name is the author's nickname or the bot's name.
	Name string
	Bot  bool
	Body string
	At   time.Time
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
	Share     string
	Kind      SharedKind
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
}

// PublishedPage is a published page as anyone reads it.
type PublishedPage struct {
	Name      string
	Body      string
	OrgName   string
	ChangedAt time.Time
}

// ShareStore keeps who pages are shared with, what is published, the
// copies of shared personal pages and what is said about them.
type ShareStore interface {
	// Sharing answers who an organization's page is shared with.
	Sharing(ctx context.Context, org grn.GRN, id string) (Sharing, error)
	// SetShares makes shares who the page is shared with, by is who
	// shares it.
	SetShares(ctx context.Context, org grn.GRN, by, id string, shares []ShareDraft) (Sharing, error)
	// Publish publishes a page, or answers it as it was published.
	Publish(ctx context.Context, org grn.GRN, by, id string) (Publication, error)
	// Unpublish takes a page off its public link.
	Unpublish(ctx context.Context, org grn.GRN, id string) error
	// Published answers the page published at token.
	Published(ctx context.Context, token string) (PublishedPage, error)
	// NodeComments answers the latest comments on an organization's page.
	NodeComments(ctx context.Context, org grn.GRN, id string) ([]Comment, error)
	// CommentNode says something about an organization's page.
	CommentNode(ctx context.Context, org grn.GRN, author, id, body string) (Comment, error)

	// Copies answers the owner's shared copies, without bodies, and the
	// bytes they hold.
	Copies(ctx context.Context, owner string) ([]Copy, int64, error)
	// Copy answers one copy with its body, shares and comments.
	Copy(ctx context.Context, owner, source string) (Copy, error)
	// PutCopy makes the copy of the page source or brings it in step.
	PutCopy(ctx context.Context, owner, source string, w CopyWrite) (Copy, error)
	// DeleteCopy deletes a copy, which stops sharing its page.
	DeleteCopy(ctx context.Context, owner, source string) error
	// SetCopyShares makes shares who the copy is shared with.
	SetCopyShares(ctx context.Context, owner, source string, shares []ShareDraft) (Copy, error)
	// CommentCopy says something about a copy as its owner.
	CommentCopy(ctx context.Context, owner, source, body string) (Comment, error)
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
	// CommentShared says something about a shared page as its recipient.
	CommentShared(ctx context.Context, recipient, share, body string) (Comment, error)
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

// CommentBody checks a comment.
func CommentBody(s string) (string, error) {
	if strings.TrimSpace(s) == "" || len(s) > MaxCommentBytes || !text(s) {
		return "", ErrComment
	}
	return s, nil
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
	name, err := NodeName(w.Name)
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
