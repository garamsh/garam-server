package bot

import (
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ServiceTypeSupervisor is the GRN service type of the supervisor a
// standalone host runs its bot under (ADR-0082). garam mints the
// identifier and registers the supervisor for exactly one bot.
const ServiceTypeSupervisor = "supervisor"

// Standalone enrollment sentinels (ADR-0082).
var (
	// ErrEnrollmentConflict refuses withdrawing a spent approval.
	ErrEnrollmentConflict = errorx.New(errorx.KindAlreadyExists, "standalone enrollment conflicts with an earlier one")
	// ErrEnrollmentSuperseded refuses a replacement whose expected
	// assignment has moved.
	ErrEnrollmentSuperseded = errorx.New(errorx.KindFailedPrecondition,
		"the enrollment no longer describes the bot's current assignment")
	// ErrEnrollmentNotFound answers an approval identifier the
	// organization does not hold.
	ErrEnrollmentNotFound = errorx.New(errorx.KindNotFound, "standalone enrollment not found")
	// ErrSupervisorNotFound answers a supervisor the organization does
	// not hold a current registration of.
	ErrSupervisorNotFound = errorx.New(errorx.KindNotFound, "supervisor not found")
	// ErrNotASupervisor refuses a caller that is not a supervisor on a
	// route only a supervisor reaches.
	ErrNotASupervisor = errorx.New(errorx.KindPermissionDenied, "caller is not a supervisor")
	// ErrNotALifecycleAuthority refuses a caller that is neither an
	// operator nor a supervisor on a lifecycle route.
	ErrNotALifecycleAuthority = errorx.New(errorx.KindPermissionDenied, "caller holds no lifecycle authority")
)

// EnrollmentID names one approval.
type EnrollmentID uuid.UUID

func (id EnrollmentID) String() string { return uuid.UUID(id).String() }

// ParseEnrollmentID reads an approval identifier off the wire.
func ParseEnrollmentID(s string) (EnrollmentID, error) {
	u, err := uuid.Parse(s)
	if err != nil {
		return EnrollmentID{}, errorx.Wrap(err, "enrollment id", errorx.KindInvalidArgument)
	}
	return EnrollmentID(u), nil
}

// Replacement is the assignment a replacement approval expects to
// replace: the supervisor holding the bot and the epoch it holds it
// at when the administrator approved.
type Replacement struct {
	Bot      grn.GRN
	Assignee grn.GRN
	Epoch    int
}

// Isolation is how the PC hosting a supervisor's bot isolates it, as
// the host last reported it (ADR-0315) before garam ADR-0335 took the
// reporting away. It is shown, never enforced.
type Isolation string

const (
	// IsolationIsolated is a bot working in a microVM the PC runs.
	IsolationIsolated Isolation = "isolated"
	// IsolationOnThisPC is a bot working on the PC as it is, which
	// reaches the PC's files.
	IsolationOnThisPC Isolation = "on_this_pc"
	// IsolationUnknown is a host that has reported none.
	IsolationUnknown Isolation = "unknown"
)

// Enrollment is an approval as stored: the binding it approved.
type Enrollment struct {
	ID           EnrollmentID
	Org          grn.GRN
	Placement    Placement
	Bot          grn.GRN
	Supervisor   grn.GRN
	HostName     Name
	RequestID    RequestID
	SecretSHA256 [32]byte
	Replaces     *Replacement
	ApprovedBy   grn.GRN
	ExpiresAt    time.Time
	CreatedAt    time.Time
	Withdrawn    bool
}

// Supervisor is a current supervisor registration: the bot it holds,
// by the credential its enrollment answered.
type Supervisor struct {
	GRN        grn.GRN
	Bot        grn.GRN
	Enrollment EnrollmentID
	HostName   Name
}

// EnrollmentState is where an approval stands in a listing.
type EnrollmentState string

const (
	// EnrollmentPending is unspent, unwithdrawn and before its expiry.
	EnrollmentPending EnrollmentState = "pending"
	// EnrollmentSpent is one a host enrolled with.
	EnrollmentSpent EnrollmentState = "spent"
	// EnrollmentWithdrawn is one an administrator withdrew unspent.
	EnrollmentWithdrawn EnrollmentState = "withdrawn"
	// EnrollmentExpired is unspent and past its expiry: never revived.
	EnrollmentExpired EnrollmentState = "expired"
)

// EnrollmentSummary is an approval as an organization lists it. It has
// no field for the bootstrap secret's hash or the request digest, so a
// listing cannot carry them. SpentAt and Epoch are set together, once a
// host enrolled; WithdrawnAt is set for a withdrawn one; Replaces is
// nil for a new bot.
type EnrollmentSummary struct {
	ID          EnrollmentID
	Placement   Placement
	Bot         grn.GRN
	Supervisor  grn.GRN
	HostName    Name
	Replaces    *Replacement
	ApprovedBy  grn.GRN
	ExpiresAt   time.Time
	CreatedAt   time.Time
	WithdrawnAt *time.Time
	SpentAt     *time.Time
	Epoch       int
}

// State answers where the approval stands at now.
func (e EnrollmentSummary) State(now time.Time) EnrollmentState {
	switch {
	case e.SpentAt != nil:
		return EnrollmentSpent
	case e.WithdrawnAt != nil:
		return EnrollmentWithdrawn
	case !now.Before(e.ExpiresAt):
		return EnrollmentExpired
	}
	return EnrollmentPending
}

// SupervisorSummary is a supervisor registration as an organization
// lists it, current or ended. It has no field for a credential. Epoch
// is the assignment epoch its enrollment gave it; LastActivatedAt is
// the latest activation of its bot at that epoch, nil where it never
// activated, and EndedAt is nil while the registration is current.
type SupervisorSummary struct {
	GRN             grn.GRN
	Bot             grn.GRN
	Enrollment      EnrollmentID
	Placement       Placement
	HostName        Name
	Epoch           int
	RegisteredAt    time.Time
	EndedAt         *time.Time
	LastActivatedAt *time.Time
	// Isolation is what the host last reported (ADR-0315), or unknown.
	Isolation Isolation
}
