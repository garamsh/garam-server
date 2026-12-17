package cli

import (
	"context"
	"encoding/hex"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/operator"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// newExecutionService composes what a lifecycle authority does to a
// bot's execution (ADR-0078) over the database, the policy service and
// the delegated operation authority.
func newExecutionService(pool *pgxpool.Pool, decisions policydecision.Service, authority operator.AuthorityService,
	now func() time.Time,
) bot.ExecutionService {
	if now == nil {
		now = time.Now
	}
	bots := botpg.NewExecutionStore(pool)
	return bot.NewExecutionService(bots, botpg.NewExecutionStore(pool),
		lifecycleAuthorization{
			grants:      operatorpg.New(pool),
			supervisors: botpg.NewExecutionStore(pool),
			policy:      currentDecision{decisions: decisions},
			now:         now,
		},
		operationAuthorities{service: authority},
		bots)
}

// newAdmissionService composes agent-enrollment.v1's approval and
// admission (ADR-0102) over the database and the delegated operation
// authority that reads a member's reference.
func newAdmissionService(pool *pgxpool.Pool, authority operator.AuthorityService, now func() time.Time) bot.AdmissionService {
	return bot.NewAdmissionService(botpg.NewExecutionStore(pool), botpg.NewExecutionStore(pool), operationAuthorities{service: authority}, now)
}

// lifecycleAuthorization decides lifecycle authority over one bot
// from current state (bot.LifecycleAuthorizer). A hosted operator
// holds it by its current grant in the bot's organization, which
// must cover the operation for the bot's assignee; a supervisor by
// its current registration for this bot, as that bot's assignee,
// for iam:bot.activate alone (ADR-0082). For either, the policy
// service is asked the actor, the action and the bot, read current,
// and its denial refuses. The caller's
// registration is rechecked on the listener before this is asked.
type lifecycleAuthorization struct {
	grants      operator.GrantStore
	supervisors bot.StandaloneStore
	policy      currentDecision
	now         func() time.Time
}

func (a lifecycleAuthorization) Authorize(ctx context.Context, caller, botGRN, assignee grn.GRN, op bot.LifecycleOperation) (bot.Grant, error) {
	if caller.Organization != botGRN.Organization {
		return bot.Grant{}, errorx.New(errorx.KindPermissionDenied, "the caller holds no lifecycle authority over this bot")
	}
	orgGRN := grn.Org(botGRN.Organization)
	var (
		grant bot.Grant
		err   error
	)
	switch caller.ServiceType {
	case operator.ServiceType:
		grant, err = a.delegated(ctx, orgGRN, caller, assignee, op)
	case bot.ServiceTypeSupervisor:
		grant, err = a.supervising(ctx, caller, botGRN, assignee, op)
	default:
		err = errorx.New(errorx.KindPermissionDenied, "the caller holds no lifecycle authority over this bot")
	}
	if err != nil {
		return bot.Grant{}, err
	}
	err = a.policy.Authorize(ctx, caller, orgGRN, botGRN, string(op))
	switch {
	case err == nil:
		return grant, nil
	case errorx.IsKind(err, errorx.KindPermissionDenied):
		return bot.Grant{}, err
	}
	return bot.Grant{}, errorx.Wrap(err, "current policy", errorx.KindUnavailable)
}

// supervising answers a supervisor's authority: its registration, read
// now, names this bot and the supervisor holds the bot's
// assignment. It covers activation alone; recovery is an
// administrator's new approval. The authority's identifier is the
// approval that registered it, so a credential re-issue changes nothing
// an activation retry is matched by. It holds while the registration
// does, which the store reads again under the execution lock, so it is
// bounded by the decision's own deadline.
func (a lifecycleAuthorization) supervising(ctx context.Context, caller, botGRN, assignee grn.GRN, op bot.LifecycleOperation) (bot.Grant, error) {
	if op != bot.OperationActivate {
		return bot.Grant{}, errorx.New(errorx.KindPermissionDenied, "a supervisor's authority does not cover "+string(op))
	}
	registered, err := a.supervisors.GetSupervisor(ctx, caller)
	if errorx.IsKind(err, errorx.KindNotFound) {
		return bot.Grant{}, errorx.New(errorx.KindPermissionDenied, "the supervisor's registration is not current")
	}
	if err != nil {
		return bot.Grant{}, errorx.Wrap(err, "current registration", errorx.KindUnavailable)
	}
	if registered.Bot != botGRN || assignee != caller {
		return bot.Grant{}, errorx.New(errorx.KindPermissionDenied, "the supervisor does not hold this bot")
	}
	return bot.Grant{ID: "supervisor:" + registered.Enrollment.String(),
		ExpiresAt: a.now().Add(bot.LifecycleDeadline)}, nil
}

// delegated answers a hosted operator's authority: its current grant,
// covering op for the bot's assignee now.
func (a lifecycleAuthorization) delegated(ctx context.Context, orgGRN, caller, assignee grn.GRN, op bot.LifecycleOperation) (bot.Grant, error) {
	grant, err := a.grants.CurrentGrant(ctx, orgGRN, caller)
	if errorx.IsKind(err, errorx.KindNotFound) {
		return bot.Grant{}, errorx.New(errorx.KindPermissionDenied, "the caller holds no current delegation")
	}
	if err != nil {
		return bot.Grant{}, errorx.Wrap(err, "current delegation", errorx.KindUnavailable)
	}
	if !grant.Covers(operator.Operation(op), assignee, a.now()) {
		return bot.Grant{}, errorx.New(errorx.KindPermissionDenied, "the delegation does not cover "+string(op)+" for the bot's assignee")
	}
	return bot.Grant{ID: string(grant.ID), ExpiresAt: grant.ExpiresAt}, nil
}

// operationAuthorities reads a delegated operation authority back for
// the execution service (bot.OperationResolver), rechecked from
// current state by the operator domain.
type operationAuthorities struct{ service operator.AuthorityService }

func (o operationAuthorities) ResolveReference(ctx context.Context, audience grn.GRN, ref string) (*bot.OperationBinding, error) {
	b, err := o.service.Reference(ctx, audience, operator.OperationRef(ref))
	if err != nil {
		return nil, err
	}
	return bindingOf(b, time.Time{})
}

func (o operationAuthorities) ResolveHandoff(ctx context.Context, audience grn.GRN, authority string) (*bot.OperationBinding, error) {
	in, err := o.service.Introspect(ctx, audience, authority)
	if err != nil {
		return nil, err
	}
	return bindingOf(in.Binding, in.ExpiresAt)
}

// bindingOf renders an operator binding as the bot domain reads it.
// An assignment epoch garam did not write as a decimal binds no
// assignment this bot can be on.
func bindingOf(b operator.Binding, expiresAt time.Time) (*bot.OperationBinding, error) {
	out := &bot.OperationBinding{
		Ref: string(b.Ref), Kind: bot.OperationKind(b.Operation), Org: b.Org,
		Audience: b.Audience, Target: b.Target, RequestID: string(b.RequestID), ExpiresAt: expiresAt,
	}
	digest, err := hex.DecodeString(string(b.Digest))
	if err != nil || len(digest) != len(out.BodySHA256) {
		return nil, errorx.New(errorx.KindInternal, "stored body digest is not SHA-256")
	}
	copy(out.BodySHA256[:], digest)
	if b.RequestTarget != nil {
		out.RequestTarget = string(*b.RequestTarget)
	}
	if b.Destination != nil {
		out.Destination = *b.Destination
	}
	if b.Assignment != nil {
		epoch, err := strconv.Atoi(b.Assignment.Epoch)
		if err != nil {
			return nil, errorx.Wrap(err, "bound assignment epoch", errorx.KindInternal)
		}
		out.Assignee, out.Epoch = b.Assignment.Assignee, epoch
	}
	return out, nil
}
