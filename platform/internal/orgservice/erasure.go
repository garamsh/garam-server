package orgservice

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam/lib/grn"
)

// DeclaredAfter is how long past its date, or for an organization past
// when the services were first asked, an erasing waits for a service
// before the base runs the service's declaration itself (ADR-0467
// decision 15).
const DeclaredAfter = 30 * time.Minute

// ErrStillErasing is an erasing that waits for a service.
var ErrStillErasing = errors.New("a service has not said done")

// Subject is a person or an organization being erased.
type Subject struct {
	GRN grn.GRN
	// Org is whether GRN is an organization.
	Org bool
	// Bots are the registered bots of a person, which are erased with them.
	Bots []grn.GRN
}

// Erasure is what a service does to be rid of a person or an
// organization.
type Erasure interface {
	// Erase erases what the service holds of s, in transactions of its own,
	// and answers false while some is left. A second time does nothing.
	Erase(ctx context.Context, s Subject) (done bool, err error)
	// EraseDeclared makes what the service declared of its rows happen to
	// those of s, in tx.
	EraseDeclared(ctx context.Context, tx pgx.Tx, s Subject) error
}
