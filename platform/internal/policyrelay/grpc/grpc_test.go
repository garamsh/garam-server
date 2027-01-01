package grpc_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

// stubClient answers GetPolicy and ListPolicies with what it holds; any
// other call panics on the nil embedded client, which no test makes.
type stubClient struct {
	policyv1.PolicyServiceClient
	get  *policyv1.GetPolicyResponse
	list *policyv1.ListPoliciesResponse

	audit   *policyv1.ListAuditRecordsResponse
	auditIn *[]*policyv1.ListAuditRecordsRequest

	naming   *policyv1.PoliciesNamingResponse
	namingIn *[]*policyv1.PoliciesNamingRequest

	purged   *policyv1.PurgePoliciesResponse
	purgedIn *[]*policyv1.PurgePoliciesRequest

	decides   bool
	decidesIn *[]*policyv1.AnyPolicyDecidesRequest
	// undecided is what the service answers in the place of decides.
	undecided error
}

func (s stubClient) AnyPolicyDecides(
	_ context.Context, in *policyv1.AnyPolicyDecidesRequest, _ ...grpc.CallOption,
) (*policyv1.AnyPolicyDecidesResponse, error) {
	*s.decidesIn = append(*s.decidesIn, in)
	if s.undecided != nil {
		return nil, s.undecided
	}
	return &policyv1.AnyPolicyDecidesResponse{Decides: s.decides}, nil
}

func (s stubClient) PoliciesNaming(
	_ context.Context, in *policyv1.PoliciesNamingRequest, _ ...grpc.CallOption,
) (*policyv1.PoliciesNamingResponse, error) {
	*s.namingIn = append(*s.namingIn, in)
	return s.naming, nil
}

func (s stubClient) PurgePolicies(
	_ context.Context, in *policyv1.PurgePoliciesRequest, _ ...grpc.CallOption,
) (*policyv1.PurgePoliciesResponse, error) {
	*s.purgedIn = append(*s.purgedIn, in)
	return s.purged, nil
}

func (s stubClient) ListAuditRecords(
	_ context.Context, in *policyv1.ListAuditRecordsRequest, _ ...grpc.CallOption,
) (*policyv1.ListAuditRecordsResponse, error) {
	*s.auditIn = append(*s.auditIn, in)
	return s.audit, nil
}

func (s stubClient) GetPolicy(
	context.Context, *policyv1.GetPolicyRequest, ...grpc.CallOption,
) (*policyv1.GetPolicyResponse, error) {
	return s.get, nil
}

func (s stubClient) ListPolicies(
	context.Context, *policyv1.ListPoliciesRequest, ...grpc.CallOption,
) (*policyv1.ListPoliciesResponse, error) {
	return s.list, nil
}

func summary(kind policyv1.PolicyKind, status policyv1.PolicyStatus) *policyv1.PolicySummary {
	return &policyv1.PolicySummary{
		Policy: "grn:acme/iam/policy/p-1", Name: "n", Kind: kind, Status: status, DefaultVersion: 2,
	}
}

func roleLinkBody(role policyv1.Role, scope policyv1.RoleScope) *policyv1.PolicyBody {
	return &policyv1.PolicyBody{Body: &policyv1.PolicyBody_RoleLink{RoleLink: &policyv1.RoleLink{
		Role: role, Scope: scope,
		Principal: &policyv1.EntityRef{Type: "Iam::Bot", Id: "grn:acme/iam/bot/bot"},
		Resource:  &policyv1.EntityRef{Type: "Iam::Org", Id: "grn:root/iam/org/acme"},
	}}}
}

var (
	reader = grn.GRN{Organization: "root", Service: "iam", ServiceType: "user", Identifier: "ada"}
	write  = policyrelay.Write{Writer: reader, Org: grn.Org("acme"), ID: "p-1"}
)

func TestList_ReadsEveryKnownKindAndStatus(t *testing.T) {
	client := relaygrpc.New(stubClient{list: &policyv1.ListPoliciesResponse{Policies: []*policyv1.PolicySummary{
		summary(policyv1.PolicyKind_POLICY_KIND_ROLE_LINK, policyv1.PolicyStatus_POLICY_STATUS_DRAFT),
		summary(policyv1.PolicyKind_POLICY_KIND_GUARDRAIL, policyv1.PolicyStatus_POLICY_STATUS_ACTIVE),
		summary(policyv1.PolicyKind_POLICY_KIND_PERMIT, policyv1.PolicyStatus_POLICY_STATUS_ACTIVE),
	}}})

	got, err := client.List(context.Background(), reader, grn.Org("acme"))

	require.NoError(t, err)
	require.Len(t, got, 3)
	assert.Equal(t, policyrelay.KindRoleLink, got[0].Kind)
	assert.Equal(t, policyrelay.StatusDraft, got[0].Status)
	assert.Equal(t, policyrelay.KindGuardrail, got[1].Kind)
	assert.Equal(t, policyrelay.StatusActive, got[1].Status)
	assert.Equal(t, policyrelay.KindPermit, got[2].Kind)
	assert.Equal(t, "p-1", got[0].ID)
	assert.Equal(t, int32(2), got[0].DefaultVersion)
}

// The platform alone writes a page's share, so its identifier says the
// sharing wrote it.
func TestList_MarksAPagesShareAsWrittenBySharing(t *testing.T) {
	share := summary(policyv1.PolicyKind_POLICY_KIND_PERMIT, policyv1.PolicyStatus_POLICY_STATUS_ACTIVE)
	share.Policy = "grn:acme/iam/policy/doc-default-view-0a1b"
	own := summary(policyv1.PolicyKind_POLICY_KIND_PERMIT, policyv1.PolicyStatus_POLICY_STATUS_ACTIVE)
	client := relaygrpc.New(stubClient{list: &policyv1.ListPoliciesResponse{
		Policies: []*policyv1.PolicySummary{share, own},
	}})

	got, err := client.List(context.Background(), reader, grn.Org("acme"))

	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, policyrelay.ManagedByDocuments, got[0].ManagedBy)
	assert.Empty(t, got[1].ManagedBy)
}

// TestWroteAny_AsksForAYesOrANo holds that no policy is read to learn
// whether there is one, and that a page's share is not counted.
func TestWroteAny_AsksForAYesOrANo(t *testing.T) {
	for _, want := range []bool{true, false} {
		var asked []*policyv1.AnyPolicyDecidesRequest
		client := relaygrpc.New(stubClient{decides: want, decidesIn: &asked})
		got, err := client.WroteAny(context.Background(), grn.Org("acme"))
		require.NoError(t, err)
		assert.Equal(t, want, got)
		require.Len(t, asked, 1)
		assert.Equal(t, grn.Org("acme").String(), asked[0].GetOrg())
		assert.Equal(t, "doc-", asked[0].GetExceptIdPrefix())
	}
}

// TestWroteAny_AServiceOfBeforeIsNoAnswer holds that a policy service
// that does not know the question is not read as one that said no.
func TestWroteAny_AServiceOfBeforeIsNoAnswer(t *testing.T) {
	var asked []*policyv1.AnyPolicyDecidesRequest
	client := relaygrpc.New(stubClient{decidesIn: &asked, undecided: status.Error(codes.Unimplemented, "unknown method")})
	_, err := client.WroteAny(context.Background(), grn.Org("acme"))
	require.Error(t, err)
	assert.True(t, errorx.IsKind(err, errorx.KindUnimplemented), "%v", err)
	require.Len(t, asked, 1)
}

func TestNaming_AnswersEachPolicyWithWhatDecides(t *testing.T) {
	var asked []*policyv1.PoliciesNamingRequest
	client := relaygrpc.New(stubClient{namingIn: &asked, naming: &policyv1.PoliciesNamingResponse{Policies: []*policyv1.NamingPolicy{{
		Policy:       summary(policyv1.PolicyKind_POLICY_KIND_ROLE_LINK, policyv1.PolicyStatus_POLICY_STATUS_ACTIVE),
		Body:         roleLinkBody(policyv1.Role_ROLE_MEMBER, policyv1.RoleScope_ROLE_SCOPE_ORGANIZATION),
		ResourceOnly: true,
	}}, Guarded: true}})
	bot := grn.New("acme", "bot", "bot")
	who := grn.New("acme", "user", "u1")

	got, guarded, err := client.Naming(context.Background(), grn.Org("acme"), bot, who)

	require.NoError(t, err)
	assert.True(t, guarded)
	require.Len(t, got, 1)
	assert.Equal(t, "p-1", got[0].Policy.ID)
	require.NotNil(t, got[0].Body.Link)
	assert.Equal(t, bot, got[0].Body.Link.Principal)
	require.Len(t, asked, 1)
	assert.Equal(t, "Iam::Bot", asked[0].GetEntity().GetType())
	assert.Equal(t, bot.String(), asked[0].GetEntity().GetId())
	require.Len(t, asked[0].GetParties(), 1)
	assert.Equal(t, "Iam::User", asked[0].GetParties()[0].GetType())
	assert.Equal(t, who.String(), asked[0].GetParties()[0].GetId())
	assert.True(t, got[0].ResourceOnly)
}

// What a permit gives is read with it, and one entity that is no GRN
// leaves the whole of it untold.
func TestNaming_ReadsWhatAPermitGives(t *testing.T) {
	var asked []*policyv1.PoliciesNamingRequest
	given := func(id string) *policyv1.Given {
		return &policyv1.Given{Action: "iam:org.read", Resource: &policyv1.EntityRef{Type: "Org", Id: id}}
	}
	naming := func(gives ...*policyv1.Given) []policyrelay.Given {
		client := relaygrpc.New(stubClient{namingIn: &asked, naming: &policyv1.PoliciesNamingResponse{
			Policies: []*policyv1.NamingPolicy{{
				Policy: summary(policyv1.PolicyKind_POLICY_KIND_ROLE_LINK, policyv1.PolicyStatus_POLICY_STATUS_ACTIVE),
				Body:   roleLinkBody(policyv1.Role_ROLE_MEMBER, policyv1.RoleScope_ROLE_SCOPE_ORGANIZATION),
				Gives:  gives,
			}},
		}})
		got, _, err := client.Naming(context.Background(), grn.Org("acme"), grn.New("acme", "bot", "bot"))
		require.NoError(t, err)
		require.Len(t, got, 1)
		return got[0].Gives
	}
	org := grn.Org("acme")

	assert.Equal(t, []policyrelay.Given{{Action: "iam:org.read", Resource: org}}, naming(given(org.String())))
	assert.Empty(t, naming(given(org.String()), given("acme")))
	within := given(org.String())
	within.Within = true
	assert.Equal(t, []policyrelay.Given{{Action: "iam:org.read", Resource: org, Within: true}}, naming(within))
}

func TestList_AnUnspecifiedOrUnknownEnumIsTheServicesFault(t *testing.T) {
	for name, p := range map[string]*policyv1.PolicySummary{
		"no kind":           summary(policyv1.PolicyKind_POLICY_KIND_UNSPECIFIED, policyv1.PolicyStatus_POLICY_STATUS_DRAFT),
		"an unknown kind":   summary(policyv1.PolicyKind(99), policyv1.PolicyStatus_POLICY_STATUS_DRAFT),
		"no status":         summary(policyv1.PolicyKind_POLICY_KIND_PERMIT, policyv1.PolicyStatus_POLICY_STATUS_UNSPECIFIED),
		"an unknown status": summary(policyv1.PolicyKind_POLICY_KIND_PERMIT, policyv1.PolicyStatus(99)),
	} {
		t.Run(name, func(t *testing.T) {
			client := relaygrpc.New(stubClient{list: &policyv1.ListPoliciesResponse{
				Policies: []*policyv1.PolicySummary{p},
			}})

			_, err := client.List(context.Background(), reader, grn.Org("acme"))

			require.Error(t, err)
			assert.True(t, errorx.IsKind(err, errorx.KindInternal), "got %v", err)
		})
	}
}

func TestGet_ReadsARoleLinkBack(t *testing.T) {
	client := relaygrpc.New(stubClient{get: &policyv1.GetPolicyResponse{
		Policy: summary(policyv1.PolicyKind_POLICY_KIND_ROLE_LINK, policyv1.PolicyStatus_POLICY_STATUS_ACTIVE),
		Versions: []*policyv1.PolicyVersion{{
			Version: 1, Body: roleLinkBody(policyv1.Role_ROLE_ADMIN, policyv1.RoleScope_ROLE_SCOPE_TEAM_OR_PROJECT),
		}},
	}})

	got, err := client.Get(context.Background(), write)

	require.NoError(t, err)
	require.Len(t, got.Versions, 1)
	link := got.Versions[0].Body.Link
	require.NotNil(t, link)
	assert.Equal(t, policyrelay.RoleAdmin, link.Role)
	assert.Equal(t, policyrelay.ScopeTeamOrProject, link.Scope)
}

func TestGet_AnUnspecifiedRoleOrScopeIsTheServicesFault(t *testing.T) {
	for name, body := range map[string]*policyv1.PolicyBody{
		"no role":  roleLinkBody(policyv1.Role_ROLE_UNSPECIFIED, policyv1.RoleScope_ROLE_SCOPE_ORGANIZATION),
		"no scope": roleLinkBody(policyv1.Role_ROLE_MEMBER, policyv1.RoleScope_ROLE_SCOPE_UNSPECIFIED),
	} {
		t.Run(name, func(t *testing.T) {
			client := relaygrpc.New(stubClient{get: &policyv1.GetPolicyResponse{
				Policy:   summary(policyv1.PolicyKind_POLICY_KIND_ROLE_LINK, policyv1.PolicyStatus_POLICY_STATUS_ACTIVE),
				Versions: []*policyv1.PolicyVersion{{Version: 1, Body: body}},
			}})

			_, err := client.Get(context.Background(), write)

			require.Error(t, err)
			assert.True(t, errorx.IsKind(err, errorx.KindInternal), "got %v", err)
		})
	}
}

func TestListAudit_AsksAsTheReaderAndReadsARecordBack(t *testing.T) {
	var asked []*policyv1.ListAuditRecordsRequest
	at := time.Date(2026, 11, 17, 1, 2, 3, 0, time.UTC)
	client := relaygrpc.New(stubClient{auditIn: &asked, audit: &policyv1.ListAuditRecordsResponse{
		NextPageToken: "next",
		Records: []*policyv1.AuditRecord{{
			Id: 7, Kind: policyv1.AuditRecordKind_AUDIT_RECORD_KIND_DENIAL,
			FirstAt: timestamppb.New(at), LastAt: timestamppb.New(at.Add(time.Hour)),
			Count: 3, Service: "billing", Subject: "grn:root/iam/user/bob",
			Action: "iam:permit.write", Resource: "grn:acme/iam/policy/p-1",
			Outcome: "deny", PolicyIds: []string{"p-1"},
		}, {
			Id: 8, Kind: policyv1.AuditRecordKind_AUDIT_RECORD_KIND_WRITE,
			FirstAt: timestamppb.New(at), LastAt: timestamppb.New(at),
			Count: 1, Outcome: "renamed", VersionFrom: 1, VersionTo: 2,
			NameFrom: "Old", NameTo: "New",
		}, {
			Id: 9, Kind: policyv1.AuditRecordKind_AUDIT_RECORD_KIND_DENIAL_OVERFLOW,
			FirstAt: timestamppb.New(at), LastAt: timestamppb.New(at), Count: 40,
			Day: timestamppb.New(at.Truncate(24 * time.Hour)),
		}},
	}})

	got, err := client.ListAudit(context.Background(), reader, grn.Org("acme"), "", 20, "tok")

	require.NoError(t, err)
	require.Len(t, asked, 1)
	assert.Equal(t, reader.String(), asked[0].GetWriter().GetId())
	assert.Equal(t, "grn:root/iam/org/acme", asked[0].GetOrg())
	assert.Equal(t, int32(20), asked[0].GetPageSize())
	assert.Equal(t, "tok", asked[0].GetPageToken())
	assert.Equal(t, "next", got.NextPageToken)
	require.Len(t, got.Records, 3)
	assert.Equal(t, policyrelay.AuditDenial, got.Records[0].Kind)
	assert.Equal(t, int64(3), got.Records[0].Count)
	assert.Equal(t, []string{"p-1"}, got.Records[0].PolicyIDs)
	assert.Equal(t, at.Add(time.Hour), got.Records[0].LastAt)
	assert.True(t, got.Records[0].Day.IsZero())
	assert.Equal(t, policyrelay.AuditWrite, got.Records[1].Kind)
	assert.Equal(t, int32(1), got.Records[1].VersionFrom)
	assert.Equal(t, int32(2), got.Records[1].VersionTo)
	assert.Equal(t, "Old", got.Records[1].NameFrom)
	assert.Equal(t, "New", got.Records[1].NameTo)
	assert.Equal(t, policyrelay.AuditDenialOverflow, got.Records[2].Kind)
	assert.False(t, got.Records[2].Day.IsZero())
}

func TestListAudit_AnUnspecifiedKindIsTheServicesFault(t *testing.T) {
	var asked []*policyv1.ListAuditRecordsRequest
	kinded := relaygrpc.New(stubClient{auditIn: &asked, audit: &policyv1.ListAuditRecordsResponse{
		Records: []*policyv1.AuditRecord{{Id: 1, Kind: policyv1.AuditRecordKind_AUDIT_RECORD_KIND_DENIAL}},
	}})
	// The control: the same record with a kind is read.
	page, err := kinded.ListAudit(context.Background(), reader, grn.Org("acme"), "", 0, "")
	require.NoError(t, err)
	require.Len(t, page.Records, 1)
	assert.Equal(t, policyrelay.AuditDenial, page.Records[0].Kind)

	client := relaygrpc.New(stubClient{auditIn: &asked, audit: &policyv1.ListAuditRecordsResponse{
		Records: []*policyv1.AuditRecord{{Id: 1}},
	}})

	_, err = client.ListAudit(context.Background(), reader, grn.Org("acme"), "", 0, "")

	require.Error(t, err)
	assert.True(t, errorx.IsKind(err, errorx.KindInternal), "got %v", err)
}

// TestPurge_NamesEachEntityByItsTypeAndAnswersTheIdentifiers holds the
// purge an uninstall sends: the actor, the organization and each
// entity under the type its GRN's service declares, the prefix it is
// limited to, and the GRNs the service removed read back as
// identifiers.
func TestPurge_NamesEachEntityByItsTypeAndAnswersTheIdentifiers(t *testing.T) {
	var asked []*policyv1.PurgePoliciesRequest
	client := relaygrpc.New(stubClient{purgedIn: &asked, purged: &policyv1.PurgePoliciesResponse{
		Policies: []string{"grn:acme/iam/policy/p-1", "grn:acme/iam/policy/install-2"},
	}})
	installation := grn.New("acme", "installation", "deployer")
	instance := grn.New("acme", "instance", "5f60710a1b2c3d4e")

	got, err := client.Purge(context.Background(), policyrelay.Purge{
		Actor: reader, Org: grn.Org("acme"), Entities: []grn.GRN{installation, instance}, Within: "install-",
	})

	require.NoError(t, err)
	assert.Equal(t, []string{"p-1", "install-2"}, got)
	require.Len(t, asked, 1)
	assert.Equal(t, reader.String(), asked[0].GetActor().GetId())
	assert.Equal(t, "grn:root/iam/org/acme", asked[0].GetOrg())
	assert.Equal(t, "install-", asked[0].GetIdPrefix())
	require.Len(t, asked[0].GetEntities(), 2)
	assert.Equal(t, "Iam::Installation", asked[0].GetEntities()[0].GetType())
	assert.Equal(t, installation.String(), asked[0].GetEntities()[0].GetId())
	assert.Equal(t, "Iam::Instance", asked[0].GetEntities()[1].GetType())
}

func TestListAudit_LeavesOutARecordOfAKindItDoesNotKnow(t *testing.T) {
	client := relaygrpc.New(stubClient{auditIn: new([]*policyv1.ListAuditRecordsRequest), audit: &policyv1.ListAuditRecordsResponse{
		NextPageToken: "next",
		Records: []*policyv1.AuditRecord{
			{Id: 9, Kind: policyv1.AuditRecordKind(1000)},
			{Id: 8, Kind: policyv1.AuditRecordKind_AUDIT_RECORD_KIND_WRITE},
		},
	}})

	got, err := client.ListAudit(context.Background(), reader, grn.Org("acme"), "", 20, "")

	require.NoError(t, err)
	require.Len(t, got.Records, 1)
	assert.Equal(t, int64(8), got.Records[0].ID)
	assert.Equal(t, "next", got.NextPageToken)
}

// TestCreate_NeverSendsABotsOwnRoleOrScope holds that the relay writes
// neither the worker role nor the bot scope, whatever handed it one. The
// stub has no CreatePolicy, so a request that was sent would panic.
func TestCreate_NeverSendsABotsOwnRoleOrScope(t *testing.T) {
	bot := grn.New("acme", "bot", "bot")
	for name, link := range map[string]policyrelay.RoleLink{
		"the worker role": {Role: policyrelay.RoleWorker, Scope: policyrelay.ScopeOrganization},
		"the bot scope":   {Role: policyrelay.RoleOwner, Scope: policyrelay.ScopeBot},
	} {
		t.Run(name, func(t *testing.T) {
			link.Principal, link.Resource = bot, grn.Org("acme")

			err := relaygrpc.New(stubClient{}).Create(context.Background(), write, "n",
				policyrelay.Body{Kind: policyrelay.KindRoleLink, Link: &link})

			require.Error(t, err)
			assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "got %v", err)
		})
	}
}

// A policy written as choices carries them, and one written as code, as
// an older policy service answers every policy, carries none.
func TestList_CarriesAPolicysChoicesWhereItHasThem(t *testing.T) {
	chosen := summary(policyv1.PolicyKind_POLICY_KIND_GUARDRAIL, policyv1.PolicyStatus_POLICY_STATUS_ACTIVE)
	chosen.Choices = &policyv1.PolicyChoices{Actions: []string{"iam:bot.watch"}}
	chosen.Resource = "grn:acme/iam/bot/b1"
	code := summary(policyv1.PolicyKind_POLICY_KIND_GUARDRAIL, policyv1.PolicyStatus_POLICY_STATUS_ACTIVE)
	client := relaygrpc.New(stubClient{list: &policyv1.ListPoliciesResponse{
		Policies: []*policyv1.PolicySummary{chosen, code},
	}})

	got, err := client.ListWithBodies(context.Background(), reader, grn.Org("acme"))

	require.NoError(t, err)
	require.NotNil(t, got[0].Choices)
	assert.Equal(t, []string{"iam:bot.watch"}, got[0].Choices.Actions)
	assert.Nil(t, got[1].Choices)
	assert.Equal(t, "grn:acme/iam/bot/b1", got[0].Resource)
	assert.Empty(t, got[1].Resource)
}

// The service sends the text of a document's rule that has no choices.
// What it says is read from it, and the text goes no further.
func TestList_SaysASharingSettingsRuleAndKeepsItsTextBack(t *testing.T) {
	const page = "grn:acme/iam/document/plan"
	rule := func(text string) *policyv1.PolicySummary {
		s := summary(policyv1.PolicyKind_POLICY_KIND_GUARDRAIL, policyv1.PolicyStatus_POLICY_STATUS_ACTIVE)
		s.Policy, s.Name, s.Resource = "grn:acme/iam/policy/doc-home-1", "document bot home", page
		s.Body = &policyv1.PolicyBody{Body: &policyv1.PolicyBody_Guardrail{Guardrail: text}}
		return s
	}
	home := `forbid (principal, action, resource in Iam::Document::"` + page + `")
  unless { principal == Iam::Bot::"grn:acme/iam/bot/jin" };`
	client := relaygrpc.New(stubClient{list: &policyv1.ListPoliciesResponse{
		Policies: []*policyv1.PolicySummary{rule(home), rule("forbid (principal, action, resource);")},
	}})

	got, err := client.ListWithBodies(context.Background(), reader, grn.Org("acme"))

	require.NoError(t, err)
	require.NotNil(t, got[0].DocumentRule)
	assert.Equal(t, "bot-home", got[0].DocumentRule.Kind)
	assert.Equal(t, []string{"grn:acme/iam/bot/jin"}, got[0].DocumentRule.Principals)
	assert.Nil(t, got[0].Body)
	assert.Nil(t, got[1].DocumentRule)
	assert.Nil(t, got[1].Body)
}

// One rule read alone says what the list says of it and no more: of the
// same stored policy, for the same text, and nothing where the list
// says nothing.
func TestGet_SaysOfASharingSettingsRuleWhatTheListSays(t *testing.T) {
	const page = "grn:acme/iam/document/plan"
	home := `forbid (principal, action, resource in Iam::Document::"` + page + `")
  unless { principal == Iam::Bot::"grn:acme/iam/bot/jin" };`
	other := "forbid (principal, action, resource);"
	for name, tc := range map[string]struct {
		id, text, earlier string
		said              bool
	}{
		"a sharing setting's rule":          {id: "doc-home-1", text: home, earlier: other, said: true},
		"a text the setting does not write": {id: "doc-home-1", text: other, earlier: home},
		"a person's rule of the same words": {id: "p-1", text: home, earlier: other},
	} {
		t.Run(name, func(t *testing.T) {
			body := func(text string) *policyv1.PolicyBody {
				return &policyv1.PolicyBody{Body: &policyv1.PolicyBody_Guardrail{Guardrail: text}}
			}
			stored := func() *policyv1.PolicySummary {
				s := summary(policyv1.PolicyKind_POLICY_KIND_GUARDRAIL, policyv1.PolicyStatus_POLICY_STATUS_ACTIVE)
				s.Policy, s.Name, s.Resource = "grn:acme/iam/policy/"+tc.id, "document bot home", page
				return s
			}
			listed := stored()
			listed.Body = body(tc.text)
			client := relaygrpc.New(stubClient{
				list: &policyv1.ListPoliciesResponse{Policies: []*policyv1.PolicySummary{listed}},
				get: &policyv1.GetPolicyResponse{Policy: stored(), Versions: []*policyv1.PolicyVersion{
					{Version: 1, Body: body(tc.earlier)},
					{Version: 2, Body: body(tc.text)},
				}},
			})

			list, err := client.ListWithBodies(context.Background(), reader, grn.Org("acme"))
			require.NoError(t, err)
			got, err := client.Get(context.Background(), write)
			require.NoError(t, err)

			assert.Equal(t, tc.said, got.Policy.DocumentRule != nil)
			assert.Equal(t, list[0].DocumentRule, got.Policy.DocumentRule)
		})
	}
}
