package api

import (
	"net/http"
	"strconv"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// TestPermissions relays a question of what a subject is allowed. Each
// action draws one on the person's bound of checks, refused ones too:
// an answer tells as much as a trial does, once an action.
func (s *Server) TestPermissions(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	pw, ok := s.relayed(w, r, orgSlug, "")
	if !ok {
		return
	}
	// The first is drawn before the body is read, so a request that
	// cannot be read costs one.
	if err := s.policyChecks.Check(pw.Writer.String()); err != nil {
		writeError(w, err)
		return
	}
	var req apigen.IamPermissionTest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	test, err := permissionTestOf(pw.Org, req)
	if err != nil {
		writeError(w, err)
		return
	}
	for range len(test.Actions) - 1 {
		if err := s.policyChecks.Check(pw.Writer.String()); err != nil {
			writeError(w, err)
			return
		}
	}
	result, err := s.policyRelay.Test(r.Context(), pw.Writer, pw.Org, test)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, permissionResultToAPI(result))
}

func permissionTestOf(org grn.GRN, in apigen.IamPermissionTest) (policyrelay.PermissionTest, error) {
	if len(in.Actions) == 0 || len(in.Actions) > policyrelay.MaxTestActions {
		return policyrelay.PermissionTest{}, errorx.New(errorx.KindInvalidArgument,
			"a test asks about 1 to "+strconv.Itoa(policyrelay.MaxTestActions)+" actions")
	}
	test := policyrelay.PermissionTest{
		Subject:  policyrelay.Entity{Type: in.Subject.Type, ID: in.Subject.Grn},
		Resource: policyrelay.Entity{Type: in.Resource.Type, ID: in.Resource.Grn},
		Actions:  in.Actions,
	}
	if in.Context != nil {
		test.Context = *in.Context
	}
	if d := in.Draft; d != nil {
		kind := policyrelay.Kind(d.Kind)
		if kind != policyrelay.KindGuardrail && kind != policyrelay.KindPermit {
			return policyrelay.PermissionTest{}, errorx.New(errorx.KindInvalidArgument, "a guardrail or a permit is tried")
		}
		test.Draft = &policyrelay.PermissionDraft{Kind: kind, Text: d.Text}
		if d.Policy != nil {
			test.Draft.Policy = grn.New(org.Identifier, "policy", *d.Policy).String()
		}
	}
	return test, nil
}

func permissionResultToAPI(r policyrelay.PermissionResult) apigen.IamPermissionTestResult {
	out := apigen.IamPermissionTestResult{
		Problems: problemsToAPI(r.Problems),
		Results:  make([]apigen.IamPermissionTestAnswer, len(r.Answers)),
	}
	for i, a := range r.Answers {
		answer := apigen.IamPermissionTestAnswer{
			Action: a.Action, Needs: append([]string{}, a.Needs...),
			Now: triedToAPI(a.Now), Applied: triedToAPI(a.Applied),
		}
		if a.ForOwner != nil {
			answer.ForOwner = &apigen.IamPermissionTestOwner{
				Now:     apigen.IamPolicyTrialDecision(a.ForOwner.Now),
				Applied: triedToAPI(a.ForOwner.Applied),
			}
		}
		if a.Deciding != nil {
			policies := make([]apigen.IamPermissionTestPolicy, len(*a.Deciding))
			for j, p := range *a.Deciding {
				policies[j] = apigen.IamPermissionTestPolicy{Id: p.ID}
				if p.Name != "" {
					policies[j].Name = &p.Name
				}
			}
			answer.Policies = &policies
		}
		out.Results[i] = answer
	}
	return out
}

// triedToAPI is nil where nothing was decided.
func triedToAPI(t policyrelay.Tried) *apigen.IamPolicyTrialDecision {
	if t == "" {
		return nil
	}
	d := apigen.IamPolicyTrialDecision(t)
	return &d
}
