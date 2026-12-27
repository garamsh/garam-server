package api

import (
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
)

// PolicyChecksPerMinute is how many checks one person is answered a
// minute (ADR-0438 item 7), in each replica.
const PolicyChecksPerMinute = 60

func newPolicyCheckLimiter() *operator.Limiter {
	return operator.NewLimiter(operator.LimiterConfig{
		Limit: PolicyChecksPerMinute, Window: time.Minute, MaxKeys: operator.TrackedClients,
	})
}

// CheckIamPolicy relays a check of a permit or a guardrail, which
// stores nothing.
func (s *Server) CheckIamPolicy(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	pw, ok := s.relayed(w, r, orgSlug, "")
	if !ok {
		return
	}
	if err := s.policyChecks.Check(pw.Writer.String()); err != nil {
		writeError(w, err)
		return
	}
	var req apigen.IamPolicyCheck
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	kind, draft, err := checkDraft(req)
	if err != nil {
		writeError(w, err)
		return
	}
	report, err := s.policyRelay.Check(r.Context(), pw.Writer, pw.Org, kind, draft)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, policyReportToAPI(report))
}

func checkDraft(in apigen.IamPolicyCheck) (policyrelay.Kind, policyrelay.Draft, error) {
	refuse := func(message string) (policyrelay.Kind, policyrelay.Draft, error) {
		return "", policyrelay.Draft{}, errorx.New(errorx.KindInvalidArgument, message)
	}
	kind := policyrelay.Kind(in.Kind)
	if kind != policyrelay.KindGuardrail && kind != policyrelay.KindPermit {
		return refuse("a guardrail or a permit is checked")
	}
	if (in.Text == nil) == (in.Choices == nil) {
		return refuse("a check carries text or choices, and not both")
	}
	if in.Text != nil {
		return kind, policyrelay.Draft{Text: in.Text}, nil
	}
	c := in.Choices
	// An absent list is not an empty one, which leaves its part open.
	if c.Who == nil || c.Actions == nil || c.Where == nil || c.When == nil {
		return refuse("choices carry who, actions, where and when")
	}
	choices := policyrelay.Choices{Actions: c.Actions}
	var err error
	if choices.Who, err = checkTargets(c.Who); err != nil {
		return "", policyrelay.Draft{}, err
	}
	if choices.Where, err = checkTargets(c.Where); err != nil {
		return "", policyrelay.Draft{}, err
	}
	for _, w := range c.When {
		choices.When = append(choices.When, policyrelay.Condition{Key: w.Key, Value: w.Value})
	}
	return kind, policyrelay.Draft{Choices: &choices}, nil
}

func checkTargets(in []apigen.IamPolicyTarget) ([]policyrelay.Target, error) {
	entity := func(e *apigen.IamPolicyEntity) *policyrelay.Entity {
		if e == nil {
			return nil
		}
		return &policyrelay.Entity{Type: e.Type, ID: e.Grn}
	}
	var out []policyrelay.Target
	for _, t := range in {
		target := policyrelay.Target{Entity: entity(t.Entity), Within: entity(t.Within)}
		if t.Kind != nil {
			target.Kind = *t.Kind
		}
		one := target.Entity != nil && target.Within == nil && t.Kind == nil
		many := target.Entity == nil && (target.Within != nil || target.Kind != "") &&
			(t.Kind == nil || *t.Kind != "")
		if !one && !many {
			return nil, errorx.New(errorx.KindInvalidArgument,
				"a choice is an entity, or all within one, all of a kind, or all of a kind within one")
		}
		out = append(out, target)
	}
	return out, nil
}

func policyReportToAPI(r policyrelay.Report) apigen.IamPolicyCheckResult {
	out := apigen.IamPolicyCheckResult{Problems: problemsToAPI(r.Problems)}
	if len(r.Problems) > 0 {
		return out
	}
	if r.Text != "" {
		out.Text = &r.Text
	}
	if r.Choices != nil {
		choices := choicesToAPI(*r.Choices)
		out.Choices = &choices
	}
	return out
}

func choicesToAPI(c policyrelay.Choices) apigen.IamPolicyChoices {
	out := apigen.IamPolicyChoices{
		Who:     targetsToAPI(c.Who),
		Actions: append([]string{}, c.Actions...),
		Where:   targetsToAPI(c.Where),
		When:    make([]apigen.IamPolicyCondition, len(c.When)),
	}
	for i, w := range c.When {
		out.When[i] = apigen.IamPolicyCondition{Key: w.Key, Value: w.Value}
	}
	return out
}

func problemsToAPI(in []policyrelay.Problem) []apigen.IamPolicyProblem {
	out := make([]apigen.IamPolicyProblem, len(in))
	for i, p := range in {
		out[i] = apigen.IamPolicyProblem{Message: p.Message}
		if p.Line > 0 {
			out[i].Line, out[i].Column = &p.Line, &p.Column
		}
	}
	return out
}

func targetsToAPI(in []policyrelay.Target) []apigen.IamPolicyTarget {
	entity := func(e *policyrelay.Entity) *apigen.IamPolicyEntity {
		if e == nil {
			return nil
		}
		return &apigen.IamPolicyEntity{Type: e.Type, Grn: e.ID}
	}
	out := make([]apigen.IamPolicyTarget, len(in))
	for i, t := range in {
		out[i] = apigen.IamPolicyTarget{Entity: entity(t.Entity), Within: entity(t.Within)}
		if t.Kind != "" {
			out[i].Kind = &t.Kind
		}
	}
	return out
}
