package agentemail

import "context"

// Domains is what garam tells the mail service of a name (ADR-0476
// decision 3). It is asked for a name and for no organization.
type Domains interface {
	// Add tells the service of the name, and answers whether it was
	// not there before.
	Add(ctx context.Context, name string) (made bool, err error)
	// Records answers what the service wants of a name it was told of.
	Records(ctx context.Context, name string) (Records, error)
	// Seen answers whether the service sees those records. What it
	// says opens nothing by itself.
	Seen(ctx context.Context, name string) (bool, error)
	// Remove takes the name off; one that is not there is no error.
	Remove(ctx context.Context, name string) error
}
