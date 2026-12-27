package grpc

import (
	"context"
	"slices"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	feedgrpc "github.com/garamsh/garam-server/platform/internal/policyfeed/grpc"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Try asks the service what a policy it does not store would decide.
func (c *Client) Try(
	ctx context.Context, writer, orgGRN grn.GRN, trial policyrelay.Trial,
) (policyrelay.TrialResult, error) {
	who, err := subject(writer)
	if err != nil {
		return policyrelay.TrialResult{}, err
	}
	req := &policyv1.TryPolicyRequest{
		Writer: who, Org: orgGRN.String(), Text: trial.Text, Policy: trial.Policy,
		Subject:  &policyv1.Subject{Type: trial.Subject.Type, Id: trial.Subject.ID},
		Action:   &policyv1.Action{Name: trial.Action},
		Resource: &policyv1.Resource{Type: trial.Resource.Type, Id: trial.Resource.ID},
		Context:  trial.Context,
	}
	switch trial.Kind {
	case policyrelay.KindGuardrail:
		req.Kind = policyv1.PolicyKind_POLICY_KIND_GUARDRAIL
	case policyrelay.KindPermit:
		req.Kind = policyv1.PolicyKind_POLICY_KIND_PERMIT
	case policyrelay.KindRoleLink:
		return policyrelay.TrialResult{}, errorx.New(errorx.KindInvalidArgument, "a role link is not tried")
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	resp, err := c.client.TryPolicy(ctx, req)
	if err != nil {
		return policyrelay.TrialResult{}, relayed(err)
	}
	result := policyrelay.TrialResult{Needs: resp.GetNeeds()}
	for _, p := range resp.GetProblems() {
		result.Problems = append(result.Problems, policyrelay.Problem{
			Message: p.GetMessage(), Line: p.GetLine(), Column: p.GetColumn(),
		})
	}
	if len(result.Problems) > 0 || len(result.Needs) > 0 {
		return result, nil
	}
	if result.Now, err = triedOf(resp.GetNow()); err != nil {
		return policyrelay.TrialResult{}, err
	}
	if result.Applied, err = triedOf(resp.GetApplied()); err != nil {
		return policyrelay.TrialResult{}, err
	}
	if pair := resp.GetForOwner(); pair != nil {
		var owner policyrelay.TriedPair
		if owner.Now, err = triedOf(pair.GetNow()); err != nil {
			return policyrelay.TrialResult{}, err
		}
		if owner.Applied, err = triedOf(pair.GetApplied()); err != nil {
			return policyrelay.TrialResult{}, err
		}
		result.ForOwner = &owner
	}
	return result, nil
}

// triedOf refuses a decision of no value, which would read as a denial.
func triedOf(d policyv1.TrialDecision) (policyrelay.Tried, error) {
	switch d {
	case policyv1.TrialDecision_TRIAL_DECISION_ALLOW:
		return policyrelay.TriedAllow, nil
	case policyv1.TrialDecision_TRIAL_DECISION_DENY:
		return policyrelay.TriedDeny, nil
	case policyv1.TrialDecision_TRIAL_DECISION_UNKNOWN:
		return policyrelay.TriedUnknown, nil
	case policyv1.TrialDecision_TRIAL_DECISION_UNSPECIFIED:
	}
	return "", errorx.New(errorx.KindInternal, "policy service answered a trial with no decision")
}

// Test asks the service what a subject is allowed on a resource.
func (c *Client) Test(
	ctx context.Context, writer, orgGRN grn.GRN, test policyrelay.PermissionTest,
) (policyrelay.PermissionResult, error) {
	who, err := subject(writer)
	if err != nil {
		return policyrelay.PermissionResult{}, err
	}
	req := &policyv1.TestPermissionsRequest{
		Writer: who, Org: orgGRN.String(),
		Subject:  &policyv1.Subject{Type: test.Subject.Type, Id: test.Subject.ID},
		Resource: &policyv1.Resource{Type: test.Resource.Type, Id: test.Resource.ID},
		Context:  test.Context,
	}
	for _, name := range test.Actions {
		req.Actions = append(req.Actions, &policyv1.Action{Name: name})
	}
	if d := test.Draft; d != nil {
		draft := &policyv1.PermissionDraft{Text: d.Text, Policy: d.Policy}
		switch d.Kind {
		case policyrelay.KindGuardrail:
			draft.Kind = policyv1.PolicyKind_POLICY_KIND_GUARDRAIL
		case policyrelay.KindPermit:
			draft.Kind = policyv1.PolicyKind_POLICY_KIND_PERMIT
		case policyrelay.KindRoleLink:
			return policyrelay.PermissionResult{}, errorx.New(errorx.KindInvalidArgument, "a role link is not tried")
		}
		req.Draft = draft
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	resp, err := c.client.TestPermissions(ctx, req)
	if err != nil {
		return policyrelay.PermissionResult{}, relayed(err)
	}
	var result policyrelay.PermissionResult
	for _, p := range resp.GetProblems() {
		result.Problems = append(result.Problems, policyrelay.Problem{
			Message: p.GetMessage(), Line: p.GetLine(), Column: p.GetColumn(),
		})
	}
	if len(result.Problems) > 0 {
		return result, nil
	}
	answers := resp.GetAnswers()
	if !slices.EqualFunc(answers, test.Actions, func(a *policyv1.PermissionAnswer, action string) bool {
		return a.GetAction() == action
	}) {
		return policyrelay.PermissionResult{}, errorx.New(errorx.KindInternal,
			"the policy service did not answer the actions asked about")
	}
	for _, a := range answers {
		answer, err := answerOf(a, test.Draft != nil)
		if err != nil {
			return policyrelay.PermissionResult{}, err
		}
		result.Answers = append(result.Answers, answer)
	}
	return result, nil
}

// answerOf reads one action's answer. drafted says whether a draft was
// asked about, without which nothing is decided with one in force.
func answerOf(a *policyv1.PermissionAnswer, drafted bool) (policyrelay.PermissionAnswer, error) {
	answer := policyrelay.PermissionAnswer{Action: a.GetAction(), Needs: a.GetNeeds()}
	if len(answer.Needs) > 0 {
		return answer, nil
	}
	var err error
	if answer.Now, err = triedOf(a.GetNow()); err != nil {
		return policyrelay.PermissionAnswer{}, err
	}
	if drafted {
		if answer.Applied, err = triedOf(a.GetApplied()); err != nil {
			return policyrelay.PermissionAnswer{}, err
		}
	}
	if pair := a.GetForOwner(); pair != nil {
		var owner policyrelay.TriedPair
		if owner.Now, err = triedOf(pair.GetNow()); err != nil {
			return policyrelay.PermissionAnswer{}, err
		}
		if drafted {
			if owner.Applied, err = triedOf(pair.GetApplied()); err != nil {
				return policyrelay.PermissionAnswer{}, err
			}
		}
		answer.ForOwner = &owner
	}
	if d := a.GetDeciding(); d != nil {
		deciding := make([]policyrelay.DecidingPolicy, len(d.GetPolicies()))
		for i, p := range d.GetPolicies() {
			id := p.GetId()
			if g, err := grn.Parse(id); err == nil {
				id = g.Identifier
			}
			deciding[i] = policyrelay.DecidingPolicy{ID: id, Name: p.GetName()}
		}
		answer.Deciding = &deciding
	}
	return answer, nil
}
