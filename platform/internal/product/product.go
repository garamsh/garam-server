// Package product owns an organization's products: a product with its
// manager, the processes that chain and branch after one another, and
// the items that move along them and split into sub-items (ADR-0266).
//
// The model and its words are the desktop hub's (ADR-0219 decisions 14
// and 15, ADR-0234), so the hub and garam.sh agree on what a product,
// a process and an item are. What differs is who is asked: here the
// organization's roles decide who may change what, where the hub asks
// its own participants.
package product

import (
	"context"
	"encoding/base64"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Limits, the desktop hub's.
const (
	// MaxNameRunes is the longest name of a product or a process, and
	// the longest title of an item or a promotion, in characters.
	MaxNameRunes = 200
	// MaxSummaryRunes is the longest short intro, in characters.
	MaxSummaryRunes = 300
	// MaxContentBytes is the longest item content and the longest
	// introduction.
	MaxContentBytes = 128 << 10
	// MaxImageBytes is the largest cover image, as decoded.
	MaxImageBytes = 512 << 10
	// MaxListed bounds one listing of products, items or orders.
	MaxListed = 1000
)

// Sentinel errors. The codes are the desktop hub's where the hub has
// the same refusal.
var (
	ErrNotFound        = errorx.NewWithCode(errorx.KindNotFound, "product.not_found", "product not found", nil)
	ErrProcessNotFound = errorx.NewWithCode(errorx.KindNotFound, "product.process_not_found", "process not found", nil)
	ErrItemNotFound    = errorx.NewWithCode(errorx.KindNotFound, "product.item_not_found", "item not found", nil)
	ErrName            = errorx.NewWithCode(errorx.KindInvalidArgument, "product.name", "a name is not empty and at most 200 characters", nil)
	ErrTitle           = errorx.NewWithCode(errorx.KindInvalidArgument, "product.title", "a title is not empty and at most 200 characters", nil)
	ErrTooLarge        = errorx.NewWithCode(errorx.KindInvalidArgument, "product.too_large", "the content is over 128 KiB", nil)
	ErrEncoding        = errorx.NewWithCode(errorx.KindInvalidArgument, "product.encoding", "text is UTF-8 without control characters", nil)
	ErrManager         = errorx.NewWithCode(errorx.KindInvalidArgument, "product.manager", "a product needs a manager: a member, a group or a bot of the organization", nil)
	ErrOwner           = errorx.NewWithCode(errorx.KindInvalidArgument, "product.owner", "a process needs an owner: a member, a group or a bot of the organization", nil)
	ErrNext            = errorx.NewWithCode(errorx.KindInvalidArgument, "product.next", "a next process is another process of the same product", nil)
	ErrNotNext         = errorx.NewWithCode(errorx.KindInvalidArgument, "product.not_next", "an item is handed on to a process the one it is in names as next", nil)
	ErrNotFinal        = errorx.NewWithCode(errorx.KindFailedPrecondition, "product.not_final", "an item is finished at a process that has no next one", nil)
	ErrDone            = errorx.NewWithCode(errorx.KindFailedPrecondition, "product.done", "the item is done and is not changed again", nil)
	ErrWaiting         = errorx.NewWithCode(errorx.KindFailedPrecondition, "product.waiting", "the item waits until its sub-items are done", nil)
	ErrMoved           = errorx.NewWithCode(errorx.KindAborted, "product.moved", "the item moved meanwhile; read it again", nil)
	ErrInUse           = errorx.NewWithCode(errorx.KindFailedPrecondition, "product.in_use", "a process that holds an item or that another names as next is not removed", nil)
	ErrPromotion       = errorx.NewWithCode(errorx.KindInvalidArgument, "product.promotion", "a promotion's title is at most 200 characters, its short intro 300 and its introduction 128 KiB", nil)
	ErrImage           = errorx.NewWithCode(errorx.KindInvalidArgument, "product.image", "a cover image is a PNG, JPEG, WebP or GIF data: URL of at most 512 KiB", nil)
	ErrNotPublishable  = errorx.NewWithCode(errorx.KindFailedPrecondition, "product.not_publishable", "only a product with a promotion and a process is published", nil)
	ErrKind            = errorx.NewWithCode(errorx.KindInvalidArgument, "product.kind", "a product's kind is code, docs, design, ops or other", nil)
	ErrDuration        = errorx.NewWithCode(errorx.KindInvalidArgument, "product.duration", "a duration is 0, for none stated, to 8760 hours", nil)
	ErrPublished       = errorx.NewWithCode(errorx.KindFailedPrecondition, "product.published", "a published product keeps at least one process", nil)
)

// State is where an item stands.
type State string

// The states of an item.
const (
	// StateOpen is an item at its process, its owner's to act on.
	StateOpen State = "open"
	// StateWaiting is an item waiting on its sub-items.
	StateWaiting State = "waiting"
	// StateDone is an item finished at a final process.
	StateDone State = "done"
)

// Kinds a product is filed under in the Store; the filter reads them.
const (
	KindCode   = "code"
	KindDocs   = "docs"
	KindDesign = "design"
	KindOps    = "ops"
	KindOther  = "other"
)

// MaxDurationHours is the longest duration a product states, a year.
const MaxDurationHours = 8760

// Kinds lists the kinds, in the order the Store's filter offers them.
func Kinds() []string {
	return []string{KindCode, KindDocs, KindDesign, KindOps, KindOther}
}

// ValidKind answers whether k is one of Kinds.
func ValidKind(k string) bool {
	return slices.Contains(Kinds(), k)
}

// Promotion is what the Store shows of a product, written by its
// manager. Each text is empty until it is written. Image holds the
// bytes of the cover, of the type ImageType, or none.
type Promotion struct {
	Title        string
	Summary      string
	Introduction string
	ImageType    string
	Image        []byte
	// Kind is what the Store files the product under, KindOther until
	// its manager says; DurationHours is how long it usually takes, 0
	// where none is stated.
	Kind          string
	DurationHours int
	// HasImage says a cover is kept; a read of a list leaves its bytes
	// to Image.
	HasImage bool
}

// Product is a product of an organization, which it never leaves.
type Product struct {
	ID           string
	Organization grn.GRN
	Name         string
	// Manager is the GRN of a member, a group or a bot of the
	// organization.
	Manager   string
	Promotion Promotion
	// Published says whether the Store shows the product to those who
	// order. Only a product with a promotion and a process is
	// published.
	Published bool
	CreatedAt time.Time
	// Processes is how many processes it has, and Open how many of its
	// items are not done, for a list to show without reading the board.
	Processes int
	Open      int
}

// Process is a step of a product. Next are the processes after it:
// none makes it final, one a chain, several a branch.
type Process struct {
	ID      string
	Product string
	Name    string
	Owner   string
	Next    []string
}

// Item is in one process of its product. A sub-item has its parent, the
// item it was split from.
type Item struct {
	ID        string
	Product   string
	Process   string
	Parent    string
	Title     string
	Content   string
	State     State
	SubItems  []string
	ChangedAt time.Time
}

// Move is an item going from a process to the next ones, or, with no
// From, being created in its first.
type Move struct {
	ID   string
	Item string
	From string
	To   []string
	By   string
	At   time.Time
}

// Board is a product as the work shows it: the processes in the order
// they were made, and the items in them, oldest first.
type Board struct {
	Product   Product
	Processes []Process
	Items     []Item
}

// Draft is what an administrator gives of a product.
type Draft struct {
	Name    string
	Manager string
}

// ProcessDraft is what an administrator gives of a process.
type ProcessDraft struct {
	Name  string
	Owner string
	Next  []string
}

// ItemDraft is what a member gives of an item.
type ItemDraft struct {
	Process string
	Title   string
	Content string
}

// Change is what one hand-on or finish writes: the items as they are
// after it, and the moves it made.
type Change struct {
	Items []Item
	Moves []Move
}

// Store keeps the products. Every method takes the organization the
// caller acts in, and a product, process or item of another is none.
type Store interface {
	Create(ctx context.Context, org grn.GRN, d Draft) (Product, error)
	List(ctx context.Context, org grn.GRN) ([]Product, error)
	Get(ctx context.Context, org grn.GRN, id string) (Product, error)
	Change(ctx context.Context, org grn.GRN, id string, d Draft) (Product, error)
	// Promote writes the promotion; a product whose promotion no longer
	// holds a title and short intro is unpublished with it.
	Promote(ctx context.Context, org grn.GRN, id string, p Promotion) (Product, error)
	// Publish shows or hides the product in the Store.
	Publish(ctx context.Context, org grn.GRN, id string, published bool) (Product, error)
	// Remove deletes the product with its processes and items.
	Remove(ctx context.Context, org grn.GRN, id string) error
	// Image answers the cover's type and bytes, ErrNotFound for none.
	Image(ctx context.Context, org grn.GRN, id string) (string, []byte, error)

	// Resolves answers whether who is a member, a group or a bot of the
	// organization.
	Resolves(ctx context.Context, org grn.GRN, who string) (bool, error)
	// Acts answers whether who is party, or a member of the group party.
	Acts(ctx context.Context, who, party string, org grn.GRN) (bool, error)
	// ProcessParties and ItemParties answer the manager of the product
	// and the owner of the process, which the item is in for an item.
	ProcessParties(ctx context.Context, org grn.GRN, process string) (manager, owner string, err error)
	ItemParties(ctx context.Context, org grn.GRN, item string) (manager, owner string, err error)

	Board(ctx context.Context, org grn.GRN, id string) (Board, error)
	AddProcess(ctx context.Context, org grn.GRN, productID string, d ProcessDraft) (Process, error)
	ChangeProcess(ctx context.Context, org grn.GRN, id string, d ProcessDraft) (Process, error)
	RemoveProcess(ctx context.Context, org grn.GRN, id string) error
	AddItem(ctx context.Context, org grn.GRN, by string, d ItemDraft) (Item, error)
	ChangeItem(ctx context.Context, org grn.GRN, id, title, content string) (Item, error)
	// HandOn moves the item from the process it is in to the next ones
	// named, or splits it into a sub-item in each of several.
	HandOn(ctx context.Context, org grn.GRN, by, id string, next []string) (Item, error)
	// Finish makes the item done at a final process, and opens its
	// parent again when it is the last sub-item done.
	Finish(ctx context.Context, org grn.GRN, by, id string) (Item, error)
}

// Name answers s trimmed as a name, or ErrName.
func Name(s string) (string, error) {
	return text(s, ErrName)
}

// Title answers s trimmed as an item's title, or ErrTitle.
func Title(s string) (string, error) {
	return text(s, ErrTitle)
}

func text(s string, bad error) (string, error) {
	if !clean(s) {
		return "", ErrEncoding
	}
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n == 0 || n > MaxNameRunes {
		return "", bad
	}
	return s, nil
}

// Content answers s as an item's content, or why it cannot be kept.
func Content(s string) (string, error) {
	if !clean(s) {
		return "", ErrEncoding
	}
	if len(s) > MaxContentBytes {
		return "", ErrTooLarge
	}
	return s, nil
}

// clean says whether s is UTF-8 with no control character but the line
// break and the tab.
func clean(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool {
		return r < 0x20 && r != '\n' && r != '\t' && r != '\r' || r == 0x7f
	})
}

// Once answers ids without repeats, in their order, and non-nil.
func Once(ids []string) []string {
	kept := []string{}
	for _, id := range ids {
		if !slices.Contains(kept, id) {
			kept = append(kept, id)
		}
	}
	return kept
}

// imageTypes are the cover images kept, each with what its bytes start
// with. SVG is none: it carries script.
var imageTypes = map[string][][]byte{
	"image/png":  {[]byte("\x89PNG\r\n\x1a\n")},
	"image/jpeg": {{0xff, 0xd8, 0xff}},
	"image/gif":  {[]byte("GIF87a"), []byte("GIF89a")},
	"image/webp": {[]byte("RIFF")},
}

// Valid answers p trimmed, or why it cannot be kept.
func (p Promotion) Valid() (Promotion, error) {
	if !clean(p.Title) || !clean(p.Summary) || !clean(p.Introduction) {
		return Promotion{}, ErrEncoding
	}
	p.Title = strings.TrimSpace(p.Title)
	p.Summary = strings.TrimSpace(p.Summary)
	p.Introduction = strings.TrimSpace(p.Introduction)
	if p.Kind == "" {
		p.Kind = KindOther
	}
	if !ValidKind(p.Kind) {
		return Promotion{}, ErrKind
	}
	if p.DurationHours < 0 || p.DurationHours > MaxDurationHours {
		return Promotion{}, ErrDuration
	}
	if utf8.RuneCountInString(p.Title) > MaxNameRunes ||
		utf8.RuneCountInString(p.Summary) > MaxSummaryRunes ||
		len(p.Introduction) > MaxContentBytes {
		return Promotion{}, ErrPromotion
	}
	if len(p.Image) == 0 && p.ImageType == "" {
		return p, nil
	}
	if !hasMagic(p.ImageType, p.Image) {
		return Promotion{}, ErrImage
	}
	return p, nil
}

// ImageFromDataURL answers the type and bytes of a base64 data: URL of
// a cover image, or ErrImage. An empty url is no image.
func ImageFromDataURL(url string) (string, []byte, error) {
	if url == "" {
		return "", nil, nil
	}
	rest, ok := strings.CutPrefix(url, "data:")
	if !ok {
		return "", nil, ErrImage
	}
	head, body, ok := strings.Cut(rest, ",")
	if !ok {
		return "", nil, ErrImage
	}
	kind, ok := strings.CutSuffix(head, ";base64")
	if !ok {
		return "", nil, ErrImage
	}
	if _, ok := imageTypes[kind]; !ok || base64.StdEncoding.DecodedLen(len(body)) > MaxImageBytes+2 {
		return "", nil, ErrImage
	}
	data, err := base64.StdEncoding.DecodeString(body)
	if err != nil || len(data) == 0 || len(data) > MaxImageBytes || !hasMagic(kind, data) {
		return "", nil, ErrImage
	}
	return kind, data, nil
}

func hasMagic(kind string, data []byte) bool {
	magics, ok := imageTypes[kind]
	if !ok || len(data) == 0 || len(data) > MaxImageBytes {
		return false
	}
	for _, magic := range magics {
		if slices.Equal(data[:min(len(data), len(magic))], magic) {
			return kind != "image/webp" || (len(data) >= 12 && string(data[8:12]) == "WEBP")
		}
	}
	return false
}

// Publishable says whether a product with this promotion and this many
// processes is shown in the Store.
func Publishable(p Promotion, processes int) bool {
	return p.Title != "" && p.Summary != "" && processes > 0
}
