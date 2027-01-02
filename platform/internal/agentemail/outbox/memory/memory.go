// Package memory is an Outbox that keeps what it is handed, for tests.
package memory

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam/lib/errorx"
)

// Sent is one email that was handed over.
type Sent struct {
	From agentemail.FromRow
	Mail agentemail.Outgoing
}

// Outbox keeps each email it is handed.
type Outbox struct {
	mu   sync.Mutex
	sent []Sent
	// Fail is answered by each Send while set, and nothing is kept, but
	// for ErrUnclear, which keeps it.
	Fail error
}

var _ agentemail.Outbox = (*Outbox)(nil)

// New answers an empty Outbox.
func New() *Outbox { return &Outbox{} }

// Send implements agentemail.Outbox.
func (o *Outbox) Send(_ context.Context, from agentemail.FromRow, m agentemail.Outgoing) (string, error) {
	// A line break would be a header of the caller's choosing.
	for _, value := range append(append([]string{m.InReplyTo}, m.To...), m.References...) {
		if strings.ContainsAny(value, "\r\n") {
			return "", errorx.New(errorx.KindInvalidArgument, "an email header holds a line break")
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.Fail != nil && !errors.Is(o.Fail, agentemail.ErrUnclear) {
		return "", o.Fail
	}
	o.sent = append(o.sent, Sent{From: from, Mail: m})
	if o.Fail != nil {
		return "", o.Fail
	}
	return "memory-" + strconv.Itoa(len(o.sent)), nil
}

// Sent answers what was handed over, in order.
func (o *Outbox) Sent() []Sent {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]Sent(nil), o.sent...)
}
