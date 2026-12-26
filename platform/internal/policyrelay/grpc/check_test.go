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

// echoing answers a check with the choices it was sent, or with the
// answer it holds, and keeps the request.
type echoing struct {
	policyv1.PolicyServiceClient
	answer *policyv1.CheckPolicyResponse
	in     *[]*policyv1.CheckPolicyRequest
}

func (e echoing) CheckPolicy(
	_ context.Context, in *policyv1.CheckPolicyRequest, _ ...grpc.CallOption,
) (*policyv1.CheckPolicyResponse, error) {
	*e.in = append(*e.in, in)
	if e.answer != nil {
		return e.answer, nil
	}
	return &policyv1.CheckPolicyResponse{Choices: in.GetChoices(), Text: "written"}, nil
}

func TestClient_Check_CarriesEveryFormOfChoiceBothWays(t *testing.T) {
	writer, org := grn.New("root", "user", "ada"), grn.New("acme", "org", "acme")
	entity := policyrelay.Entity{Type: "Iam::User", ID: writer.String()}
	choices := policyrelay.Choices{
		Who: []policyrelay.Target{
			{Entity: &entity}, {Within: &entity}, {Kind: "Iam::Bot"}, {Kind: "Iam::User", Within: &entity},
		},
		Actions: []string{"iam:org.read"},
		Where:   []policyrelay.Target{{Within: &entity}},
		When:    []policyrelay.Condition{{Key: "tool", Value: "search"}},
	}
	var in []*policyv1.CheckPolicyRequest
	client := relaygrpc.New(echoing{in: &in})

	got, err := client.Check(t.Context(), writer, org, policyrelay.KindPermit,
		policyrelay.Draft{Choices: &choices})

	require.NoError(t, err)
	assert.Equal(t, policyrelay.Report{Choices: &choices, Text: "written"}, got)
	require.Len(t, in, 1)
	assert.Equal(t, policyv1.PolicyKind_POLICY_KIND_PERMIT, in[0].GetKind())
	assert.Equal(t, writer.String(), in[0].GetWriter().GetId())
	assert.Equal(t, org.String(), in[0].GetOrg())
}

func TestClient_Check_RefusesAChoiceOfNoForm(t *testing.T) {
	var in []*policyv1.CheckPolicyRequest
	client := relaygrpc.New(echoing{in: &in, answer: &policyv1.CheckPolicyResponse{
		Choices: &policyv1.PolicyChoices{Who: []*policyv1.PolicyTarget{{}}},
	}})
	text := "permit (principal, action, resource);"

	_, err := client.Check(t.Context(), grn.New("root", "user", "ada"), grn.New("acme", "org", "acme"),
		policyrelay.KindGuardrail, policyrelay.Draft{Text: &text})

	assert.Equal(t, errorx.KindInternal, errorx.KindOf(err))
	assert.Equal(t, text, in[0].GetText())
}
