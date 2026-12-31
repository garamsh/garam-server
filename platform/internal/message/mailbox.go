package message

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/grn"
)

// Mailbox is the queue as a bot reads it by the tool that lists its
// mail: nothing is claimed, so reading starts nothing and spends no
// attempt. A declared bot alone has one: of any other recipient it lists
// nothing and answers ErrNoSuchMessage.
type Mailbox interface {
	// Waiting lists the messages to recipient that nobody completed, the
	// oldest first.
	Waiting(ctx context.Context, recipient grn.GRN, f listfilter.Filter) ([]*Message, error)
	// Received returns a message to recipient, completed or not, without
	// its body, or ErrNoSuchMessage.
	Received(ctx context.Context, recipient grn.GRN, id ID) (*Message, error)
	// Take completes a message to recipient, which drops its body, or
	// returns ErrNoSuchMessage. Taking one twice changes nothing.
	Take(ctx context.Context, recipient grn.GRN, id ID) error
}
