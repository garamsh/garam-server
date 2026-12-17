package bot

import (
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// AdmissionContractVersion names the common enrollment contract both
// placements share (ADR-0102 §Common bot enrollment), carried in the
// Garam-Contract-Version header. It is served to a token alone.
const AdmissionContractVersion = "agent-enrollment.v1"

// Placement is where an admitted bot's runtime runs.
type Placement string

const (
	// PlacementManaged is a runtime the Operator provisions.
	PlacementManaged Placement = "managed"
	// PlacementStandalone was a runtime a standalone host's supervisor
	// started as its three containers (ADR-0085); garam keeps no
	// supervisor since garam ADR-0337, so nothing admits it.
	PlacementStandalone Placement = "standalone"
	// PlacementDirect was a runtime running independently of the
	// Operator, which a standalone host's supervisor attached to
	// (ADR-0111); nothing admits it either.
	PlacementDirect Placement = "direct"
)

// ParsePlacement reads a placement off the wire.
func ParsePlacement(s string) (Placement, error) {
	switch p := Placement(s); p {
	case PlacementManaged, PlacementStandalone, PlacementDirect:
		return p, nil
	}
	return "", errorx.New(errorx.KindInvalidArgument, "placement is managed, standalone or direct")
}

// Common enrollment sentinels (ADR-0102). Each refusal the contract
// names a reason for is one of them.
var (
	// ErrUnsupportedAdmissionContract refuses a request carrying no
	// contract version, or another.
	ErrUnsupportedAdmissionContract = errorx.New(errorx.KindInvalidArgument,
		"unsupported Garam-Contract-Version: this route serves "+AdmissionContractVersion)
	// ErrDirectPlacementRequiresAdministratorApproval refuses direct
	// placement under this contract, permanently: a direct bot's
	// authority was a supervisor registered for that one bot, never an
	// operator (ADR-0111), and garam keeps no supervisor (garam
	// ADR-0337). The wire keeps the reason v1 shipped it under,
	// direct_placement_gated.
	ErrDirectPlacementRequiresAdministratorApproval = errorx.New(errorx.KindFailedPrecondition,
		"direct placement is not admitted under "+AdmissionContractVersion+": garam keeps no supervisor to hold it")
	// ErrApprovalBindingConflict refuses a binding other than the one
	// an approval under the same request identifier holds, and a
	// reference minted for another assignee or request identifier, or
	// for a replacement another bot or expected assignment.
	ErrApprovalBindingConflict = errorx.New(errorx.KindAlreadyExists,
		"the binding conflicts with the approval prepared under this request identifier")
	// ErrApprovalSpent refuses admitting a spent approval for another
	// binding, and an approval whose reference another creation spent.
	ErrApprovalSpent = errorx.New(errorx.KindAlreadyExists, "the approval was spent on another admission")
	// ErrAdmissionSuperseded refuses the retry of an admission whose
	// bot has moved since, and a replacement whose bot left the
	// assignment it expected before admission spent it.
	ErrAdmissionSuperseded = errorx.New(errorx.KindFailedPrecondition,
		"the admitted bot is no longer where admission put it")
	// ErrApprovalNotFound answers an approval the caller's
	// organization does not hold, or one prepared by another audience.
	ErrApprovalNotFound = errorx.New(errorx.KindNotFound, "bot enrollment approval not found")
)

// ApprovalID names one agent-enrollment.v1 approval.
type ApprovalID uuid.UUID

func (id ApprovalID) String() string { return uuid.UUID(id).String() }

// ParseApprovalID reads an approval identifier off the wire.
func ParseApprovalID(s string) (ApprovalID, error) {
	u, err := uuid.Parse(s)
	if err != nil {
		return ApprovalID{}, errorx.Wrap(err, "approval id", errorx.KindInvalidArgument)
	}
	return ApprovalID(u), nil
}

// Replacement is the assignment a replacement expects to replace: the
// assignee holding the bot and the epoch it holds it at when the
// member approved (ADR-0107).
type Replacement struct {
	Bot      grn.GRN
	Assignee grn.GRN
	Epoch    int
}

// EnrollmentBinding is what an approval binds and what admitting it
// repeats: the request identifier, the placement, the assignee and the
// member's reference, iam:bot.create for a new bot. Replaces is the
// bot a replacement moves and the assignment it expects, and nil for
// a new bot; its reference is iam:bot.replace (ADR-0107). Name is
// the name a new bot is given, nil for none (ADR-0119).
type EnrollmentBinding struct {
	RequestID    RequestID
	Placement    Placement
	Assignee     grn.GRN
	OperationRef string
	Replaces     *Replacement
	Name         *Name
}

// ErrReplacementKeepsName refuses a name on a replacement: it moves a
// bot that already has whatever name it has (ADR-0119).
var ErrReplacementKeepsName = errorx.New(errorx.KindInvalidArgument,
	"a replacement keeps the bot's name; rename it on the browser surface")

// admissible refuses what the contract does not admit, before any
// authority is read: it admits managed placement alone.
func (b EnrollmentBinding) admissible() error {
	if b.Replaces != nil && b.Name != nil {
		return ErrReplacementKeepsName
	}
	switch b.Placement {
	case PlacementManaged:
		return nil
	case PlacementDirect:
		return ErrDirectPlacementRequiresAdministratorApproval
	}
	return errorx.New(errorx.KindInvalidArgument, "placement is managed or direct")
}

// EnrollmentApproval is an approval as stored: the binding the
// audience prepared and, once admission spent it, what it admitted: the
// managed creation of a new bot, or the bot a replacement moved
// with the controller, epoch and lineage it moved it to.
type EnrollmentApproval struct {
	ID        ApprovalID
	Org       grn.GRN
	Audience  grn.GRN
	Binding   EnrollmentBinding
	CreatedAt time.Time
	// Admitted is nil until admission spends the approval.
	Admitted *ManagedCreation
}

// binds reports whether b is the binding the approval holds.
func (a *EnrollmentApproval) binds(b EnrollmentBinding) bool {
	held := a.Binding
	sameReplaced := held.Replaces == nil && b.Replaces == nil ||
		held.Replaces != nil && b.Replaces != nil && *held.Replaces == *b.Replaces
	return held.RequestID == b.RequestID && held.Placement == b.Placement && held.Assignee == b.Assignee &&
		held.OperationRef == b.OperationRef && sameReplaced && sameName(held.Name, b.Name)
}

// IdentityAdmission is what admitting an identity writes, under
// whichever contract admits it (ADR-0102 §Common bot enrollment): a
// new bot with its first assignment to Assignee, or, where Replaces
// is set, the move of an existing one from exactly the assignment it
// expects.
// Either way the bot's execution is fenced in Lineage, which holds
// no credential yet, with no active generation, and nothing outside
// garam is provisioned.
type IdentityAdmission struct {
	Bot      grn.GRN
	Org      grn.GRN
	Assignee grn.GRN
	Lineage  Lineage
	Replaces *Replacement
	// Name is a new bot's name, nil for none.
	Name *Name
}
