package api

import (
	"context"
	"slices"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/grn"
)

// partsTried is partsAsked for a trial or a test, which names its
// resource by the schema's type.
func partsTried(action, resourceType string) []string {
	kinds := map[string]apigen.PermissionResourceType{
		"Iam::Team": kindGroup, "Iam::Project": kindProject, "Iam::Policy": kindPolicy,
	}
	var resource *apigen.PermissionResource
	if kind, ok := kinds[resourceType]; ok {
		resource = &apigen.PermissionResource{Type: kind}
	}
	return partsAsked(action, resource)
}

// mergeTried is one decision of several: a denial stands over an
// unknown, and either over an allow. Empty is nothing decided.
func mergeTried(a, b policyrelay.Tried) policyrelay.Tried {
	for _, stands := range []policyrelay.Tried{policyrelay.TriedDeny, policyrelay.TriedUnknown} {
		if a == stands || b == stands {
			return stands
		}
	}
	if a == "" {
		return b
	}
	return a
}

// mergeOwner is what is decided for a bot acting for its owner across
// two answers, and nil where that is what is decided of the bot.
func mergeOwner(
	a, b *policyrelay.TriedPair, aBot, bBot, merged policyrelay.TriedPair,
) *policyrelay.TriedPair {
	if a == nil && b == nil {
		return nil
	}
	if a == nil {
		a = &aBot
	}
	if b == nil {
		b = &bBot
	}
	out := policyrelay.TriedPair{
		Now: mergeTried(a.Now, b.Now), Applied: mergeTried(a.Applied, b.Applied),
	}
	if out == merged {
		return nil
	}
	return &out
}

func union[T comparable](a, b []T) []T {
	for _, item := range b {
		if !slices.Contains(a, item) {
			a = append(a, item)
		}
	}
	return a
}

// tryParts tries each part of the action the trial names (ADR-0473
// decision 18), and answers them as one: what holds the old name is
// what holds every part.
func (s *Server) tryParts(
	ctx context.Context, writer, org grn.GRN, trial policyrelay.Trial,
) (policyrelay.TrialResult, error) {
	var out policyrelay.TrialResult
	for i, part := range partsTried(trial.Action, trial.Resource.Type) {
		asked := trial
		asked.Action = part
		result, err := s.policyRelay.Try(ctx, writer, org, asked)
		if err != nil {
			return policyrelay.TrialResult{}, err
		}
		if i == 0 {
			out = result
			continue
		}
		merged := policyrelay.TriedPair{
			Now: mergeTried(out.Now, result.Now), Applied: mergeTried(out.Applied, result.Applied),
		}
		out.ForOwner = mergeOwner(out.ForOwner, result.ForOwner,
			policyrelay.TriedPair{Now: out.Now, Applied: out.Applied},
			policyrelay.TriedPair{Now: result.Now, Applied: result.Applied}, merged)
		out.Now, out.Applied = merged.Now, merged.Applied
		out.Needs = union(out.Needs, result.Needs)
		out.Problems = union(out.Problems, result.Problems)
	}
	return out, nil
}

// testParts tests each part of each action named, as tryParts tries
// one, and answers under the names asked.
func (s *Server) testParts(
	ctx context.Context, writer, org grn.GRN, test policyrelay.PermissionTest,
) (policyrelay.PermissionResult, error) {
	divided := slices.ContainsFunc(test.Actions, func(action string) bool {
		return !slices.Equal(partsTried(action, test.Resource.Type), []string{action})
	})
	if !divided {
		return s.policyRelay.Test(ctx, writer, org, test)
	}
	var asked []string
	for _, action := range test.Actions {
		asked = union(asked, partsTried(action, test.Resource.Type))
	}
	answers := map[string]policyrelay.PermissionAnswer{}
	var out policyrelay.PermissionResult
	for chunk := range slices.Chunk(asked, policyrelay.MaxTestActions) {
		part := test
		part.Actions = chunk
		result, err := s.policyRelay.Test(ctx, writer, org, part)
		if err != nil {
			return policyrelay.PermissionResult{}, err
		}
		out.Problems = union(out.Problems, result.Problems)
		for _, answer := range result.Answers {
			answers[answer.Action] = answer
		}
	}
	if len(out.Problems) > 0 {
		return out, nil
	}
	for _, action := range test.Actions {
		var merged policyrelay.PermissionAnswer
		for i, part := range partsTried(action, test.Resource.Type) {
			answer := answers[part]
			if i == 0 {
				merged = answer
				continue
			}
			merged = mergeAnswer(merged, answer)
		}
		merged.Action = action
		out.Answers = append(out.Answers, merged)
	}
	return out, nil
}

func mergeAnswer(a, b policyrelay.PermissionAnswer) policyrelay.PermissionAnswer {
	merged := policyrelay.TriedPair{
		Now: mergeTried(a.Now, b.Now), Applied: mergeTried(a.Applied, b.Applied),
	}
	out := a
	out.ForOwner = mergeOwner(a.ForOwner, b.ForOwner,
		policyrelay.TriedPair{Now: a.Now, Applied: a.Applied},
		policyrelay.TriedPair{Now: b.Now, Applied: b.Applied}, merged)
	out.Now, out.Applied = merged.Now, merged.Applied
	out.Needs = union(slices.Clone(a.Needs), b.Needs)
	// What the answer rests on is told only where every part's is.
	out.Deciding = nil
	if a.Deciding != nil && b.Deciding != nil {
		deciding := union(slices.Clone(*a.Deciding), *b.Deciding)
		out.Deciding = &deciding
	}
	return out
}
