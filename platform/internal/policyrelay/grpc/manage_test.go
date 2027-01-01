package grpc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	relaygrpc "github.com/garamsh/garam-server/platform/internal/policyrelay/grpc"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// managing keeps what a rename, a deactivation, a test and a listing
// send.
type managing struct {
	policyv1.PolicyServiceClient
	renamed     *[]*policyv1.RenamePolicyRequest
	deactivated *[]*policyv1.DeactivatePolicyRequest
	tested      *[]*policyv1.TestPermissionsRequest
	answer      *policyv1.TestPermissionsResponse
	listed      *[]*policyv1.ListPoliciesRequest
	list        *policyv1.ListPoliciesResponse
}

func (s managing) RenamePolicy(
	_ context.Context, in *policyv1.RenamePolicyRequest, _ ...grpc.CallOption,
) (*policyv1.RenamePolicyResponse, error) {
	*s.renamed = append(*s.renamed, in)
	return &policyv1.RenamePolicyResponse{}, nil
}

func (s managing) DeactivatePolicy(
	_ context.Context, in *policyv1.DeactivatePolicyRequest, _ ...grpc.CallOption,
) (*policyv1.DeactivatePolicyResponse, error) {
	*s.deactivated = append(*s.deactivated, in)
	return &policyv1.DeactivatePolicyResponse{}, nil
}

func (s managing) TestPermissions(
	_ context.Context, in *policyv1.TestPermissionsRequest, _ ...grpc.CallOption,
) (*policyv1.TestPermissionsResponse, error) {
	*s.tested = append(*s.tested, in)
	return s.answer, nil
}

func (s managing) ListPolicies(
	_ context.Context, in *policyv1.ListPoliciesRequest, _ ...grpc.CallOption,
) (*policyv1.ListPoliciesResponse, error) {
	*s.listed = append(*s.listed, in)
	return s.list, nil
}

func TestClient_PersonWrote_RefusesWhatThePlatformWrote(t *testing.T) {
	client := relaygrpc.New(managing{})

	for _, id := range []string{
		"doc-default-view-0a1b", "link-owner-x", "link-admin-x", "link-member-x", "link-scoped-x",
		"link-team-x", "link-worker-x", "link-bot-owner-x", "install-0a1b",
	} {
		assert.Equal(t, errorx.KindFailedPrecondition, errorx.KindOf(client.PersonWrote(id)), id)
	}
	assert.NoError(t, client.PersonWrote("p-1"))
}

// The platform changes what it wrote through the same calls: an
// install is renamed by nobody, and these still go out.
func TestClient_RenameAndDeactivate_SendTheWriterAndThePolicysGRN(t *testing.T) {
	var renamed []*policyv1.RenamePolicyRequest
	var deactivated []*policyv1.DeactivatePolicyRequest
	client := relaygrpc.New(managing{renamed: &renamed, deactivated: &deactivated})
	writer := grn.New("root", "user", "ada")
	own := policyrelay.Write{Writer: writer, Org: grn.Org("acme"), ID: "p-1"}

	require.NoError(t, client.Rename(t.Context(), own, "n"))
	require.NoError(t, client.Deactivate(t.Context(), own))

	require.Len(t, renamed, 1)
	require.Len(t, deactivated, 1)
	assert.Equal(t, "grn:acme/iam/policy/p-1", renamed[0].GetPolicy())
	assert.Equal(t, "n", renamed[0].GetName())
	assert.Equal(t, writer.String(), deactivated[0].GetWriter().GetId())
}

func TestClient_Test_TellsNoPoliciesFromNoneThatDecided(t *testing.T) {
	var tested []*policyv1.TestPermissionsRequest
	deny := policyv1.TrialDecision_TRIAL_DECISION_DENY
	client := relaygrpc.New(managing{tested: &tested, answer: &policyv1.TestPermissionsResponse{
		Answers: []*policyv1.PermissionAnswer{
			{Action: "a:untold", Now: deny},
			{Action: "a:none", Now: deny, Deciding: &policyv1.DecidingPolicies{}},
			{Action: "a:some", Now: deny, Deciding: &policyv1.DecidingPolicies{Policies: []*policyv1.DecidingPolicy{
				{Id: "grn:acme/iam/policy/p-1", Name: "Mine"}, {Id: "system.cedar"},
			}}},
			{Action: "a:needs", Needs: []string{"tool"}},
		},
	}})

	got, err := client.Test(t.Context(), grn.New("root", "user", "ada"), grn.Org("acme"), policyrelay.PermissionTest{
		Subject:  policyrelay.Entity{Type: "Iam::User", ID: "grn:root/iam/user/ada"},
		Resource: policyrelay.Entity{Type: "Iam::Bot", ID: "grn:acme/iam/bot/b"},
		Actions:  []string{"a:untold", "a:none", "a:some", "a:needs"},
	})

	require.NoError(t, err)
	require.Len(t, got.Answers, 4)
	assert.Nil(t, got.Answers[0].Deciding)
	assert.Equal(t, &[]policyrelay.DecidingPolicy{}, got.Answers[1].Deciding)
	assert.Equal(t, &[]policyrelay.DecidingPolicy{{ID: "p-1", Name: "Mine"}, {ID: "system.cedar"}}, got.Answers[2].Deciding)
	assert.Empty(t, got.Answers[2].Applied)
	assert.Empty(t, got.Answers[3].Now)
	require.Len(t, tested, 1)
	assert.Nil(t, tested[0].GetDraft())
	assert.Equal(t, grn.Org("acme").String(), tested[0].GetOrg())
	assert.Len(t, tested[0].GetActions(), 4)
}

func TestClient_Test_WithADraftRefusesAnAnswerWithoutItsDecision(t *testing.T) {
	var tested []*policyv1.TestPermissionsRequest
	client := relaygrpc.New(managing{tested: &tested, answer: &policyv1.TestPermissionsResponse{
		Answers: []*policyv1.PermissionAnswer{{Action: "a:b", Now: policyv1.TrialDecision_TRIAL_DECISION_ALLOW}},
	}})

	_, err := client.Test(t.Context(), grn.New("root", "user", "ada"), grn.Org("acme"), policyrelay.PermissionTest{
		Actions: []string{"a:b"},
		Draft:   &policyrelay.PermissionDraft{Kind: policyrelay.KindPermit, Text: "permit"},
	})

	assert.Equal(t, errorx.KindInternal, errorx.KindOf(err))
}

func TestClient_ListWithBodies_AsksForThemAndNamesNoService(t *testing.T) {
	var listed []*policyv1.ListPoliciesRequest
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	person := summary(policyv1.PolicyKind_POLICY_KIND_PERMIT, policyv1.PolicyStatus_POLICY_STATUS_ACTIVE)
	person.Body = &policyv1.PolicyBody{Body: &policyv1.PolicyBody_Permit{Permit: "permit;"}}
	person.UpdatedAt, person.UpdatedBy = timestamppb.New(at), "grn:root/iam/user/ada"
	service := summary(policyv1.PolicyKind_POLICY_KIND_PERMIT, policyv1.PolicyStatus_POLICY_STATUS_ACTIVE)
	service.UpdatedBy = "platform"
	client := relaygrpc.New(managing{listed: &listed, list: &policyv1.ListPoliciesResponse{
		Policies: []*policyv1.PolicySummary{person, service},
	}})
	reader, org := grn.New("root", "user", "ada"), grn.Org("acme")

	got, err := client.ListWithBodies(t.Context(), reader, org)
	require.NoError(t, err)
	_, err = client.List(t.Context(), reader, org)
	require.NoError(t, err)

	require.Len(t, got, 2)
	assert.Equal(t, &policyrelay.Body{Kind: policyrelay.KindPermit, Text: "permit;"}, got[0].Body)
	assert.Equal(t, at, got[0].UpdatedAt)
	assert.Equal(t, "grn:root/iam/user/ada", got[0].UpdatedBy)
	assert.Nil(t, got[1].Body)
	assert.Empty(t, got[1].UpdatedBy)
	require.Len(t, listed, 2)
	assert.True(t, listed[0].GetBodies())
	assert.False(t, listed[1].GetBodies())
}

func TestClient_Test_RefusesAnswersToAnythingButWhatWasAsked(t *testing.T) {
	deny := policyv1.TrialDecision_TRIAL_DECISION_DENY
	for name, answered := range map[string][]string{
		"one short": {"a:one"}, "one more": {"a:one", "a:two", "a:two"},
		"another action": {"a:one", "a:else"}, "another order": {"a:two", "a:one"},
	} {
		var tested []*policyv1.TestPermissionsRequest
		answer := &policyv1.TestPermissionsResponse{}
		for _, action := range answered {
			answer.Answers = append(answer.Answers, &policyv1.PermissionAnswer{Action: action, Now: deny})
		}
		client := relaygrpc.New(managing{tested: &tested, answer: answer})

		_, err := client.Test(t.Context(), grn.New("root", "user", "ada"), grn.Org("acme"), policyrelay.PermissionTest{
			Subject:  policyrelay.Entity{Type: "Iam::User", ID: "grn:root/iam/user/ada"},
			Resource: policyrelay.Entity{Type: "Iam::Bot", ID: "grn:acme/iam/bot/b"},
			Actions:  []string{"a:one", "a:two"},
		})

		assert.Equal(t, errorx.KindInternal, errorx.KindOf(err), name)
	}
}

// behindClient is a policy service that answers each creation as err.
type behindClient struct {
	policyv1.PolicyServiceClient
	err    error
	needed *int64
}

func (c behindClient) CreatePolicy(
	_ context.Context, in *policyv1.CreatePolicyRequest, _ ...grpc.CallOption,
) (*policyv1.CreatePolicyResponse, error) {
	*c.needed = in.GetNeedsCarried()
	return nil, c.err
}

func TestClient_TellsAServiceThatIsBehindFromEveryOtherRefusal(t *testing.T) {
	refusal := func(code codes.Code, reason, domain string) error {
		st, err := status.New(code, "refused").WithDetails(&errdetails.ErrorInfo{Reason: reason, Domain: domain})
		require.NoError(t, err)
		return st.Err()
	}
	for name, c := range map[string]struct {
		err    error
		behind bool
	}{
		"behind":              {refusal(codes.FailedPrecondition, "BEHIND", "garam.policy.v1"), true},
		"another reason":      {refusal(codes.FailedPrecondition, "OTHER", "garam.policy.v1"), false},
		"another's reason":    {refusal(codes.FailedPrecondition, "BEHIND", "garam.sh"), false},
		"another code":        {refusal(codes.PermissionDenied, "BEHIND", "garam.policy.v1"), false},
		"no reason":           {status.Error(codes.FailedPrecondition, "refused"), false},
		"no status of a call": {context.Canceled, false},
	} {
		t.Run(name, func(t *testing.T) {
			var needed int64
			w := write
			w.NeedsCarried = 9
			err := relaygrpc.New(behindClient{err: c.err, needed: &needed}).
				Create(context.Background(), w, "n", policyrelay.Body{Kind: policyrelay.KindGuardrail, Text: "x"})
			require.Error(t, err)
			assert.Equal(t, c.behind, errors.Is(err, policyrelay.ErrBehind))
			assert.Equal(t, int64(9), needed)
		})
	}
}
