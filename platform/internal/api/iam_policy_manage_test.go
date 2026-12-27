package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/grn"
)

// managedPolicies is the policy relay as far as a rename, a
// deactivation and a test of permissions ask it.
type managedPolicies struct {
	triedPolicies
	renamed     []policyrelay.Write
	deactivated []policyrelay.Write
	tests       []policyrelay.PermissionTest
	result      policyrelay.PermissionResult
	listed      []policyrelay.Policy
	audited     []string
}

func (p *managedPolicies) ListWithBodies(_ context.Context, _, _ grn.GRN) ([]policyrelay.Policy, error) {
	return p.listed, nil
}

func (p *managedPolicies) ListAudit(
	_ context.Context, _, _ grn.GRN, policy string, _ int32, _ string,
) (policyrelay.AuditPage, error) {
	p.audited = append(p.audited, policy)
	return policyrelay.AuditPage{}, nil
}

func (p *managedPolicies) Rename(_ context.Context, w policyrelay.Write, _ string) error {
	p.renamed = append(p.renamed, w)
	return nil
}

func (p *managedPolicies) Deactivate(_ context.Context, w policyrelay.Write) error {
	p.deactivated = append(p.deactivated, w)
	return nil
}

func (p *managedPolicies) Test(
	_ context.Context, _, _ grn.GRN, test policyrelay.PermissionTest,
) (policyrelay.PermissionResult, error) {
	p.tests = append(p.tests, test)
	return p.result, nil
}

const testPath = "/orgs/acme/iam-policies/test"

func permissionBody(actions int, extra string) string {
	names := strings.TrimSuffix(strings.Repeat(`"iam:bot.tool-call",`, actions), ",")
	return `{"subject":{"type":"Iam::User","grn":"grn:root/iam/user/ada"},` +
		`"resource":{"type":"Iam::Bot","grn":"grn:acme/iam/bot/b"},"actions":[` + names + `]` + extra + `}`
}

func TestRenameAndDeactivateIamPolicy_NameThePolicyOfThePathsOrganization(t *testing.T) {
	f := newFixture(t)
	relay := &managedPolicies{}
	f.server.WithPolicyRelay(relay)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")

	longest := `{"name":"` + strings.Repeat("가", policyrelay.NameMax) + `"}`
	require.Equal(t, http.StatusNoContent, f.do(t, "PATCH", "/orgs/acme/iam-policies/p-1", longest, owner).Code)
	require.Equal(t, http.StatusNoContent,
		f.do(t, "POST", "/orgs/acme/iam-policies/p-1/deactivate", "", owner).Code)
	for _, name := range []string{"", strings.Repeat("a", policyrelay.NameMax+1)} {
		rec := f.do(t, "PATCH", "/orgs/acme/iam-policies/p-1", `{"name":"`+name+`"}`, owner)
		assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	}

	require.Len(t, relay.renamed, 1)
	require.Len(t, relay.deactivated, 1)
	assert.Equal(t, "p-1", relay.renamed[0].ID)
	assert.Equal(t, grn.Org("acme"), relay.deactivated[0].Org)
	assert.Equal(t, "user", relay.deactivated[0].Writer.ServiceType)
}

func TestTestPermissions_TellsAbsentPoliciesFromNone(t *testing.T) {
	f := newFixture(t)
	relay := &managedPolicies{result: policyrelay.PermissionResult{Answers: []policyrelay.PermissionAnswer{
		{Action: "a:untold", Now: policyrelay.TriedDeny},
		{Action: "a:none", Now: policyrelay.TriedDeny, Deciding: &[]policyrelay.DecidingPolicy{}},
		{Action: "a:some", Now: policyrelay.TriedAllow, Deciding: &[]policyrelay.DecidingPolicy{{ID: "system.cedar"}}},
	}}}
	f.server.WithPolicyRelay(relay)

	rec := f.do(t, "POST", testPath, permissionBody(3, ""), f.sessionCookieFor(t, "owner-sub", "Owner"))

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"problems":[],"results":[`+
		`{"action":"a:untold","needs":[],"now":"deny"},`+
		`{"action":"a:none","needs":[],"now":"deny","policies":[]},`+
		`{"action":"a:some","needs":[],"now":"allow","policies":[{"id":"system.cedar"}]}]}`, rec.Body.String())
}

func TestTestPermissions_AsksOfOneToTwentyActionsAndADraftOfThePathsOrganization(t *testing.T) {
	f := newFixture(t)
	relay := &managedPolicies{}
	f.server.WithPolicyRelay(relay)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")

	for _, n := range []int{0, policyrelay.MaxTestActions + 1} {
		assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", testPath, permissionBody(n, ""), owner).Code)
	}
	draft := `,"draft":{"kind":"permit","text":"x","policy":"p-1"}`
	require.Equal(t, http.StatusOK, f.do(t, "POST", testPath, permissionBody(1, draft), owner).Code)

	require.Len(t, relay.tests, 1)
	assert.Equal(t, "grn:acme/iam/policy/p-1", relay.tests[0].Draft.Policy)
}

// Each action counts as one check.
func TestTestPermissions_CountsEveryActionAgainstThePersonsBound(t *testing.T) {
	f := newFixture(t)
	relay := &managedPolicies{}
	f.server.WithPolicyRelay(relay)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	full := api.PolicyChecksPerMinute / policyrelay.MaxTestActions
	for range full {
		require.Equal(t, http.StatusOK,
			f.do(t, "POST", testPath, permissionBody(policyrelay.MaxTestActions, ""), owner).Code)
	}

	rec := f.do(t, "POST", testPath, permissionBody(1, ""), owner)

	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.Len(t, relay.tests, full)
}

func TestListIamPolicies_AnswersWhatEachSaysAndWhoWroteIt(t *testing.T) {
	f := newFixture(t)
	f.server.WithPolicyRelay(&managedPolicies{listed: []policyrelay.Policy{
		{
			ID: "p-1", Name: "Mine", Kind: policyrelay.KindPermit, Status: policyrelay.StatusActive, DefaultVersion: 2,
			Body:      &policyrelay.Body{Kind: policyrelay.KindPermit, Text: "permit;"},
			UpdatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), UpdatedBy: "grn:root/iam/user/ada",
		},
		{ID: "doc-1", Name: "Page", Kind: policyrelay.KindPermit, Status: policyrelay.StatusActive, DefaultVersion: 1},
	}})

	rec := f.do(t, "GET", "/orgs/acme/iam-policies", "", f.sessionCookieFor(t, "owner-sub", "Owner"))

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `[{"id":"p-1","name":"Mine","kind":"permit","status":"active","defaultVersion":2,`+
		`"body":{"kind":"permit","text":"permit;"},"updatedAt":"2026-12-01T00:00:00Z",`+
		`"updatedBy":"grn:root/iam/user/ada"},`+
		`{"id":"doc-1","name":"Page","kind":"permit","status":"active","defaultVersion":1,"updatedBy":""}]`,
		rec.Body.String())
}

func TestListAuditRecords_KeepsToOnePolicyOfThePathsOrganization(t *testing.T) {
	f := newFixture(t)
	relay := &managedPolicies{}
	f.server.WithPolicyRelay(relay)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")

	require.Equal(t, http.StatusOK, f.do(t, "GET", "/orgs/acme/audit-records?policy=p-1", "", owner).Code)
	require.Equal(t, http.StatusOK, f.do(t, "GET", "/orgs/acme/audit-records", "", owner).Code)

	assert.Equal(t, []string{"grn:acme/iam/policy/p-1", ""}, relay.audited)
}
