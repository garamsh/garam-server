// Package policydecision asks the policy service for a decision
// (ADR-0146). Both serve api and serve machine call it.
package policydecision

import (
	"context"
	"errors"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Question is one thing the platform asks: may Subject perform Action
// on Resource. Probe states that the caller is deciding what to show,
// so a denial is not recorded as an attempt (ADR-0148 item 2). Current
// states that the answer must read the policies and facts as they are
// now, past the service's cache, which ADR-0146 item 12 reserves for
// the decisions whose earlier allow must not stand in for it.
// WithoutPermits states that the organization's permits are left out of
// the decision, as the write of a permit decides it (ADR-0175), which
// is how a question about writing one is answered. Actor is the bot
// acting for Subject, the `act.sub` of the token the question came
// with, and the zero GRN where none acts: the service then permits
// only what both Subject and Actor are permitted (ADR-0362 decision 6,
// ADR-0367).
type Question struct {
	Subject        grn.GRN
	Actor          grn.GRN
	Action         string
	Resource       grn.GRN
	Probe          bool
	Current        bool
	WithoutPermits bool
	// Context is what the action declares beside its parties, such as
	// the site `iam:bot.site-reach` is asked of (ADR-0248). Nil for an
	// action that declares none.
	Context map[string]string
	// AskedBefore is, for a divided action, the one the operation asked
	// before the division, which a policy version stored then is asked
	// by (ADR-0473 decision 18). Empty where the policy service's own
	// table says it.
	AskedBefore string
}

// WholePage is the context of a question about a page together with
// what is under it, as a move or a deletion of the page is: a share of
// the page alone answers it no (ADR-0381 decision 5). The actions on a
// document declare it.
func WholePage() map[string]string { return map[string]string{"reach": "under"} }

type probeKey struct{}

// AsProbe marks ctx as one a caller decides what to show in, so a check
// that runs beneath it on the way to asking the service asks as a probe
// (Question.Probe) without every layer between carrying the flag.
func AsProbe(ctx context.Context) context.Context {
	return context.WithValue(ctx, probeKey{}, true)
}

// IsProbe reports whether ctx was marked by AsProbe.
func IsProbe(ctx context.Context) bool {
	probe, _ := ctx.Value(probeKey{}).(bool)
	return probe
}

// Reason is one ground of a decision. PolicyID is empty when the
// service refused the question itself, and Error is empty unless a
// policy failed to evaluate or the question was refused.
type Reason struct {
	PolicyID string
	Error    string
}

// Reasons is a set: the service states no order.
type Reasons map[Reason]struct{}

// Decision is the service's answer to one question. A Decision that
// accompanies an error is the zero value, which denies.
type Decision struct {
	Allowed bool
	Reasons Reasons
	// ActorRefused says the service refused the question's Actor as
	// Evaluate's ErrActorNotSubjects does, so what was asked was not
	// decided.
	ActorRefused bool
}

// Refused reports a decision of a question the service refused, which
// carries a reason naming no policy. Such a question was not decided.
func (d Decision) Refused() bool {
	for r := range d.Reasons {
		if r.PolicyID == "" && r.Error != "" {
			return true
		}
	}
	return false
}

// ErrActorNotSubjects is the service's refusal of a question whose
// Actor is not a bot of its Subject: one that belongs to another, or
// one the service holds no more, as a cluster's bot whose declaration
// was deleted. One the
// service has not heard of yet is refused the same, which
// identity.Issuer.Undecided tells apart by garam's own records.
var ErrActorNotSubjects = errorx.New(errorx.KindPermissionDenied,
	"the bot does not act for the one its token names")

// Undecided is the error of a question err kept from being decided:
// [ErrActorNotSubjects] as it is, and any other as unavailable, never a
// permission denial the caller could read as the policy's answer.
func Undecided(err error) error {
	if errors.Is(err, ErrActorNotSubjects) {
		return ErrActorNotSubjects
	}
	return errorx.Wrap(err, "policy decision", errorx.KindUnavailable)
}

// Service asks the policy service for decisions. Evaluations answers
// one Decision per question, in order. Both fail closed: an error
// comes with a denying Decision, and a caller treats it as a denial.
// Evaluate answers [ErrActorNotSubjects] for an Actor that is not the
// Subject's; Evaluations denies that entry alone, ActorRefused.
type Service interface {
	Evaluate(ctx context.Context, q Question) (Decision, error)
	Evaluations(ctx context.Context, qs []Question) ([]Decision, error)
}
