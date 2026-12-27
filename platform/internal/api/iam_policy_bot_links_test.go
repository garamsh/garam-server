package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	relaygrpc "github.com/garamsh/garam-server/platform/internal/policyrelay/grpc"
)

const (
	botWorkerLink = "link-worker-" + linkHash
	botOwnerLink  = "link-bot-owner-" + linkHash
)

// botLinks is a policy service holding a bot's two links as the
// platform writes them, and counting what it is asked to write.
type botLinks struct {
	policyv1.PolicyServiceClient
	org    string
	writes *int
}

func (b botLinks) link(id string) (*policyv1.PolicySummary, *policyv1.PolicyBody) {
	bot := &policyv1.EntityRef{Type: "Iam::Bot", Id: "grn:" + b.org + "/iam/bot/b1"}
	l := &policyv1.RoleLink{
		Role: policyv1.Role_ROLE_WORKER, Scope: policyv1.RoleScope_ROLE_SCOPE_ORGANIZATION,
		Principal: bot, Resource: &policyv1.EntityRef{Type: "Iam::Org", Id: orgGRNOf(b.org).String()},
	}
	if id == botOwnerLink {
		l = &policyv1.RoleLink{
			Role: policyv1.Role_ROLE_OWNER, Scope: policyv1.RoleScope_ROLE_SCOPE_BOT,
			Principal: &policyv1.EntityRef{Type: "Iam::User", Id: userGRNOf("owner-sub").String()}, Resource: bot,
		}
	}
	return &policyv1.PolicySummary{
		Policy: "grn:" + b.org + "/iam/policy/" + id, Name: id,
		Kind:   policyv1.PolicyKind_POLICY_KIND_ROLE_LINK,
		Status: policyv1.PolicyStatus_POLICY_STATUS_ACTIVE, DefaultVersion: 1,
	}, &policyv1.PolicyBody{Body: &policyv1.PolicyBody_RoleLink{RoleLink: l}}
}

func (b botLinks) GetPolicy(
	_ context.Context, in *policyv1.GetPolicyRequest, _ ...grpc.CallOption,
) (*policyv1.GetPolicyResponse, error) {
	id := botWorkerLink
	if in.GetPolicy() == "grn:"+b.org+"/iam/policy/"+botOwnerLink {
		id = botOwnerLink
	}
	summary, body := b.link(id)
	return &policyv1.GetPolicyResponse{
		Policy: summary, Versions: []*policyv1.PolicyVersion{{Version: 1, Body: body}},
	}, nil
}

func (b botLinks) ListPolicies(
	context.Context, *policyv1.ListPoliciesRequest, ...grpc.CallOption,
) (*policyv1.ListPoliciesResponse, error) {
	worker, _ := b.link(botWorkerLink)
	owner, _ := b.link(botOwnerLink)
	return &policyv1.ListPoliciesResponse{Policies: []*policyv1.PolicySummary{worker, owner}}, nil
}

func (b botLinks) CreatePolicy(
	context.Context, *policyv1.CreatePolicyRequest, ...grpc.CallOption,
) (*policyv1.CreatePolicyResponse, error) {
	*b.writes++
	return &policyv1.CreatePolicyResponse{}, nil
}

func (b botLinks) AppendPolicyVersion(
	context.Context, *policyv1.AppendPolicyVersionRequest, ...grpc.CallOption,
) (*policyv1.AppendPolicyVersionResponse, error) {
	*b.writes++
	return &policyv1.AppendPolicyVersionResponse{}, nil
}

func botLinkFixture(t *testing.T) (*fixture, *http.Cookie, string, botLinks) {
	t.Helper()
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	held := botLinks{org: slug, writes: new(int)}
	f.server.WithPolicyRelay(relaygrpc.New(held))
	return f, owner, slug, held
}

func TestGetIamPolicy_ReadsABotsOwnLinks(t *testing.T) {
	f, owner, slug, _ := botLinkFixture(t)
	for id, want := range map[string][2]string{
		botWorkerLink: {"worker", "organization"},
		botOwnerLink:  {"owner", "bot"},
	} {
		t.Run(id, func(t *testing.T) {
			rec := f.do(t, "GET", "/orgs/"+slug+"/iam-policies/"+id, "", owner)

			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			got := decodeBody[apigen.IamPolicyDetail](t, rec)
			require.Len(t, got.Versions, 1)
			link := got.Versions[0].Body.RoleLink
			require.NotNil(t, link)
			assert.Equal(t, want[0], string(link.Role))
			assert.Equal(t, want[1], string(link.Scope))
		})
	}
}

func TestListIamPolicies_HoldsABotsOwnLinks(t *testing.T) {
	f, owner, slug, _ := botLinkFixture(t)

	rec := f.do(t, "GET", "/orgs/"+slug+"/iam-policies", "", owner)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[[]apigen.IamPolicy](t, rec)
	require.Len(t, got, 2)
	assert.Equal(t, botWorkerLink, got[0].Id)
	assert.Equal(t, botOwnerLink, got[1].Id)
}

func TestExplainPermission_NamesABotsOwnLinks(t *testing.T) {
	for _, id := range []string{botWorkerLink, botOwnerLink} {
		t.Run(id, func(t *testing.T) {
			f, owner, slug, _ := botLinkFixture(t)

			got := f.explains(t, owner, slug, queryFor(org.ActionOrgRead, "", ""), true, true,
				policyReason(slug, id)).one(t)

			assert.Equal(t, apigen.GroundRoleLink, got.Kind)
			if id == botWorkerLink {
				assert.Nil(t, got.Role, "a ground names no worker role")
				assert.Equal(t, apigen.GroundPathOrganization, deref(got.Path))
				return
			}
			assert.Equal(t, apigen.RoleOwner, deref(got.Role))
			assert.Nil(t, got.Path, "a link on a bot is on no organization, team or project")
		})
	}
}

// TestWriteIamPolicy_RefusesWhatOnlyThePlatformLinks holds that reading
// the worker role and the bot scope opened no way to write either.
func TestWriteIamPolicy_RefusesWhatOnlyThePlatformLinks(t *testing.T) {
	f, owner, slug, held := botLinkFixture(t)
	body := func(role, scope string) string {
		return `{"kind":"role-link","roleLink":{"role":"` + role + `","scope":"` + scope +
			`","principal":"grn:` + slug + `/iam/bot/b1","resource":"` + orgGRNOf(slug).String() + `"}}`
	}
	base := "/orgs/" + slug + "/iam-policies"
	for name, link := range map[string]string{
		"the worker role": body(string(policyrelay.RoleWorker), string(policyrelay.ScopeOrganization)),
		"the bot scope":   body(string(policyrelay.RoleOwner), string(policyrelay.ScopeBot)),
	} {
		t.Run(name, func(t *testing.T) {
			created := f.do(t, "POST", base, `{"name":"n","body":`+link+`}`, owner)
			assert.Equal(t, http.StatusBadRequest, created.Code, created.Body.String())
			versioned := f.do(t, "POST", base+"/p-1/versions", `{"body":`+link+`}`, owner)
			assert.Equal(t, http.StatusBadRequest, versioned.Code, versioned.Body.String())
		})
	}
	assert.Zero(t, *held.writes)

	control := f.do(t, "POST", base, `{"name":"n","body":`+
		body(string(policyrelay.RoleMember), string(policyrelay.ScopeOrganization))+`}`, owner)
	assert.Equal(t, http.StatusCreated, control.Code, control.Body.String())
	assert.Equal(t, 1, *held.writes)
}
