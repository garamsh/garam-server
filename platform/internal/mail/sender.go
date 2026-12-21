package mail

import "context"

// Sender hands a Message to a mail service. A nil error means the
// service took it, not that it reached the mailbox: a bounce arrives
// later, as an event. Its errors never name the address.
type Sender interface {
	Send(ctx context.Context, m Message) error
}
