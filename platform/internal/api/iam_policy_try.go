package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// TryIamPolicy relays a trial of a permit or a guardrail that is not
// stored. It draws on the person's bound of checks, refused ones too
// (ADR-0430).
func (s *Server) TryIamPolicy(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	pw, ok := s.relayed(w, r, orgSlug, "")
	if !ok {
		return
	}
	if err := s.policyChecks.Check(pw.Writer.String()); err != nil {
		writeError(w, err)
		return
	}
	var req apigen.IamPolicyTrial
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	trial, err := trialOf(pw.Org, req)
	if err != nil {
		writeError(w, err)
		return
	}
	result, err := s.policyRelay.Try(r.Context(), pw.Writer, pw.Org, trial)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, trialResultToAPI(result))
}

func trialOf(org grn.GRN, in apigen.IamPolicyTrial) (policyrelay.Trial, error) {
	kind := policyrelay.Kind(in.Kind)
	if kind != policyrelay.KindGuardrail && kind != policyrelay.KindPermit {
		return policyrelay.Trial{}, errorx.New(errorx.KindInvalidArgument, "a guardrail or a permit is tried")
	}
	trial := policyrelay.Trial{
		Kind: kind, Text: in.Text, Action: in.Action,
		Subject:  policyrelay.Entity{Type: in.Subject.Type, ID: in.Subject.Grn},
		Resource: policyrelay.Entity{Type: in.Resource.Type, ID: in.Resource.Grn},
	}
	if in.Policy != nil {
		trial.Policy = grn.New(org.Identifier, "policy", *in.Policy).String()
	}
	if in.Context != nil {
		trial.Context = *in.Context
	}
	return trial, nil
}

func trialResultToAPI(r policyrelay.TrialResult) apigen.IamPolicyTrialResult {
	out := apigen.IamPolicyTrialResult{
		Problems: problemsToAPI(r.Problems),
		Needs:    append([]string{}, r.Needs...),
	}
	if r.Now != "" {
		now := apigen.IamPolicyTrialDecision(r.Now)
		out.Now = &now
	}
	if r.Applied != "" {
		applied := apigen.IamPolicyTrialDecision(r.Applied)
		out.Applied = &applied
	}
	if r.ForOwner != nil {
		out.ForOwner = &apigen.IamPolicyTrialPair{
			Now:     apigen.IamPolicyTrialDecision(r.ForOwner.Now),
			Applied: apigen.IamPolicyTrialDecision(r.ForOwner.Applied),
		}
	}
	return out
}
