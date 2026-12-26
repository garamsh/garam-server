package grpc_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	relaygrpc "github.com/garamsh/garam-server/platform/internal/policyrelay/grpc"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// trying answers a trial with the answer it holds, and keeps the
// request.
type trying struct {
	policyv1.PolicyServiceClient
	answer *policyv1.TryPolicyResponse
	in     *[]*policyv1.TryPolicyRequest
}

func (s trying) TryPolicy(
	_ context.Context, in *policyv1.TryPolicyRequest, _ ...grpc.CallOption,
) (*policyv1.TryPolicyResponse, error) {
	*s.in = append(*s.in, in)
	return s.answer, nil
}

func TestClient_Try_CarriesTheQuestionAndBothDecisions(t *testing.T) {
	writer, org := grn.New("root", "user", "ada"), grn.New("acme", "org", "acme")
	var in []*policyv1.TryPolicyRequest
	client := relaygrpc.New(trying{in: &in, answer: &policyv1.TryPolicyResponse{
		Now:     policyv1.TrialDecision_TRIAL_DECISION_DENY,
		Applied: policyv1.TrialDecision_TRIAL_DECISION_UNKNOWN,
	}})

	got, err := client.Try(t.Context(), writer, org, policyrelay.Trial{
		Kind: policyrelay.KindPermit, Text: "permit", Policy: "grn:acme/iam/policy/p",
		Subject:  policyrelay.Entity{Type: "Iam::User", ID: writer.String()},
		Action:   "iam:bot.tool-call",
		Resource: policyrelay.Entity{Type: "Iam::Bot", ID: "grn:acme/iam/bot/b"},
		Context:  map[string]string{"tool": "shell"},
	})

	require.NoError(t, err)
	assert.Equal(t, policyrelay.TrialResult{Now: policyrelay.TriedDeny, Applied: policyrelay.TriedUnknown}, got)
	require.Len(t, in, 1)
	assert.Equal(t, org.String(), in[0].GetOrg())
	assert.Equal(t, writer.String(), in[0].GetWriter().GetId())
	assert.Equal(t, policyv1.PolicyKind_POLICY_KIND_PERMIT, in[0].GetKind())
	assert.Equal(t, "grn:acme/iam/policy/p", in[0].GetPolicy())
	assert.Equal(t, "Iam::Bot", in[0].GetResource().GetType())
	assert.Equal(t, map[string]string{"tool": "shell"}, in[0].GetContext())
}

func TestClient_Try_RefusesAnAnswerWithNoDecision(t *testing.T) {
	var in []*policyv1.TryPolicyRequest
	client := relaygrpc.New(trying{in: &in, answer: &policyv1.TryPolicyResponse{}})

	_, err := client.Try(t.Context(), grn.New("root", "user", "ada"), grn.New("acme", "org", "acme"),
		policyrelay.Trial{Kind: policyrelay.KindGuardrail})

	assert.Equal(t, errorx.KindInternal, errorx.KindOf(err))
}

func TestClient_Try_CarriesWhatIsDecidedForABotsOwner(t *testing.T) {
	var in []*policyv1.TryPolicyRequest
	client := relaygrpc.New(trying{in: &in, answer: &policyv1.TryPolicyResponse{
		Now:     policyv1.TrialDecision_TRIAL_DECISION_ALLOW,
		Applied: policyv1.TrialDecision_TRIAL_DECISION_ALLOW,
		ForOwner: &policyv1.TrialPair{
			Now:     policyv1.TrialDecision_TRIAL_DECISION_ALLOW,
			Applied: policyv1.TrialDecision_TRIAL_DECISION_DENY,
		},
	}})

	got, err := client.Try(t.Context(), grn.New("root", "user", "ada"), grn.New("acme", "org", "acme"),
		policyrelay.Trial{Kind: policyrelay.KindGuardrail})

	require.NoError(t, err)
	assert.Equal(t, &policyrelay.TriedPair{Now: policyrelay.TriedAllow, Applied: policyrelay.TriedDeny}, got.ForOwner)
}
