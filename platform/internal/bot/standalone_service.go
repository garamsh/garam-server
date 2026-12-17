package bot

import (
	"context"
	"time"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// actionEnroll is the action approving, withdrawing and revoking a
// standalone host needs. internal/org owns it; this package does not
// import that one, so the string is repeated.
const actionEnroll = "iam:bot.enroll"

// actionRead is the action listing an organization's approvals and
// supervisors needs, repeated for the same reason.
const actionRead = "iam:bot.read"

// StandaloneService is how an administrator stands a standalone host
// up for one bot and takes it down again (ADR-0082). Every act
// decides the actor's authority from current state. It signs nothing:
// the browser-facing process holds no certificate authority key
// (ADR-0017), and the host's supervisor obtains its certificates
// through SupervisorService on the machine listener.
type StandaloneService interface {
	// Withdraw withdraws an unspent approval.
	Withdraw(ctx context.Context, actor, org grn.GRN, id EnrollmentID) error
	// Revoke ends a supervisor's registration and its bot's current
	// activation.
	Revoke(ctx context.Context, actor, org, supervisor grn.GRN) error
	// ListEnrollments pages the organization's approvals.
	ListEnrollments(ctx context.Context, actor, org grn.GRN, f listfilter.Filter) ([]EnrollmentSummary, error)
	// ListSupervisors pages the organization's supervisor
	// registrations.
	ListSupervisors(ctx context.Context, actor, org grn.GRN, f listfilter.Filter) ([]SupervisorSummary, error)
	// AuthorizeEnroll decides whether the actor currently holds
	// iam:bot.enroll on object: the organization an approval's bot
	// joins, or the bot a replacement, a withdrawal or a revoke acts
	// on. Withdraw and Revoke ask exactly this.
	AuthorizeEnroll(ctx context.Context, actor, org, object grn.GRN) error
}

type standaloneService struct {
	store      StandaloneStore
	authorizer MemberAuthorizer
	now        func() time.Time
}

// NewStandaloneService constructs the service over the store it keeps
// approvals and registrations in and what decides a user's current
// authority. A nil now takes time.Now.
func NewStandaloneService(store StandaloneStore, authorizer MemberAuthorizer, now func() time.Time) StandaloneService {
	if now == nil {
		now = time.Now
	}
	return &standaloneService{store: store, authorizer: authorizer, now: now}
}

func (s *standaloneService) Withdraw(ctx context.Context, actor, org grn.GRN, id EnrollmentID) error {
	e, err := s.store.GetEnrollment(ctx, org, id)
	if err != nil {
		return err
	}
	if err := s.AuthorizeEnroll(ctx, actor, org, e.object()); err != nil {
		return err
	}
	return s.store.Withdraw(ctx, org, id)
}

func (s *standaloneService) Revoke(ctx context.Context, actor, org, supervisor grn.GRN) error {
	if supervisor.ServiceType != ServiceTypeSupervisor || supervisor.Organization != org.Identifier {
		return ErrSupervisorNotFound
	}
	registered, err := s.store.GetSupervisor(ctx, supervisor)
	if err != nil {
		return err
	}
	if err := s.AuthorizeEnroll(ctx, actor, org, registered.Bot); err != nil {
		return err
	}
	return s.store.Revoke(ctx, org, supervisor)
}

func (s *standaloneService) ListEnrollments(ctx context.Context, actor, org grn.GRN, f listfilter.Filter) ([]EnrollmentSummary, error) {
	if err := authorizeCurrent(ctx, s.authorizer, actor, org, org, actionRead); err != nil {
		return nil, err
	}
	return s.store.ListEnrollments(ctx, org, f)
}

func (s *standaloneService) ListSupervisors(ctx context.Context, actor, org grn.GRN, f listfilter.Filter) ([]SupervisorSummary, error) {
	if err := authorizeCurrent(ctx, s.authorizer, actor, org, org, actionRead); err != nil {
		return nil, err
	}
	return s.store.ListSupervisors(ctx, org, f)
}

// object is what an approval's authority is decided on: the bot a
// replacement acts on, or the organization a new bot joins.
func (e *Enrollment) object() grn.GRN {
	if e.Replaces != nil {
		return e.Bot
	}
	return e.Org
}

func (s *standaloneService) AuthorizeEnroll(ctx context.Context, actor, org, object grn.GRN) error {
	return authorizeEnroll(ctx, s.authorizer, actor, org, object)
}

// authorizeEnroll asks authorizer for iam:bot.enroll.
func authorizeEnroll(ctx context.Context, authorizer MemberAuthorizer, actor, org, object grn.GRN) error {
	return authorizeCurrent(ctx, authorizer, actor, org, object, actionEnroll)
}

// authorizeCurrent asks authorizer for action and refuses on anything
// but an allow. A failure to decide is unavailable whatever its kind,
// so an engine that cannot answer from current state never reads as a
// defect of the request.
func authorizeCurrent(ctx context.Context, authorizer MemberAuthorizer, actor, org, object grn.GRN, action string) error {
	err := authorizer.Authorize(ctx, actor, org, object, action)
	if err == nil || errorx.IsKind(err, errorx.KindPermissionDenied) {
		return err
	}
	return errorx.Wrap(err, "current authorization", errorx.KindUnavailable)
}
