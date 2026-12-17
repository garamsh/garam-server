package bot

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/grn"
)

// StandaloneStore persists administrators' approvals of standalone
// hosts, the supervisors those approvals register, and each
// supervisor's certificate record (ADR-0082). Every write that changes
// a bot's assignment or execution takes the execution row FOR
// UPDATE first, then the approval or registration it changes, in one
// local transaction.
type StandaloneStore interface {
	// GetEnrollment answers the organization's approval id, or
	// ErrEnrollmentNotFound.
	GetEnrollment(ctx context.Context, org grn.GRN, id EnrollmentID) (*Enrollment, error)
	// ListEnrollments pages the organization's approvals in every
	// state, oldest first.
	ListEnrollments(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]EnrollmentSummary, error)
	// Withdraw withdraws the organization's unspent approval id under
	// its row lock, so no enrollment read before it commits after it.
	// Withdrawing one already withdrawn changes nothing; a spent one
	// refuses with ErrEnrollmentConflict.
	Withdraw(ctx context.Context, org grn.GRN, id EnrollmentID) error
	// GetSupervisor answers the current registration of g, or
	// ErrSupervisorNotFound for one never registered or ended.
	GetSupervisor(ctx context.Context, g grn.GRN) (*Supervisor, error)
	// ListSupervisors pages the organization's supervisor
	// registrations, current and ended, oldest first.
	ListSupervisors(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]SupervisorSummary, error)
	// Revoke ends the current registration of the organization's
	// supervisor g, the bot's current activation and every unspent
	// approval for that bot, under the execution lock. A supervisor
	// unknown to the organization, or already ended, is
	// ErrSupervisorNotFound.
	Revoke(ctx context.Context, org, g grn.GRN) error
}
