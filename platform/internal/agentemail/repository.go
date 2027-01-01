package agentemail

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/grn"
)

// Attached is what the mail service answered of a name being connected.
type Attached struct {
	Records Records
	Made    bool
}

// Repository keeps the rows of email_domains.
type Repository interface {
	// Connect writes a pending row with what attach answered. It answers
	// ErrLimit past MaxConnectsHourly, MaxLivePerOrg, MaxPendingPerOrg
	// or maxPending of the deployment. attach runs under a lock of the
	// name alone, and the limits are read again under the deployment's
	// lock once it has answered.
	Connect(ctx context.Context, d Domain, maxPending int,
		attach func(context.Context) (Attached, error)) (Domain, error)
	// Get answers an organization's row, or ErrNotFound.
	Get(ctx context.Context, org grn.GRN, id uuid.UUID) (Domain, error)
	// List answers at most limit of an organization's rows, the newest
	// first, from the one after the row after, or from the newest where
	// after is zero. It answers ErrNotFound where after is no row of it.
	List(ctx context.Context, org grn.GRN, after uuid.UUID, limit int) ([]Domain, error)
	// Live answers an organization's rows that have not ended.
	Live(ctx context.Context, org grn.GRN) ([]Domain, error)
	// BotsOn answers the bots that hold an address on the domain.
	BotsOn(ctx context.Context, org grn.GRN, id uuid.UUID) ([]grn.GRN, error)
	// Due answers rows not ended whose look is due at now.
	Due(ctx context.Context, now time.Time, limit int) ([]Domain, error)
	// Pending answers the pending rows of a name.
	Pending(ctx context.Context, name string) ([]Domain, error)
	// Apply judges a row by a finding, unless it was looked at since
	// lookedAt, and connects the heir in the same transaction.
	Apply(ctx context.Context, id uuid.UUID, lookedAt time.Time, f Finding, now time.Time) (Domain, error)
	// Press notes a person's look, or answers ErrLookedRecently where
	// one was noted after since.
	Press(ctx context.Context, org grn.GRN, id uuid.UUID, now, since time.Time) (Domain, error)
	// End ends an organization's row; one that had ended stays.
	End(ctx context.Context, org grn.GRN, id uuid.UUID, now time.Time) (Domain, error)
	// Unused answers the names garam put at the service whose rows
	// have all ended.
	Unused(ctx context.Context) ([]string, error)
	// Discard calls remove for a name a failed connecting put at the
	// service, under the lock a connecting of it takes, unless a row of
	// it has not ended.
	Discard(ctx context.Context, name string, remove func(context.Context) error) error
	// Release calls remove for a name that is still unused, under the
	// lock a connecting of it takes, and notes that it is gone.
	Release(ctx context.Context, name string, remove func(context.Context) error) error
}
