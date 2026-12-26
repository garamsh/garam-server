package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// checkedDrafts is the policy relay as far as a check asks it: what was
// asked, and the one answer it gives.
type checkedDrafts struct {
	policyrelay.Service
	answer policyrelay.Report
	err    error
	asked  []policyrelay.Draft
	kinds  []policyrelay.Kind
}

func (c *checkedDrafts) Check(
	_ context.Context, _, _ grn.GRN, kind policyrelay.Kind, draft policyrelay.Draft,
) (policyrelay.Report, error) {
	c.asked, c.kinds = append(c.asked, draft), append(c.kinds, kind)
	return c.answer, c.err
}

const (
	checkPath = "/orgs/acme/iam-policies/check"
	textDraft = `{"kind":"permit","text":"permit (principal, action, resource);"}`
)

func TestCheckIamPolicy_RelaysTheDraftAndAnswersTheReport(t *testing.T) {
	ada := policyrelay.Entity{Type: "Iam::User", ID: "grn:root/iam/user/ada"}
	org := policyrelay.Entity{Type: "Iam::Org", ID: "grn:acme/iam/org/acme"}
	choices := policyrelay.Choices{
		Who: []policyrelay.Target{
			{Entity: &ada}, {Within: &org}, {Kind: "Iam::Bot"}, {Kind: "Iam::User", Within: &org},
		},
		Actions: []string{"iam:org.read"},
		Where:   []policyrelay.Target{{Within: &org}},
		When:    []policyrelay.Condition{{Key: "tool", Value: "search"}},
	}
	f := newFixture(t)
	relay := &checkedDrafts{answer: policyrelay.Report{Choices: &choices, Text: "laid out"}}
	f.server.WithPolicyRelay(relay)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")

	rec := f.do(t, "POST", checkPath, textDraft, owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.IamPolicyCheckResult](t, rec)
	assert.Empty(t, got.Problems)
	assert.Equal(t, "laid out", *got.Text)
	require.NotNil(t, got.Choices)

	// What a check answered is a draft a check takes, unchanged.
	sent := `{"kind":"guardrail","choices":` + jsonOf(t, got.Choices) + `}`
	require.Equal(t, http.StatusOK, f.do(t, "POST", checkPath, sent, owner).Code)

	require.Len(t, relay.asked, 2)
	assert.Equal(t, "permit (principal, action, resource);", *relay.asked[0].Text)
	assert.Nil(t, relay.asked[0].Choices)
	assert.Equal(t, choices, *relay.asked[1].Choices)
	assert.Nil(t, relay.asked[1].Text)
	assert.Equal(t, []policyrelay.Kind{policyrelay.KindPermit, policyrelay.KindGuardrail}, relay.kinds)
}

func TestCheckIamPolicy_WithProblemsAnswersNoChoicesAndNoText(t *testing.T) {
	f := newFixture(t)
	f.server.WithPolicyRelay(&checkedDrafts{answer: policyrelay.Report{
		Problems: []policyrelay.Problem{{Message: "unexpected token", Line: 2, Column: 5}, {Message: "no action"}},
		Choices:  &policyrelay.Choices{}, Text: "not to be shown",
	}})
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")

	rec := f.do(t, "POST", checkPath, textDraft, owner)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t,
		`{"problems":[{"message":"unexpected token","line":2,"column":5},{"message":"no action"}]}`,
		rec.Body.String())
}

func TestCheckIamPolicy_RefusesWhatIsNoDraft(t *testing.T) {
	lists := `"actions":[],"where":[],"when":[]`
	for name, body := range map[string]string{
		"a role link":     `{"kind":"role-link","text":"x"}`,
		"neither form":    `{"kind":"permit"}`,
		"both forms":      `{"kind":"permit","text":"x","choices":{"who":[],` + lists + `}}`,
		"a list left out": `{"kind":"permit","choices":{` + lists + `}}`,
		"an empty choice": `{"kind":"permit","choices":{"who":[{}],` + lists + `}}`,
		"an empty kind":   `{"kind":"permit","choices":{"who":[{"kind":""}],` + lists + `}}`,
		"one entity and all in one": `{"kind":"permit","choices":{"who":[{"entity":{"type":"a","grn":"b"},` +
			`"within":{"type":"a","grn":"b"}}],` + lists + `}}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			relay := &checkedDrafts{}
			f.server.WithPolicyRelay(relay)

			rec := f.do(t, "POST", checkPath, body, f.sessionCookieFor(t, "owner-sub", "Owner"))

			assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			assert.Empty(t, relay.asked)
		})
	}
}

func TestCheckIamPolicy_CarriesTheServicesRefusal(t *testing.T) {
	f := newFixture(t)
	f.server.WithPolicyRelay(&checkedDrafts{err: errorx.New(errorx.KindPermissionDenied, "not a writer")})

	rec := f.do(t, "POST", checkPath, textDraft, f.sessionCookieFor(t, "owner-sub", "Owner"))

	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
}

func TestCheckIamPolicy_BoundsOnePersonsChecks(t *testing.T) {
	f := newFixture(t)
	relay := &checkedDrafts{}
	f.server.WithPolicyRelay(relay)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	for range api.PolicyChecksPerMinute {
		require.Equal(t, http.StatusOK, f.do(t, "POST", checkPath, textDraft, owner).Code)
	}

	past := f.do(t, "POST", checkPath, textDraft, owner)
	other := f.do(t, "POST", checkPath, textDraft, f.sessionCookieFor(t, "other-sub", "Other"))

	assert.Equal(t, http.StatusTooManyRequests, past.Code)
	assert.NotEmpty(t, past.Header().Get("Retry-After"))
	assert.Equal(t, http.StatusOK, other.Code)
	assert.Len(t, relay.asked, api.PolicyChecksPerMinute+1)
}
