// Package grpc asks the policy service for decisions over its gRPC
// API, as the caller the connection's token names (ADR-0138).
package grpc

import (
	"context"
	"fmt"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	feedgrpc "github.com/garamsh/garam-server/platform/internal/policyfeed/grpc"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Client implements policydecision.Service over a policy service
// client. Dial in policyfeed/grpc gives the connection its token,
// whose subject is the caller `platform`.
type Client struct {
	client policyv1.PolicyServiceClient
}

// Compile-time check that Client satisfies policydecision.Service.
var _ policydecision.Service = (*Client)(nil)

// New constructs a client over client.
func New(client policyv1.PolicyServiceClient) *Client {
	return &Client{client: client}
}

// Evaluate asks one question.
func (c *Client) Evaluate(
	ctx context.Context, q policydecision.Question,
) (policydecision.Decision, error) {
	resp, err := c.evaluate(ctx, q)
	switch {
	case err == nil:
		return decision(resp), nil
	case refusedFor(err, principalNotApplicable):
		return policydecision.Decision{Reasons: policydecision.Reasons{}}, nil
	case refusedFor(err, actorNotSubjects):
		return policydecision.Decision{}, policydecision.ErrActorNotSubjects
	case errorx.KindOf(err) != errorx.KindUnknown:
		// The question named no entity type: it was never asked.
		return policydecision.Decision{}, err
	default:
		return policydecision.Decision{}, wrapCall(err, "Evaluate")
	}
}

// evaluate asks one question and returns the service's answer or its
// refusal as the status it came in, which carries the cause.
func (c *Client) evaluate(
	ctx context.Context, q policydecision.Question,
) (*policyv1.EvaluateResponse, error) {
	subject, resource, err := parties(q)
	if err != nil {
		return nil, err
	}
	actor, err := actorOf(q.Actor)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	return c.client.Evaluate(ctx, &policyv1.EvaluateRequest{
		Subject:  subject,
		Action:   &policyv1.Action{Name: q.Action},
		Resource: resource,
		Context:  contextOf(q.Context),
		Probe:    q.Probe,
		Read:     readOf(q.Current),
		// Without permits is the question's own.
		WithoutPermits: q.WithoutPermits,
		Actor:          actor,
	})
}

// actorType is the one kind of actor the service reads.
const actorType = "bot"

// actorOf is the actor a question names, nil where none acts. The
// platform names the bot itself, so no issuer is stated.
func actorOf(bot grn.GRN) (*policyv1.Actor, error) {
	if bot.IsZero() {
		return nil, nil
	}
	if err := bot.Validate(); err != nil {
		return nil, errorx.Wrap(err, "policy question names no actor GRN", errorx.KindInvalidArgument)
	}
	return &policyv1.Actor{Type: actorType, Id: bot.String()}, nil
}

// contextOf is the context a question states, nil where it states none.
func contextOf(context map[string]string) *structpb.Struct {
	if len(context) == 0 {
		return nil
	}
	fields := make(map[string]*structpb.Value, len(context))
	for name, value := range context {
		fields[name] = structpb.NewStringValue(value)
	}
	return &structpb.Struct{Fields: fields}
}

// readOf is the read a question states: current when it asks for it,
// and unspecified otherwise, which the service reads as its default.
func readOf(current bool) policyv1.Read {
	if current {
		return policyv1.Read_READ_CURRENT
	}
	return policyv1.Read_READ_UNSPECIFIED
}

// Evaluations asks the questions in one call. Each carries its own
// probe and its own without-permits, so a mixed batch states each as
// its caller does. The read is the request's alone, so a batch in
// which any question asks for current is read current throughout.
func (c *Client) Evaluations(
	ctx context.Context, qs []policydecision.Question,
) ([]policydecision.Decision, error) {
	if len(qs) == 0 {
		return nil, errorx.New(errorx.KindInvalidArgument, "no question to ask")
	}
	asked := make([]*policyv1.Evaluation, len(qs))
	current := false
	for i, q := range qs {
		current = current || q.Current
		subject, resource, err := parties(q)
		if err != nil {
			return nil, err
		}
		actor, err := actorOf(q.Actor)
		if err != nil {
			return nil, err
		}
		probe, withoutPermits := q.Probe, q.WithoutPermits
		asked[i] = &policyv1.Evaluation{
			Subject:        subject,
			Action:         &policyv1.Action{Name: q.Action},
			Resource:       resource,
			Context:        contextOf(q.Context),
			Probe:          &probe,
			WithoutPermits: &withoutPermits,
			Actor:          actor,
		}
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	resp, err := c.client.Evaluations(ctx, &policyv1.EvaluationsRequest{
		Evaluations: asked, Read: readOf(current),
	})
	if err != nil {
		return nil, wrapCall(err, "Evaluations")
	}
	if len(resp.GetEvaluations()) != len(qs) {
		return nil, errorx.New(errorx.KindInternal, fmt.Sprintf(
			"policy service answered %d of %d questions", len(resp.GetEvaluations()), len(qs)))
	}
	out := make([]policydecision.Decision, len(qs))
	// Whose actor was refused is refused of every question alike.
	strangers := map[[2]grn.GRN]bool{}
	for i, r := range resp.GetEvaluations() {
		out[i] = decision(r)
		if !refused(out[i]) {
			continue
		}
		who := [2]grn.GRN{qs[i].Subject, qs[i].Actor}
		if strangers[who] {
			out[i].ActorRefused = true
			continue
		}
		// A refused entry names no cause, only a text, so the cause is
		// read from the refusal of the same question asked alone
		// (ADR-0167).
		alone, err := c.evaluate(ctx, qs[i])
		switch {
		case err == nil:
			// What the batch was refused for has passed, as a bot the
			// service heard of since.
			out[i] = decision(alone)
		case refusedFor(err, actorNotSubjects):
			strangers[who], out[i].ActorRefused = true, true
		case refusedFor(err, principalNotApplicable):
			out[i] = policydecision.Decision{Reasons: policydecision.Reasons{}}
		case status.Code(err) == codes.InvalidArgument:
			// Refused for another cause: the entry stays as the batch
			// gave it.
		default:
			return nil, wrapCall(err, "Evaluate")
		}
	}
	return out, nil
}

// refused reports a decision of a question the service refused, which
// carries a reason naming no policy.
func refused(d policydecision.Decision) bool {
	for r := range d.Reasons {
		if r.PolicyID == "" && r.Error != "" {
			return true
		}
	}
	return false
}

// The causes the service names a refusal by, in causeDomain:
// principalNotApplicable is a question whose principal type the action
// does not apply to (ADR-0167), and actorNotSubjects one whose actor is
// not its subject's bot.
const (
	principalNotApplicable = "PRINCIPAL_NOT_APPLICABLE"
	actorNotSubjects       = "ACTOR_NOT_SUBJECTS"
	causeDomain            = "garam.policy.v1"
)

// refusedFor reports whether err is a refusal that names cause in an
// ErrorInfo detail. A refusal that names no cause, or another, is not.
func refusedFor(err error, cause string) bool {
	st, ok := status.FromError(err)
	if !ok || st.Code() != codes.InvalidArgument {
		return false
	}
	for _, d := range st.Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok &&
			info.GetReason() == cause && info.GetDomain() == causeDomain {
			return true
		}
	}
	return false
}

// parties names the subject and the resource as the entity types their
// GRNs' services declare.
func parties(q policydecision.Question) (*policyv1.Subject, *policyv1.Resource, error) {
	subject, err := entity(q.Subject)
	if err != nil {
		return nil, nil, err
	}
	resource, err := entity(q.Resource)
	if err != nil {
		return nil, nil, err
	}
	return &policyv1.Subject{Type: subject, Id: q.Subject.String()},
		&policyv1.Resource{Type: resource, Id: q.Resource.String()}, nil
}

func entity(g grn.GRN) (string, error) {
	if err := g.Validate(); err != nil {
		return "", errorx.Wrap(err, "policy question names no GRN", errorx.KindInvalidArgument)
	}
	info, ok := grn.Types(g.Service)[g.ServiceType]
	if !ok {
		return "", errorx.New(errorx.KindInvalidArgument,
			"no entity type for "+g.Service+" "+g.ServiceType)
	}
	return info.Entity, nil
}

func decision(r *policyv1.EvaluateResponse) policydecision.Decision {
	reasons := policydecision.Reasons{}
	for _, x := range r.GetContext().GetReasons() {
		reasons[policydecision.Reason{PolicyID: x.GetPolicyId(), Error: x.GetError()}] = struct{}{}
	}
	return policydecision.Decision{Allowed: r.GetDecision(), Reasons: reasons}
}

// wrapCall names a failed call by the kind its status says. A service
// that cannot be reached is unavailable, which a caller reads as a
// denial and not as an answer.
func wrapCall(err error, method string) error {
	kind := errorx.KindInternal
	switch status.Code(err) {
	case codes.Unavailable:
		kind = errorx.KindUnavailable
	case codes.DeadlineExceeded:
		kind = errorx.KindDeadlineExceeded
	case codes.Canceled:
		kind = errorx.KindCanceled
	case codes.Unauthenticated, codes.PermissionDenied:
		kind = errorx.KindPermissionDenied
	case codes.InvalidArgument:
		kind = errorx.KindInvalidArgument
	}
	return errorx.Wrap(err, "policy service "+method, kind)
}
