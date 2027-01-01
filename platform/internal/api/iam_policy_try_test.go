package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// triedPolicies is the policy relay as far as a trial and a check ask it.
type triedPolicies struct {
	checkedDrafts
	answer policyrelay.TrialResult
	err    error
	trials []policyrelay.Trial
}

func (p *triedPolicies) Try(
	_ context.Context, _, _ grn.GRN, trial policyrelay.Trial,
) (policyrelay.TrialResult, error) {
	p.trials = append(p.trials, trial)
	return p.answer, p.err
}

const (
	tryPath  = "/orgs/acme/iam-policies/try"
	tryDraft = `{"kind":"permit","text":"permit (principal, action, resource);",` +
		`"subject":{"type":"Iam::User","grn":"grn:root/iam/user/ada"},"action":"iam:bot.tool-call",` +
		`"resource":{"type":"Iam::Bot","grn":"grn:acme/iam/bot/b"}}`
)

func TestTryIamPolicy_RelaysTheTrialAndAnswersBothDecisions(t *testing.T) {
	f := newFixture(t)
	relay := &triedPolicies{answer: policyrelay.TrialResult{Now: policyrelay.TriedDeny, Applied: policyrelay.TriedUnknown}}
	f.server.WithPolicyRelay(relay)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")

	rec := f.do(t, "POST", tryPath, tryDraft, owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"problems":[],"needs":[],"now":"deny","applied":"unknown"}`, rec.Body.String())

	replacing := tryDraft[:len(tryDraft)-1] + `,"policy":"p1","context":{"tool":"search"}}`
	require.Equal(t, http.StatusOK, f.do(t, "POST", tryPath, replacing, owner).Code)

	require.Len(t, relay.trials, 2)
	assert.Equal(t, policyrelay.Trial{
		Kind: policyrelay.KindPermit, Text: "permit (principal, action, resource);",
		Subject:  policyrelay.Entity{Type: "Iam::User", ID: "grn:root/iam/user/ada"},
		Action:   "iam:bot.tool-call",
		Resource: policyrelay.Entity{Type: "Iam::Bot", ID: "grn:acme/iam/bot/b"},
	}, relay.trials[0])
	assert.Equal(t, "grn:acme/iam/policy/p1", relay.trials[1].Policy)
	assert.Equal(t, map[string]string{"tool": "search"}, relay.trials[1].Context)
}

func TestTryIamPolicy_WithProblemsOrNeedsAnswersNoDecision(t *testing.T) {
	f := newFixture(t)
	f.server.WithPolicyRelay(&triedPolicies{answer: policyrelay.TrialResult{
		Problems: []policyrelay.Problem{{Message: "unexpected token", Line: 2, Column: 5}},
		Needs:    []string{"tool"},
	}})

	rec := f.do(t, "POST", tryPath, tryDraft, f.sessionCookieFor(t, "owner-sub", "Owner"))

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t,
		`{"problems":[{"message":"unexpected token","line":2,"column":5}],"needs":["tool"]}`,
		rec.Body.String())
}

func TestTryIamPolicy_RefusesARoleLinkAndCarriesTheServicesRefusal(t *testing.T) {
	f := newFixture(t)
	relay := &triedPolicies{err: errorx.New(errorx.KindNotFound, "there is nothing here for you to try")}
	f.server.WithPolicyRelay(relay)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")

	link := f.do(t, "POST", tryPath,
		`{"kind":"role-link","text":"x","subject":{"type":"a","grn":"b"},"action":"a","resource":{"type":"a","grn":"b"}}`, owner)
	assert.Equal(t, http.StatusBadRequest, link.Code, link.Body.String())
	assert.Empty(t, relay.trials)

	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", tryPath, tryDraft, owner).Code)
}

// Trials and checks draw on one bound, and a refused trial counts.
func TestTryIamPolicy_SharesOnePersonsBoundWithChecks(t *testing.T) {
	f := newFixture(t)
	relay := &triedPolicies{err: errorx.New(errorx.KindPermissionDenied, "not a writer")}
	f.server.WithPolicyRelay(relay)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	for range api.PolicyChecksPerMinute {
		require.Equal(t, http.StatusForbidden, f.do(t, "POST", tryPath, tryDraft, owner).Code)
	}

	check := f.do(t, "POST", checkPath, textDraft, owner)
	trial := f.do(t, "POST", tryPath, tryDraft, owner)

	assert.Equal(t, http.StatusTooManyRequests, check.Code)
	assert.Equal(t, http.StatusTooManyRequests, trial.Code)
	assert.Len(t, relay.trials, api.PolicyChecksPerMinute)
	assert.Empty(t, relay.asked)
}

func TestTryIamPolicy_AnswersForABotsOwnerWhereThatDiffers(t *testing.T) {
	f := newFixture(t)
	f.server.WithPolicyRelay(&triedPolicies{answer: policyrelay.TrialResult{
		Now: policyrelay.TriedAllow, Applied: policyrelay.TriedAllow,
		ForOwner: &policyrelay.TriedPair{Now: policyrelay.TriedAllow, Applied: policyrelay.TriedDeny},
	}})
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")

	rec := f.do(t, "POST", tryPath, tryDraft, owner)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"problems":[],"needs":[],"now":"allow","applied":"allow",`+
		`"forOwner":{"now":"allow","applied":"deny"}}`, rec.Body.String())
}

// partTried answers each part of a trial from what is said of it.
type partTried struct {
	triedPolicies
	deny string
}

func (p *partTried) Try(
	_ context.Context, _, _ grn.GRN, trial policyrelay.Trial,
) (policyrelay.TrialResult, error) {
	p.trials = append(p.trials, trial)
	decided := policyrelay.TriedAllow
	if trial.Action == p.deny {
		decided = policyrelay.TriedDeny
	}
	return policyrelay.TrialResult{Now: policyrelay.TriedAllow, Applied: decided}, nil
}

// An old name of a divided action is tried part by part, and a denial
// of any part denies it (ADR-0473 decision 18).
func TestTryIamPolicy_TriesEachPartOfADividedAction(t *testing.T) {
	f := newFixture(t)
	relay := &partTried{deny: "iam:org.member-remove"}
	f.server.WithPolicyRelay(relay)
	body := `{"kind":"permit","text":"x","action":"iam:org.invite",` +
		`"subject":{"type":"Iam::User","grn":"grn:root/iam/user/ada"},` +
		`"resource":{"type":"Iam::Org","grn":"grn:root/iam/org/acme"}}`

	rec := f.do(t, "POST", tryPath, body, f.sessionCookieFor(t, "owner-sub", "Owner"))

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"problems":[],"needs":[],"now":"allow","applied":"deny"}`, rec.Body.String())
	var asked []string
	for _, trial := range relay.trials {
		asked = append(asked, trial.Action)
	}
	assert.Equal(t, []string{
		"iam:org.invitation-manage", "iam:org.member-role",
		"iam:org.member-suspend", "iam:org.member-remove",
	}, asked)
}
