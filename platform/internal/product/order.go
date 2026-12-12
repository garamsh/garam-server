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

// Refusals of the Store and its orders (ADR-0267).
var (
	ErrOrderNotFound = errorx.NewWithCode(errorx.KindNotFound, "order.not_found", "order not found", nil)
	ErrOrderClosed   = errorx.NewWithCode(errorx.KindFailedPrecondition, "order.closed", "the order is withdrawn", nil)
	ErrOrderOpen     = errorx.NewWithCode(errorx.KindFailedPrecondition, "order.open", "changes are asked for once a result is delivered", nil)
	ErrOrderDone     = errorx.NewWithCode(errorx.KindFailedPrecondition, "order.delivered", "a delivered order is not withdrawn; ask for changes instead", nil)
	ErrOrderFor      = errorx.NewWithCode(errorx.KindInvalidArgument, "order.for", "an order is placed for yourself, for an organization you are a member of with the right to order, or for a bot of yours", nil)
	ErrOrderMessage  = errorx.NewWithCode(errorx.KindInvalidArgument, "order.message", "a message is not empty and at most 10000 characters", nil)
	ErrOrderGone     = errorx.NewWithCode(errorx.KindFailedPrecondition, "order.gone", "the maker no longer keeps the work of this order", nil)
	ErrNoProcess     = errorx.NewWithCode(errorx.KindFailedPrecondition, "order.no_process", "the product has no process to take an order", nil)
)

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
	Maker       grn.GRN
	PlacedBy    string
	ForKind     ForKind
	For         string
	Title       string
	Request     string
	State       OrderState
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

// Offer is a published product as the Store shows it: the product and
// the organization that makes it.
type Offer struct {
	Product
	OrganizationName string
}

// Market is the Store: what is published, and the orders placed
// against it. It does not decide who may do what; the handlers do,
// with the organization's roles.
type Market interface {
	// Catalogue lists the published products whose promotion holds
	// query, newest first.
	Catalogue(ctx context.Context, query string, limit int) ([]Offer, error)
	// Offered answers one published product, ErrNotFound otherwise.
	Offered(ctx context.Context, id string) (Offer, error)
	// OfferedImage answers the cover of a published product.
	OfferedImage(ctx context.Context, id string) (string, []byte, error)

	// OwnsBot answers whether bot is an active registered bot of user.
	OwnsBot(ctx context.Context, user, bot string) (bool, error)
	// Place records the order and the item that carries it at the
	// product's first process, in one step.
	Place(ctx context.Context, product string, by string, d OrderDraft, forGRN string) (Order, error)
	// Placed lists the orders by placed by, newest first.
	Placed(ctx context.Context, by string) ([]Order, error)
	// Received lists the orders of the organization's products, of one
	// product where product is not empty.
	Received(ctx context.Context, org grn.GRN, product string) ([]Order, error)
	// Order answers one order; the handler checks who may read it.
	Order(ctx context.Context, id string) (Order, error)
	Steps(ctx context.Context, id string) ([]Step, error)
	Messages(ctx context.Context, id string) ([]Message, error)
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
