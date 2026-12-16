// Package agent owns the Agent aggregate and its assignment to an
// operator (ADR-0012).
//
// An agent is an autonomous actor an operator provisions inside a
// cluster garam never dials. garam mints its GRN and keeps two facts
// about it that no one else reports: what the operator says about the
// pod, and what the agent says about itself. An agent is never an
// organization member (ADR-0014), so nothing here reaches the user
// domain.
package agent

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	// ServiceType is the canonical GRN service-type for agents.
	ServiceType = "bot"
	// ServiceTypeOperator is the canonical GRN service-type for the
	// operators agents are assigned to (ADR-0012). internal/operator
	// owns the record that one exists (ADR-0045); this package
	// addresses an operator by GRN and reads no record of its own.
	ServiceTypeOperator = "operator"
)

// Domain sentinel errors.
var (
	ErrAgentNotFound      = errorx.New(errorx.KindNotFound, "agent not found")
	ErrAgentAlreadyExists = errorx.New(errorx.KindAlreadyExists, "agent already exists")
	ErrAssignmentNotFound = errorx.New(errorx.KindNotFound, "agent assignment not found")
	// ErrStaleEpoch is returned when a state report does not carry the
	// epoch the agent is currently assigned at. An agent with no
	// assignment has no current epoch, so every report about it is
	// stale.
	ErrStaleEpoch = errorx.New(errorx.KindFailedPrecondition, "agent assignment epoch is stale")
	// ErrNotAssigned refuses an operator the agent it names is not
	// assigned to at the current epoch (ADR-0015). An agent that does
	// not exist is refused the same way, so a caller learns nothing
	// about the agents it does not hold.
	ErrNotAssigned = errorx.New(errorx.KindPermissionDenied, "agent is not assigned to this operator")
	// ErrNotAnOperator refuses a caller that is not an operator. An
	// agent authenticates on the same listener (ADR-0015), and holding
	// an agent is not something an agent does.
	ErrNotAnOperator = errorx.New(errorx.KindPermissionDenied, "caller is not an operator")
	// ErrNotTheAgent refuses a caller reporting about an agent other
	// than the one it authenticated as. What an agent says about
	// itself is its own to report (ADR-0012).
	ErrNotTheAgent = errorx.New(errorx.KindPermissionDenied, "caller is not the agent")
)

// ProvisioningState is what the operator reports about the agent's pod
// (ADR-0012). It never carries what the agent reports about itself.
type ProvisioningState string

const (
	// ProvisioningStatePending is the state of an agent no operator has
	// reported on yet.
	ProvisioningStatePending     ProvisioningState = "pending"
	ProvisioningStateProvisioned ProvisioningState = "provisioned"
	ProvisioningStateReady       ProvisioningState = "ready"
	ProvisioningStateFailed      ProvisioningState = "failed"
)

// ParseProvisioningState parses a ProvisioningState from its stored
// form.
func ParseProvisioningState(s string) (ProvisioningState, error) {
	switch p := ProvisioningState(s); p {
	case ProvisioningStatePending, ProvisioningStateProvisioned, ProvisioningStateReady, ProvisioningStateFailed:
		return p, nil
	}
	return "", errorx.New(errorx.KindInvalidArgument, "agent: unknown provisioning state")
}

// RuntimeState is what the agent reports about itself (ADR-0012). It
// never carries what the operator reports about the pod.
type RuntimeState string

const (
	// RuntimeStateUnknown is the state of an agent that has not
	// reported since it was created.
	RuntimeStateUnknown      RuntimeState = "unknown"
	RuntimeStateConnected    RuntimeState = "connected"
	RuntimeStateDisconnected RuntimeState = "disconnected"
)

// ParseRuntimeState parses a RuntimeState from its stored form.
func ParseRuntimeState(s string) (RuntimeState, error) {
	switch r := RuntimeState(s); r {
	case RuntimeStateUnknown, RuntimeStateConnected, RuntimeStateDisconnected:
		return r, nil
	}
	return "", errorx.New(errorx.KindInvalidArgument, "agent: unknown runtime state")
}

// OrgCounts counts what this domain holds for one organization that
// deleting that organization removes. It is a count and not a listing
// because the caller is stating a consequence rather than reading the
// rows, and a list that pages would answer for one page.
type OrgCounts struct {
	Agents int
}

// Agent is an autonomous actor owned by an organization. Which operator
// runs it is an Assignment, not part of the Agent. Every field is
// persisted on the row and exported: the type holds no invariant over
// them, so it is a data carrier (ADR-0069).
type Agent struct {
	GRN               grn.GRN
	Organization      grn.GRN
	ProvisioningState ProvisioningState
	RuntimeState      RuntimeState
	CreatedAt         time.Time
	UpdatedAt         time.Time
	// ProvisioningSince and RuntimeSince are when the agent entered the
	// state it reports now: a report that repeats a state moves neither.
	ProvisioningSince time.Time
	RuntimeSince      time.Time
	// Name is what the organization calls the agent, "" where it calls
	// it nothing and the agent is known by its identifier (ADR-0119).
	Name Name
	// ContactPublic says an agent of another organization may send it a
	// message (ADR-0321). It is false until the organization sets it.
	ContactPublic bool
}

// New constructs an Agent owned by orgGRN, before an operator has
// provisioned it and before it has run. It fails unless g names an
// agent of that organization: ADR-0014 rests tenancy on the
// organization segment of the GRN a certificate carries.
func New(g, orgGRN grn.GRN) (*Agent, error) {
	if err := ValidateOwnership(g, orgGRN); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	return &Agent{
		GRN:               g,
		Organization:      orgGRN,
		ProvisioningState: ProvisioningStatePending,
		RuntimeState:      RuntimeStateUnknown,
		CreatedAt:         now,
		UpdatedAt:         now,
		ProvisioningSince: now,
		RuntimeSince:      now,
	}, nil
}

// ValidateOwnership returns nil if g names an agent of the organization
// orgGRN identifies.
func ValidateOwnership(g, orgGRN grn.GRN) error {
	switch {
	case g.ServiceType != ServiceType:
		return errorx.New(errorx.KindInvalidArgument, "agent: grn does not name an agent")
	case g.Organization != orgGRN.Identifier:
		return errorx.New(errorx.KindInvalidArgument, "agent: grn belongs to another organization")
	}
	return nil
}

// NewGRN mints the GRN of an agent owned by orgGRN from eight random
// bytes. Agents belong to the org, not to a project (ADR-0001), and the
// identifier never changes.
func NewGRN(orgGRN grn.GRN) (grn.GRN, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return grn.GRN{}, errorx.Wrap(err, "agent id")
	}
	return grn.New(orgGRN.Identifier, ServiceType, hex.EncodeToString(b)), nil
}

// EventKind names which state an Event changed.
type EventKind string

// The two states an agent reports.
const (
	EventProvisioning EventKind = "provisioning"
	EventRuntime      EventKind = "runtime"
)

// Event is one change of an agent's state: what it was and what it
// became, and when the report that changed it landed. ID orders events
// of one instant.
type Event struct {
	ID       int64
	At       time.Time
	Kind     EventKind
	State    string
	Previous string
}
