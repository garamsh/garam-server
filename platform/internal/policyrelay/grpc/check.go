package grpc

import (
	"context"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	feedgrpc "github.com/garamsh/garam-server/platform/internal/policyfeed/grpc"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Check asks the service what a save of the draft would refuse.
func (c *Client) Check(
	ctx context.Context, writer, orgGRN grn.GRN, kind policyrelay.Kind, draft policyrelay.Draft,
) (policyrelay.Report, error) {
	who, err := subject(writer)
	if err != nil {
		return policyrelay.Report{}, err
	}
	req := &policyv1.CheckPolicyRequest{Writer: who, Org: orgGRN.String()}
	switch kind {
	case policyrelay.KindGuardrail:
		req.Kind = policyv1.PolicyKind_POLICY_KIND_GUARDRAIL
	case policyrelay.KindPermit:
		req.Kind = policyv1.PolicyKind_POLICY_KIND_PERMIT
	case policyrelay.KindRoleLink:
		return policyrelay.Report{}, errorx.New(errorx.KindInvalidArgument, "a role link is not checked")
	}
	switch {
	case draft.Text != nil:
		req.Draft = &policyv1.CheckPolicyRequest_Text{Text: *draft.Text}
	case draft.Choices != nil:
		req.Draft = &policyv1.CheckPolicyRequest_Choices{Choices: protoChoices(*draft.Choices)}
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	resp, err := c.client.CheckPolicy(ctx, req)
	if err != nil {
		return policyrelay.Report{}, relayed(err)
	}
	report := policyrelay.Report{Text: resp.GetText()}
	for _, p := range resp.GetProblems() {
		report.Problems = append(report.Problems, policyrelay.Problem{
			Message: p.GetMessage(), Line: p.GetLine(), Column: p.GetColumn(),
		})
	}
	if pb := resp.GetChoices(); pb != nil {
		choices, err := choicesOf(pb)
		if err != nil {
			return policyrelay.Report{}, err
		}
		report.Choices = &choices
	}
	return report, nil
}

func protoChoices(in policyrelay.Choices) *policyv1.PolicyChoices {
	out := &policyv1.PolicyChoices{Actions: in.Actions}
	for _, t := range in.Who {
		out.Who = append(out.Who, protoTarget(t))
	}
	for _, t := range in.Where {
		out.Where = append(out.Where, protoTarget(t))
	}
	for _, c := range in.When {
		out.When = append(out.When, &policyv1.PolicyCondition{Key: c.Key, Value: c.Value})
	}
	return out
}

func protoTarget(t policyrelay.Target) *policyv1.PolicyTarget {
	ref := func(e *policyrelay.Entity) *policyv1.EntityRef {
		return &policyv1.EntityRef{Type: e.Type, Id: e.ID}
	}
	switch {
	case t.Entity != nil:
		return &policyv1.PolicyTarget{Target: &policyv1.PolicyTarget_Entity{Entity: ref(t.Entity)}}
	case t.Kind != "" && t.Within != nil:
		return &policyv1.PolicyTarget{Target: &policyv1.PolicyTarget_KindWithin{
			KindWithin: &policyv1.KindWithin{Kind: t.Kind, Within: ref(t.Within)},
		}}
	case t.Within != nil:
		return &policyv1.PolicyTarget{Target: &policyv1.PolicyTarget_Within{Within: ref(t.Within)}}
	}
	return &policyv1.PolicyTarget{Target: &policyv1.PolicyTarget_Kind{Kind: t.Kind}}
}

func choicesOf(pb *policyv1.PolicyChoices) (policyrelay.Choices, error) {
	out := policyrelay.Choices{Actions: pb.GetActions()}
	for _, t := range pb.GetWho() {
		target, err := targetOf(t)
		if err != nil {
			return policyrelay.Choices{}, err
		}
		out.Who = append(out.Who, target)
	}
	for _, t := range pb.GetWhere() {
		target, err := targetOf(t)
		if err != nil {
			return policyrelay.Choices{}, err
		}
		out.Where = append(out.Where, target)
	}
	for _, c := range pb.GetWhen() {
		out.When = append(out.When, policyrelay.Condition{Key: c.GetKey(), Value: c.GetValue()})
	}
	return out, nil
}

// targetOf refuses a target of no form, since dropping one would answer
// a narrower list than the policy says, or an open one.
func targetOf(pb *policyv1.PolicyTarget) (policyrelay.Target, error) {
	ref := func(e *policyv1.EntityRef) *policyrelay.Entity {
		return &policyrelay.Entity{Type: e.GetType(), ID: e.GetId()}
	}
	switch t := pb.GetTarget().(type) {
	case *policyv1.PolicyTarget_Entity:
		return policyrelay.Target{Entity: ref(t.Entity)}, nil
	case *policyv1.PolicyTarget_Within:
		return policyrelay.Target{Within: ref(t.Within)}, nil
	case *policyv1.PolicyTarget_Kind:
		return policyrelay.Target{Kind: t.Kind}, nil
	case *policyv1.PolicyTarget_KindWithin:
		return policyrelay.Target{Kind: t.KindWithin.GetKind(), Within: ref(t.KindWithin.GetWithin())}, nil
	}
	return policyrelay.Target{}, errorx.New(errorx.KindInternal, "policy service answered a choice of no form")
}
