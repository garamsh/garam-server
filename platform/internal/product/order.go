package product

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// MaxMessageRunes is the longest line of an order's conversation.
const MaxMessageRunes = 10000

// What the sealed words of an order, and of the item that carries one, are
// bound to, which the store that writes them and the resealing name.
const (
	ColumnRequest = "store_orders.request"
	ColumnResult  = "store_orders.result"
	ColumnMessage = "store_order_messages.body"
	ColumnContent = "product_items.content"
)

// Refusals of the Store and its orders (ADR-0267).
var (
	ErrOrderNotFound = errorx.NewWithCode(errorx.KindNotFound, "order.not_found", "order not found", nil)
	ErrOrderClosed   = errorx.NewWithCode(errorx.KindFailedPrecondition, "order.closed", "the order is withdrawn", nil)
	ErrOrderOpen     = errorx.NewWithCode(errorx.KindFailedPrecondition, "order.open", "changes are asked for once a result is delivered", nil)
	ErrOrderDone     = errorx.NewWithCode(errorx.KindFailedPrecondition, "order.delivered", "a delivered order is not withdrawn; ask for changes instead", nil)
	ErrOrderFor      = errorx.NewWithCode(errorx.KindInvalidArgument, "order.for", "an order is placed for yourself, for an organization you are a member of with the right to order, or for a bot of yours", nil)
	ErrOrderMessage  = errorx.NewWithCode(errorx.KindInvalidArgument, "order.message", "a message is not empty and at most 10000 characters", nil)
	ErrOrdererGone   = errorx.NewWithCode(errorx.KindFailedPrecondition, "order.orderer_gone", "who places this order is deleted", nil)
	ErrMakerDeleted  = errorx.NewWithCode(errorx.KindFailedPrecondition, "order.maker_deleted", "the organization that took this order was deleted", nil)
	ErrOrderGone     = errorx.NewWithCode(errorx.KindFailedPrecondition, "order.gone", "the maker no longer keeps the work of this order", nil)
	ErrFileName      = errorx.NewWithCode(errorx.KindInvalidArgument, "order.file_name", "a file has a name of 1 to 200 characters, without a path or control characters", nil)
	ErrFileSize      = errorx.NewWithCode(errorx.KindInvalidArgument, "order.file_size", "a file is at most 8 MiB", nil)
	ErrFileEmpty     = errorx.NewWithCode(errorx.KindInvalidArgument, "order.file_empty", "a file is not empty", nil)
	ErrFileType      = errorx.NewWithCode(errorx.KindInvalidArgument, "order.file_type", "a file is a document, a sheet, a slide deck, text, data, an image or an archive: its name ends in a known extension", nil)
	ErrFileCount     = errorx.NewWithCode(errorx.KindInvalidArgument, "order.file_count", "an order carries at most 10 attached documents and 20 result files", nil)
	ErrFileNotFound  = errorx.NewWithCode(errorx.KindNotFound, "order.file_not_found", "file not found", nil)
	ErrFileKept      = errorx.NewWithCode(errorx.KindFailedPrecondition, "order.file_kept", "an attached document is the orderer's record and is not removed; a result file is", nil)
	ErrReceiveLimit  = errorx.NewWithCode(errorx.KindResourceExhausted, "order.receive_limit", "the maker takes no more orders this month; try again next month or ask the maker", nil)
	ErrPlaceLimit    = errorx.NewWithCode(errorx.KindResourceExhausted, "order.place_limit", "the maker takes no more orders from one person today; try again later", nil)
	ErrBotTimeLimit  = errorx.NewWithCode(errorx.KindResourceExhausted, "order.bot_time_limit", "the maker's bots have spent the hours it allows on orders this month; try again next month or ask the maker", nil)
	ErrLimitValue    = errorx.NewWithCode(errorx.KindInvalidArgument, "order.limit_value", "a limit is a whole number from 1 to 1000000, or none", nil)
	ErrNoProcess     = errorx.NewWithCode(errorx.KindFailedPrecondition, "order.no_process", "the product has no process to take an order", nil)
)

// MaxLimit is the largest limit an organization sets; a limit above it
// is none in all but name.
const MaxLimit = 1000000

// Limits are the limits an organization sets on the orders its products
// receive. The platform sets none: a nil limit is no limit, and every
// organization starts with both nil (ADR-0284).
type Limits struct {
	// PerMonth is how many orders its products receive in a calendar
	// month (UTC), withdrawn ones included.
	PerMonth *int
	// PerPersonPerDay is how many orders one person places against its
	// products in 24 hours.
	PerPersonPerDay *int
	// BotHoursPerMonth is how many hours its bots spend on the orders
	// in a calendar month (UTC): the time an order's item spends at a
	// process one of its bots owns.
	BotHoursPerMonth *int
}

// Valid answers ErrLimitValue for a limit that is set and not from 1 to
// MaxLimit.
func (l Limits) Valid() error {
	for _, v := range []*int{l.PerMonth, l.PerPersonPerDay, l.BotHoursPerMonth} {
		if v != nil && (*v < 1 || *v > MaxLimit) {
			return ErrLimitValue
		}
	}
	return nil
}

// Usage is what an organization's products received in the current
// period against the limits it set.
type Usage struct {
	Limits Limits
	// Since and Until bound the period: the calendar month, UTC.
	Since, Until time.Time
	// BotMinutes is the time the maker's bots spent on orders in the
	// period, in whole minutes.
	BotMinutes int
	// Received counts the orders placed in the period.
	Received int
}

// Admit answers whether an order may be placed: nil, or the limit it is
// refused at. placed is how many orders its orderer placed against the
// maker in the last 24 hours and received how many the maker's products
// received this month, and botMinutes how long its bots have spent on
// orders this month. An unset limit refuses nothing.
func Admit(l Limits, placed, received, botMinutes int) error {
	if l.PerPersonPerDay != nil && placed >= *l.PerPersonPerDay {
		return ErrPlaceLimit
	}
	if l.PerMonth != nil && received >= *l.PerMonth {
		return ErrReceiveLimit
	}
	if l.BotHoursPerMonth != nil && botMinutes >= *l.BotHoursPerMonth*60 {
		return ErrBotTimeLimit
	}
	return nil
}

// Period answers the calendar month of at, in UTC.
func Period(at time.Time) (since, until time.Time) {
	at = at.UTC()
	since = time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, time.UTC)
	return since, since.AddDate(0, 1, 0)
}

// Limits of the files an order carries.
const (
	// MaxFileBytes is the largest file, attached or a result.
	MaxFileBytes = 8 << 20
	// MaxAttachments is how many documents an order is placed with.
	MaxAttachments = 10
	// MaxResultFiles is how many result files an order holds.
	MaxResultFiles = 20
	// MaxFileNameRunes is the longest name of a file.
	MaxFileNameRunes = 200
	// StagedTTL is how long an uploaded file waits for the order that
	// will carry it.
	StagedTTL = time.Hour
)

// Turn says whose move an order waits for.
type Turn string

// The turns of an order. A delivered or withdrawn order waits for
// nobody, and neither does one whose maker was deleted.
const (
	TurnOrderer Turn = "orderer"
	TurnMaker   Turn = "maker"
	TurnNone    Turn = "none"
)

// FileRole says what a file is to its order.
type FileRole string

// The roles of a file.
const (
	// Attachment is a document the orderer placed the order with.
	Attachment FileRole = "attachment"
	// Result is a file the maker handed over.
	Result FileRole = "result"
)

// File is a file an order carries, without its bytes.
type File struct {
	ID        string
	Role      FileRole
	Name      string
	MediaType string
	Size      int
	CreatedAt time.Time
}

// Upload is a file as it arrives: a name and its bytes. Its type is
// the one its name's extension stands for, and is set by Valid.
type Upload struct {
	Name      string
	MediaType string
	Data      []byte
}

// mediaTypes are the files an order carries, by the extension of their
// names: documents, sheets and slide decks, text and data, images, and
// archives. A file with any other extension, or with none, is refused.
// Whatever it is, it is served as opaque bytes (ADR-0275 decision 4).
var mediaTypes = map[string]string{
	".pdf": "application/pdf", ".rtf": "application/rtf",
	".doc": "application/msword", ".xls": "application/vnd.ms-excel", ".ppt": "application/vnd.ms-powerpoint",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".odt":  "application/vnd.oasis.opendocument.text", ".ods": "application/vnd.oasis.opendocument.spreadsheet",
	".odp": "application/vnd.oasis.opendocument.presentation",
	".txt": "text/plain", ".md": "text/markdown", ".csv": "text/csv", ".tsv": "text/tab-separated-values",
	".json": "application/json", ".yaml": "application/yaml", ".yml": "application/yaml", ".xml": "application/xml",
	".diff": "text/x-diff", ".patch": "text/x-diff", ".log": "text/plain",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".svg": "image/svg+xml", ".zip": "application/zip", ".tar": "application/x-tar", ".gz": "application/gzip",
	".tgz": "application/gzip",
}

// MediaTypeOf answers the type a file's name stands for, by its
// extension, and whether the Store takes such a file.
func MediaTypeOf(name string) (string, bool) {
	dot := strings.LastIndexByte(name, '.')
	if dot < 0 {
		return "", false
	}
	media, ok := mediaTypes[strings.ToLower(name[dot:])]
	return media, ok
}

// Valid answers u with its name cleaned and its type set, or why it is
// not kept.
func (u Upload) Valid() (Upload, error) {
	name := strings.TrimSpace(u.Name)
	if !clean(name) || name == "" || strings.ContainsAny(name, `/\`) ||
		utf8.RuneCountInString(name) > MaxFileNameRunes {
		return Upload{}, ErrFileName
	}
	if len(u.Data) == 0 {
		return Upload{}, ErrFileEmpty
	}
	if len(u.Data) > MaxFileBytes {
		return Upload{}, ErrFileSize
	}
	media, ok := MediaTypeOf(name)
	if !ok {
		return Upload{}, ErrFileType
	}
	return Upload{Name: name, MediaType: media, Data: u.Data}, nil
}

// OrderState is where an order stands: with the maker, delivered, or
// withdrawn by the one who placed it (ADR-0236).
type OrderState string

// The states of an order.
const (
	OrderOpen      OrderState = "open"
	OrderDelivered OrderState = "delivered"
	OrderWithdrawn OrderState = "withdrawn"
)

// ForKind names in whose name an order is placed.
type ForKind string

// The names an order is placed in.
const (
	ForMe           ForKind = "me"
	ForOrganization ForKind = "organization"
	ForBot          ForKind = "bot"
)

// Order is one request to a published product's maker.
type Order struct {
	ID string
	// Product is the product ordered, empty once its maker removed it;
	// ProductName is what it was called when it was ordered.
	Product     string
	ProductName string
	// Maker is the organization that makes the product; the order
	// records it, so that a count on its plan can read it.
	Maker grn.GRN
	// MakerDeleted says that organization was deleted. Its identifier may
	// name another since, so Maker then decides nothing.
	MakerDeleted bool

	PlacedBy string
	ForKind  ForKind
	For      string
	Title    string
	Request  string
	State    OrderState
	// Turn is whose move the order waits for.
	Turn        Turn
	Result      string
	PlacedAt    time.Time
	DeliveredAt time.Time
}

// OrderDraft is what a person says when they order. Subject names the
// organization or the bot an order is placed for; it is empty for the
// person themself.
type OrderDraft struct {
	Title   string
	Request string
	For     ForKind
	Subject string
	// Files are the ids of files the orderer uploaded to attach.
	Files []string
}

// Step is one place an order's item has been: the name of a process
// and when the item reached it.
type Step struct {
	Process string
	At      time.Time
}

// Side is who wrote a line of an order's conversation.
type Side string

// The two sides of a conversation.
const (
	Orderer Side = "orderer"
	Maker   Side = "maker"
)

// MessageKind tells a line of the conversation from the orderer's ask
// for changes.
type MessageKind string

// The kinds of a line.
const (
	KindMessage MessageKind = "message"
	KindChange  MessageKind = "change"
)

// Message is one line of an order's conversation.
type Message struct {
	ID     string
	Author string
	Side   Side
	Kind   MessageKind
	Body   string
	At     time.Time
}

// Link is one process of a product's chain and the processes after it.
type Link struct {
	ID   string
	Name string
	Next []string
}

// MakerCounts is what the Store says of the organization that makes a
// product: its published products, its people and its registered bots.
type MakerCounts struct {
	Products int
	People   int
	Bots     int
}

// Offer is a published product as the Store shows it: the product and
// the organization that makes it. Chain and Maker are read for one
// product and left empty in a listing.
type Offer struct {
	Product
	OrganizationName string
	// Chain is how the product is made, its processes in the order
	// they were added with the processes each names as next.
	Chain []Link
	Maker MakerCounts
}

// Market is the Store: what is published, and the orders placed
// against it. It does not decide who may do what; the handlers do,
// with the organization's roles.
type Market interface {
	// Catalogue lists the published products whose promotion holds
	// query, newest first.
	// A kind that is not empty keeps the products of that kind.
	Catalogue(ctx context.Context, query, kind string, limit int) ([]Offer, error)
	// Offered answers one published product, ErrNotFound otherwise.
	Offered(ctx context.Context, id string) (Offer, error)
	// OfferedImage answers the cover of a published product.
	OfferedImage(ctx context.Context, id string) (string, []byte, error)

	// OwnsBot answers whether bot is an active registered bot of user.
	OwnsBot(ctx context.Context, user, bot string) (bool, error)
	// Upload keeps a file the orderer will attach to an order they
	// place; it waits as theirs.
	Upload(ctx context.Context, by string, u Upload) (File, error)
	// Place records the order and the item that carries it at the
	// product's first process, in one step.
	Place(ctx context.Context, product string, by string, d OrderDraft, forGRN string) (Order, error)
	// Usage answers what the organization's products received this
	// month against the limits it set.
	Usage(ctx context.Context, org grn.GRN) (Usage, error)
	// OrdersOfOthers counts the orders the organization received that
	// neither it nor a bot of it placed: those that outlive it.
	OrdersOfOthers(ctx context.Context, org grn.GRN) (int, error)
	// SetLimits replaces the organization's limits.
	SetLimits(ctx context.Context, org grn.GRN, l Limits) error
	// Placed lists the orders by placed by, newest first.
	Placed(ctx context.Context, by string) ([]Order, error)
	// Received lists the orders of the organization's products, of one
	// product where product is not empty.
	Received(ctx context.Context, org grn.GRN, product string) ([]Order, error)
	// Order answers one order; the handler checks who may read it.
	Order(ctx context.Context, id string) (Order, error)
	Steps(ctx context.Context, id string) ([]Step, error)
	Messages(ctx context.Context, id string) ([]Message, error)
	// Files lists the files an order carries.
	Files(ctx context.Context, id string) ([]File, error)
	// File answers one file of the order, with its bytes.
	File(ctx context.Context, id, file string) (File, []byte, error)
	// AddResult keeps a result file on an order that is not withdrawn.
	AddResult(ctx context.Context, id string, u Upload) (File, error)
	// RemoveResult removes a result file of the order.
	RemoveResult(ctx context.Context, id, file string) error
	// Say adds a line to the conversation.
	Say(ctx context.Context, id string, m Message) (Message, error)
	// AskChanges reopens a delivered order's item and records the ask.
	AskChanges(ctx context.Context, id, by, body string) (Order, error)
	// Withdraw closes an open order.
	Withdraw(ctx context.Context, id string) (Order, error)
}

// Query answers q trimmed, or ErrEncoding.
func Query(q string) (string, error) {
	if !clean(q) {
		return "", ErrEncoding
	}
	return strings.TrimSpace(q), nil
}

// Body answers s trimmed as a line of a conversation, or ErrOrderMessage.
func Body(s string) (string, error) {
	if !clean(s) {
		return "", ErrEncoding
	}
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n == 0 || n > MaxMessageRunes {
		return "", ErrOrderMessage
	}
	return s, nil
}
