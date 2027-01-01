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

// Hold is a connecting while the mail service and the DNS are asked of
// its name. No database connection is held meanwhile.
type Hold struct {
	ID   uuid.UUID
	Org  grn.GRN
	By   grn.GRN
	Name string
	At   time.Time
	// Until is when a request that has not come back is given up.
	Until time.Time
}

// Repository keeps the rows of email_domains.
type Repository interface {
	// Reserve holds a name for a connecting. It answers ErrConnecting
	// where the organization has the name or is connecting it, and
	// ErrLimit past a limit of the organization, the person or the
	// deployment.
	Reserve(ctx context.Context, h Hold, maxPending int) error
	// Confirm writes the pending row of a hold that stands.
	Confirm(ctx context.Context, h Hold, d Domain, made bool) error
	// Abandon ends the asking of a hold that wrote no row. The name
	// stays to be settled by Release, and counted says whether the
	// connecting counts against the hour.
	Abandon(ctx context.Context, h Hold, counted bool) error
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
	// Unused answers the names that may be at the service with nobody
	// to have them: those garam put there whose rows have all ended,
	// and those a request asked of and did not settle.
	Unused(ctx context.Context, now time.Time) ([]string, error)
	// Release calls remove for a name no row has, unless somebody is
	// asking of it, and settles it. No database connection is held
	// while remove runs.
	Release(ctx context.Context, name string, now time.Time, remove func(context.Context) error) error
	// ClaimRenewal holds a name to be made again at the service, once
	// a day at most unless one is owed, and answers false where it is
	// not to be.
	ClaimRenewal(ctx context.Context, h Hold, owed bool) (bool, error)
	// Renewed gives every row of the name the new signing records and
	// ends the claim.
	Renewed(ctx context.Context, h Hold, signing []Record) error
	// Unrenewed ends a claim that made nothing; forgo says that none
	// is owed either.
	Unrenewed(ctx context.Context, h Hold, forgo bool) error
	// Occupied answers how many of the deployment's pending places are
	// taken.
	Occupied(ctx context.Context, now time.Time) (int, error)
}
