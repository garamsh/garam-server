// Package webhook owns the addresses outside garam that start a
// person's automations, and the requests that wait at them for the
// person's PC (garam ADR-0428).
//
// An automation is the PC's, and garam knows its identifier alone. A
// webhook belongs to the record of the personal bot it is for, and goes
// with it.
package webhook

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Bounds of one person's webhooks.
const (
	// MaxWebhooks is how many one person holds.
	MaxWebhooks = 10
	// MaxWaiting is how many requests wait at one webhook.
	MaxWaiting = 20
	// MaxInDay is how many of one person's are taken in Day.
	MaxInDay = 100
	Day      = 24 * time.Hour
	// Kept is how long a request nobody fetched keeps what it said.
	Kept = 7 * 24 * time.Hour
	// waitingRetry is when a sender whose request found MaxWaiting waiting
	// may send it again: garam cannot tell when the PC takes one.
	waitingRetry = time.Minute
)

// What the sealed values are bound to, which the store that writes them
// and the resealing name alike.
const (
	ColumnSecret = "webhooks.secret"
	ColumnEvent  = "webhook_requests.event"
	ColumnBody   = "webhook_requests.body"
)

// Sentinel errors.
var (
	// ErrNotFound is a webhook that does not exist or is not the caller's.
	ErrNotFound = errorx.New(errorx.KindNotFound, "webhook not found")
	// ErrBotNotFound is a bot that is no personal bot of the caller's.
	ErrBotNotFound = errorx.New(errorx.KindNotFound, "bot not found")
	// ErrUnopened is a webhook that is there and whose secret garam cannot
	// open now.
	ErrUnopened = errorx.New(errorx.KindUnavailable, "a webhook's secret does not open")
	// ErrTooMany refuses a person's webhook past MaxWebhooks.
	ErrTooMany = errorx.NewWithCode(errorx.KindFailedPrecondition, "webhook.too_many",
		"the person holds as many webhooks as one person may", nil)
)

// ID names a webhook in its address and proves nothing. No log, trace
// or error holds one.
type ID [16]byte

// NewID draws one.
func NewID() ID {
	var id ID
	_, _ = rand.Read(id[:])
	return id
}

// Address is id as an address holds it.
func (id ID) Address() string { return hex.EncodeToString(id[:]) }

// ParseID reads what an address holds, and reports whether it is the
// one form an address has.
func ParseID(s string) (ID, bool) {
	var id ID
	if len(s) != hex.EncodedLen(len(id)) {
		return ID{}, false
	}
	if _, err := hex.Decode(id[:], []byte(s)); err != nil || id.Address() != s {
		return ID{}, false
	}
	return id, true
}

// Webhook starts one automation of a personal bot.
type Webhook struct {
	ID         ID
	Automation string
	Bot        grn.GRN
	CreatedAt  time.Time
}

// Receiver is what a request is checked against: the webhook's secret,
// and whether anything is taken there now.
type Receiver struct {
	Secret string
	// Closed is that the bot is switched off or its owner's account is
	// being deleted.
	Closed bool
}

// Delivery is a request whose signature is right.
type Delivery struct {
	Signature []byte
	// Event is empty where the request named none.
	Event string
	Body  []byte
	// Cut is that more was sent than Body holds.
	Cut bool
}

// Request is one that waits for the PC.
type Request struct {
	ID         string
	Automation string
	ReceivedAt time.Time
	Event      string
	Body       string
	Cut        bool
}

// Full refuses a request past MaxWaiting or MaxInDay, which may be sent
// again after Retry.
type Full struct{ Retry time.Duration }

func (*Full) Error() string { return "webhook: as many requests are held as may be" }

// Limit answers the refusal of one more request where waiting wait at
// the webhook and inDay of the person's were taken in the last Day, the
// first of them oldest ago, or nil.
func Limit(waiting, inDay int, oldest time.Duration) error {
	switch {
	case inDay >= MaxInDay:
		return &Full{Retry: max(Day-oldest, time.Second)}
	case waiting >= MaxWaiting:
		return &Full{Retry: waitingRetry}
	}
	return nil
}

// Store keeps the webhooks and what waits at them. Every operation that
// takes an owner reaches that person's alone. What cannot be sealed is
// not kept, and the operation answers why.
type Store interface {
	// Put gives owner's automation a webhook to bot with the secret, and
	// reports whether it made one. Where the automation has one, bot
	// takes the place of its bot and secret is not read. It returns
	// ErrBotNotFound or ErrTooMany.
	Put(ctx context.Context, owner, bot grn.GRN, automation, secret string) (Webhook, bool, error)
	// List answers those whose bot is of the PC, the oldest first.
	List(ctx context.Context, owner grn.GRN, pc string) ([]Webhook, error)
	// ReplaceSecret puts secret in the place of the one before and
	// deletes every request of the webhook, or returns ErrNotFound.
	ReplaceSecret(ctx context.Context, owner grn.GRN, automation, secret string) error
	// Delete deletes the automation's webhook, if it has one.
	Delete(ctx context.Context, owner grn.GRN, automation string) error

	// Receiver reads what a request to id is checked against, or returns
	// ErrNotFound or an error that is ErrUnopened.
	Receiver(ctx context.Context, id ID) (Receiver, error)
	// Keep keeps a request that was checked against secret, once for each
	// signature. It returns ErrNotFound where the webhook is gone, takes
	// nothing now or has another secret, and a [Full] past a limit.
	Keep(ctx context.Context, id ID, secret string, d Delivery) error

	// Waiting answers the oldest request that waits at each webhook whose
	// bot is of the PC. One that does not open under its key never will:
	// it is emptied, and the next is answered. Where the key itself cannot
	// be had, nothing is emptied.
	Waiting(ctx context.Context, owner grn.GRN, pc string) ([]Request, error)
	// Waits reports whether a request waits for a bot the PC of the runner
	// says it has.
	Waits(ctx context.Context, owner grn.GRN, runner string) (bool, error)
	// Take deletes what the request said, if it is owner's.
	Take(ctx context.Context, owner grn.GRN, request string) error
	// Forget deletes what the requests said that were taken Kept ago.
	Forget(ctx context.Context) error
}

// Sweep forgets what is past its time every until ctx is done. A
// failure is handed to warn and the sweep goes on.
func Sweep(ctx context.Context, store Store, every time.Duration, warn func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := store.Forget(ctx); err != nil && ctx.Err() == nil {
			warn(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
