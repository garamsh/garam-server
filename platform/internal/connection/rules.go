package connection

import (
	"context"
	"slices"

	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// actionToolCall is the action a bot's use of a tool is decided as.
const actionToolCall = "iam:bot.tool-call"

// Evaluator decides questions of the organization's policy.
type Evaluator interface {
	Evaluations(ctx context.Context, qs []policydecision.Question) ([]policydecision.Decision, error)
}

// PolicyRules are the Rules of a policy service.
type PolicyRules struct{ Policy Evaluator }

// Allowed implements Rules.
func (p PolicyRules) Allowed(ctx context.Context, bot, owner grn.GRN, targets []string) (bool, error) {
	each, err := p.Each(ctx, bot, owner, targets)
	if err != nil {
		return false, err
	}
	return !slices.Contains(each, false), nil
}

// Each implements Rules. A bot with an owner is asked about as its
// owner's delegate, which the policy holds to both.
func (p PolicyRules) Each(ctx context.Context, bot, owner grn.GRN, targets []string) ([]bool, error) {
	questions := make([]policydecision.Question, len(targets))
	for i, target := range targets {
		q := policydecision.Question{Subject: bot, Action: actionToolCall, Resource: bot,
			Context: map[string]string{"tool": target}, Probe: policydecision.IsProbe(ctx)}
		if !owner.IsZero() {
			q.Subject, q.Actor = owner, bot
		}
		questions[i] = q
	}
	decisions, err := p.Policy.Evaluations(ctx, questions)
	if err != nil {
		return nil, errorx.Wrap(err, "policy decision", errorx.KindUnavailable)
	}
	if len(decisions) != len(questions) {
		return nil, errorx.New(errorx.KindUnavailable, "policy decision")
	}
	out := make([]bool, len(decisions))
	for i, d := range decisions {
		out[i] = d.Allowed
	}
	return out, nil
}
