package agent

import (
	"context"

	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/platform/internal/listfilter"
)

// StandaloneStore persists administrators' approvals of standalone
// hosts, the supervisors those approvals register, and each
// supervisor's certificate record (ADR-0082). Every write that changes
// an agent's assignment or execution takes the execution row FOR
// UPDATE first, then the approval or registration it changes, in one
// local transaction.
type StandaloneStore interface {
	// Approve records e and answers it with created true. Where the
	// organization already holds an approval under e's request
	// identifier it writes nothing and answers that one with created
	// false; the caller compares the two.
	Approve(ctx context.Context, e Enrollment) (*Enrollment, bool, error)
	// GetEnrollment answers the organization's approval id, or
	// ErrEnrollmentNotFound.
	GetEnrollment(ctx context.Context, org grn.GRN, id EnrollmentID) (*Enrollment, error)
	// ListEnrollments pages the organization's approvals in every
	// state, oldest first.
	ListEnrollments(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]EnrollmentSummary, error)
	// GetEnrollmentBySecret answers the approval holding secretSHA256,
	// or ErrBootstrapRefused.
	GetEnrollmentBySecret(ctx context.Context, secretSHA256 [32]byte) (*Enrollment, error)
	// Withdraw withdraws the organization's unspent approval id under
	// its row lock, so no enrollment read before it commits after it.
	// Withdrawing one already withdrawn changes nothing; a spent one
	// refuses with ErrEnrollmentConflict.
	Withdraw(ctx context.Context, org grn.GRN, id EnrollmentID) error
	// Enroll spends the approval req names and answers its result with
	// created true, or answers the result an identical earlier spending
	// recorded with created false. Under the approval's row
	// lock it refuses a withdrawn or expired approval with
	// ErrBootstrapRefused and another request with
	// ErrEnrollmentConflict. A member's approval (ADR-0315) holds its
	// member's membership until the commit and refuses with
	// ErrHostingEnded once its request is no longer accepted or its
	// member has left; it binds the agent its request created, which it
	// assigns at epoch 1 while no one holds it, or at the next epoch
	// from a supervisor whose registration ended, and refuses with
	// ErrEnrollmentConflict while anything else holds it. A new agent is written with its execution,
	// first assignment, registration and first credential; a
	// replacement locks the execution first and refuses with
	// ErrEnrollmentSuperseded unless the agent is still assigned to the
	// expected supervisor at the expected epoch. A replay is answered
	// only while its registration is still current, and refuses with
	// ErrEnrollmentSuperseded otherwise.
	Enroll(ctx context.Context, req EnrollmentRequest) (*EnrollmentResult, bool, error)
	// GetSupervisor answers the current registration of g, or
	// ErrSupervisorNotFound for one never registered or ended.
	GetSupervisor(ctx context.Context, g grn.GRN) (*Supervisor, error)
	// ListSupervisors pages the organization's supervisor
	// registrations, current and ended, oldest first.
	ListSupervisors(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]SupervisorSummary, error)
	// HostableRequest answers the organization and the agent of the
	// request id made of person while it is accepted and the person is
	// a member of its organization, or ErrNotHostable (ADR-0315).
	HostableRequest(ctx context.Context, person grn.GRN, id string) (org, bot grn.GRN, err error)
	// CurrentHost answers the current registration a member's approval
	// of the request id registered, or ErrSupervisorNotFound.
	CurrentHost(ctx context.Context, id string) (*Supervisor, error)
	// HostsOf answers the current supervisors of the organization a
	// member's approval by person registered.
	HostsOf(ctx context.Context, org, person grn.GRN) ([]grn.GRN, error)
	// SetIsolation records what the current registration g's host
	// reported; one ended or unknown is ErrSupervisorNotFound.
	SetIsolation(ctx context.Context, g grn.GRN, isolation Isolation) error
	// Revoke ends the current registration of the organization's
	// supervisor g, the agent's current activation and every unspent
	// approval for that agent, under the execution lock. A supervisor
	// unknown to the organization, or already ended, is
	// ErrSupervisorNotFound.
	Revoke(ctx context.Context, org, g grn.GRN) error
}
