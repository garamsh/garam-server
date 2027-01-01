package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// managedPolicies is the policy relay as far as a rename, a
// deactivation and a test of permissions ask it.
type managedPolicies struct {
	triedPolicies
	renamed     []policyrelay.Write
	names       []string
	deactivated []policyrelay.Write
	tests       []policyrelay.PermissionTest
	result      policyrelay.PermissionResult
	listed      []policyrelay.Policy
	audited     []string
	auditPage   policyrelay.AuditPage
	// refuses is what a rename, a deactivation and a test answer with,
	// and writtenByPlatform the identifier PersonWrote refuses.
	refuses           error
	writtenByPlatform string
}

func (p *managedPolicies) PersonWrote(id string) error {
	if id == p.writtenByPlatform {
		return errorx.New(errorx.KindFailedPrecondition, "the platform wrote this policy")
	}
	return nil
}

func (p *managedPolicies) ListWithBodies(_ context.Context, _, _ grn.GRN) ([]policyrelay.Policy, error) {
	return p.listed, nil
}

func (p *managedPolicies) ListAudit(
	_ context.Context, _, _ grn.GRN, policy string, _ int32, _ string,
) (policyrelay.AuditPage, error) {
	p.audited = append(p.audited, policy)
	return p.auditPage, nil
}

func (p *managedPolicies) Rename(_ context.Context, w policyrelay.Write, name string) error {
	p.renamed = append(p.renamed, w)
	p.names = append(p.names, name)
	return p.refuses
}

func (p *managedPolicies) Deactivate(_ context.Context, w policyrelay.Write) error {
	p.deactivated = append(p.deactivated, w)
	return p.refuses
}

func (p *managedPolicies) Test(
	_ context.Context, _, _ grn.GRN, test policyrelay.PermissionTest,
) (policyrelay.PermissionResult, error) {
	p.tests = append(p.tests, test)
	return p.result, p.refuses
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
	require.Equal(t, http.StatusNoContent,
		f.do(t, "PATCH", "/orgs/acme/iam-policies/p-1", `{"name":"  Mine \t"}`, owner).Code)
	for _, name := range []string{"", "   ", strings.Repeat("a", policyrelay.NameMax+1), `a\u0000b`, `a\nb`} {
		rec := f.do(t, "PATCH", "/orgs/acme/iam-policies/p-1", `{"name":"`+name+`"}`, owner)
		assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	}

	require.Len(t, relay.renamed, 2)
	assert.Equal(t, "Mine", relay.names[1])
	require.Len(t, relay.deactivated, 1)
	assert.Equal(t, "p-1", relay.renamed[0].ID)
	assert.Equal(t, grn.Org("acme"), relay.deactivated[0].Org)
	assert.Equal(t, "user", relay.deactivated[0].Writer.ServiceType)
}

// Every change a person makes to a stored policy is refused one the
// platform wrote. The relay the fake embeds panics if one is sent.
func TestChangeIamPolicy_RefusesWhatThePlatformWrote(t *testing.T) {
	f := newFixture(t)
	relay := &managedPolicies{writtenByPlatform: "install-0a1b-bot-host"}
	f.server.WithPolicyRelay(relay)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	path := "/orgs/acme/iam-policies/" + relay.writtenByPlatform

	for _, call := range []struct{ method, path, body string }{
		{"POST", path + "/versions", `{"body":{"kind":"permit","text":"x"}}`},
		{"POST", path + "/activate", ""},
		{"POST", path + "/rollback", `{"version":1}`},
		{"DELETE", path, ""},
		{"PATCH", path, `{"name":"n"}`},
		{"POST", path + "/deactivate", ""},
	} {
		rec := f.do(t, call.method, call.path, call.body, owner)
		assert.Equal(t, http.StatusConflict, rec.Code, "%s %s %s", call.method, call.path, rec.Body.String())
	}
	assert.Empty(t, relay.renamed)
	assert.Empty(t, relay.deactivated)
}

func TestManageIamPolicy_AnswersWhoMayNotAndWhatIsNotThere(t *testing.T) {
	calls := []struct{ method, path, body string }{
		{"PATCH", "/orgs/acme/iam-policies/p-1", `{"name":"n"}`},
		{"POST", "/orgs/acme/iam-policies/p-1/deactivate", ""},
		{"POST", testPath, permissionBody(1, "")},
	}
	f := newFixture(t)
	unconfigured := newFixture(t)
	unconfigured.server.WithPolicyRelay(nil)
	relay := &managedPolicies{}
	f.server.WithPolicyRelay(relay)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	other := unconfigured.sessionCookieFor(t, "owner-sub", "Owner")

	for _, call := range calls {
		assert.Equal(t, http.StatusUnauthorized, f.do(t, call.method, call.path, call.body).Code, call.path)
		assert.Equal(t, http.StatusServiceUnavailable,
			unconfigured.do(t, call.method, call.path, call.body, other).Code, call.path)
		for kind, status := range map[errorx.Kind]int{
			errorx.KindPermissionDenied: http.StatusForbidden,
			errorx.KindNotFound:         http.StatusNotFound,
		} {
			relay.refuses = errorx.New(kind, "no")
			assert.Equal(t, status, f.do(t, call.method, call.path, call.body, owner).Code, call.path)
		}
	}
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
			Choices:   &policyrelay.Choices{Actions: []string{"iam:org.read"}},
			UpdatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), UpdatedBy: "grn:root/iam/user/ada",
		},
		{
			ID: "doc-1", Name: "Page", Kind: policyrelay.KindPermit, Status: policyrelay.StatusActive, DefaultVersion: 1,
			Resource:     "grn:acme/iam/document/plan",
			DocumentRule: &policyrelay.DocumentRule{Kind: "listed-only", Actions: []string{"document.read"}},
		},
	}})

	rec := f.do(t, "GET", "/orgs/acme/iam-policies", "", f.sessionCookieFor(t, "owner-sub", "Owner"))

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `[{"id":"p-1","name":"Mine","kind":"permit","status":"active","defaultVersion":2,`+
		`"body":{"kind":"permit","text":"permit;"},`+
		`"choices":{"who":[],"actions":["iam:org.read"],"where":[],"when":[]},"updatedAt":"2026-12-01T00:00:00Z",`+
		`"updatedBy":"grn:root/iam/user/ada"},`+
		`{"id":"doc-1","name":"Page","kind":"permit","status":"active","defaultVersion":1,"resource":"grn:acme/iam/document/plan",`+
		`"documentRule":{"kind":"listed-only","principals":[],"actions":["document.read"]},"updatedBy":""}]`,
		rec.Body.String())
}

// A version says when it was written where the policy service knows.
func TestGetIamPolicy_AnswersWhenEachVersionWasWritten(t *testing.T) {
	f := newFixture(t)
	detail := stored(policyrelay.KindPermit, "Mine", policyrelay.Body{Text: "permit;"})
	detail.Versions = append(detail.Versions, detail.Versions[0])
	detail.Versions[0].CreatedAt = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	f.server.WithPolicyRelay(&storedPolicies{held: map[string]policyrelay.Detail{"p-1": detail}})
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")

	rec := f.do(t, "GET", "/orgs/"+slug+"/iam-policies/p-1", "", owner)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.IamPolicyDetail](t, rec)
	require.Len(t, got.Versions, 2)
	require.NotNil(t, got.Versions[0].CreatedAt)
	assert.True(t, got.Versions[0].CreatedAt.Equal(detail.Versions[0].CreatedAt))
	assert.Nil(t, got.Versions[1].CreatedAt)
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

func TestListAuditRecords_AnswersTheNamesARenameMovedBetween(t *testing.T) {
	f := newFixture(t)
	f.server.WithPolicyRelay(&managedPolicies{auditPage: policyrelay.AuditPage{Records: []policyrelay.AuditRecord{
		{ID: 2, Kind: policyrelay.AuditWrite, Outcome: "renamed", NameFrom: "Old", NameTo: "New"},
		{ID: 1, Kind: policyrelay.AuditWrite, Outcome: "created"},
	}}})

	rec := f.do(t, "GET", "/orgs/acme/audit-records", "", f.sessionCookieFor(t, "owner-sub", "Owner"))

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var got struct {
		Records []map[string]any `json:"records"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	require.Len(t, got.Records, 2)
	assert.Equal(t, "Old", got.Records[0]["nameFrom"])
	assert.Equal(t, "New", got.Records[0]["nameTo"])
	assert.NotContains(t, got.Records[1], "nameFrom")
	assert.NotContains(t, got.Records[1], "nameTo")
}

// An old name of a divided action is tested part by part and answered
// under the name asked (ADR-0473 decision 18).
func TestTestPermissions_AnswersADividedActionFromItsParts(t *testing.T) {
	f := newFixture(t)
	relay := &managedPolicies{result: policyrelay.PermissionResult{Answers: []policyrelay.PermissionAnswer{
		{Action: "iam:policy.link", Now: policyrelay.TriedAllow},
		{Action: "iam:group.grant", Now: policyrelay.TriedDeny},
	}}}
	f.server.WithPolicyRelay(relay)
	body := `{"subject":{"type":"Iam::User","grn":"grn:root/iam/user/ada"},` +
		`"resource":{"type":"Iam::Org","grn":"grn:root/iam/org/acme"},"actions":["iam:policy.attach"]}`

	rec := f.do(t, "POST", testPath, body, f.sessionCookieFor(t, "owner-sub", "Owner"))

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, relay.tests, 1)
	assert.Equal(t, []string{"iam:policy.link", "iam:group.grant"}, relay.tests[0].Actions)
	assert.JSONEq(t,
		`{"problems":[],"results":[{"action":"iam:policy.attach","needs":[],"now":"deny"}]}`,
		rec.Body.String())
}
