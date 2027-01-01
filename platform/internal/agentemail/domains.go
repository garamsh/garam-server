package agentemail

import "context"

// Sight is what the mail service says of a name's signing records.
type Sight string

const (
	SightPending Sight = "pending"
	SightSeen    Sight = "seen"
	// SightFailed says that the service has given the name up and
	// looks no longer.
	SightFailed Sight = "failed"
	// SightUnsure says that the service could not tell for now and will
	// ask again.
	SightUnsure Sight = "unsure"
)

// Domains is what garam tells the mail service of a name (ADR-0476
// decision 3). It is asked for a name and for no organization.
type Domains interface {
	// Add tells the service of the name, and answers whether it is
	// one garam put there, now or before.
	Add(ctx context.Context, name string) (made bool, err error)
	// Records answers what the service wants of a name it was told of.
	Records(ctx context.Context, name string) (Records, error)
	// Seen answers what the service says of those records, and a
	// KindNotFound error where it was not told of the name. What it
	// says opens nothing by itself.
	Seen(ctx context.Context, name string) (Sight, error)
	// Remove takes off a name garam put there. One that is not there,
	// or that somebody else put there, is left and is no error.
	Remove(ctx context.Context, name string) error
}
