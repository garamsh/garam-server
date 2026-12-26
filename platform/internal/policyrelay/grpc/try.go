package grpc

import (
	"context"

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
