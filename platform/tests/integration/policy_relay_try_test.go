//go:build policyservice

package integration_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
)

// TestPolicyRelay_ATrialAnswersBothDecisionsAndStoresNoPolicy tries a
// guardrail that would take a member's read away (ADR-0430): both
// decisions are answered, the trial is recorded as one, no policy is
// stored, and a member who writes no policy is refused.
func TestPolicyRelay_ATrialAnswersBothDecisionsAndStoresNoPolicy(t *testing.T) {
	s := newRelayStack(t, realRelay)
	bob := "grn:root/iam/user/bob"
	raw, err := json.Marshal(map[string]any{
		"kind": "guardrail", "text": `forbid (principal, action == Iam::Action::"org.read", resource);`,
		"subject":  map[string]string{"type": "Iam::User", "grn": bob},
		"action":   "iam:org.read",
		"resource": map[string]string{"type": "Iam::Org", "grn": s.acme.String()},
	})
	require.NoError(t, err)
	trial := string(raw)
	before := s.ids(t)

	status, got := s.send(t, http.MethodPost, "/try", s.owner, trial)
	require.Equal(t, http.StatusOK, status, got)
	var result apigen.IamPolicyTrialResult
	require.NoError(t, json.Unmarshal([]byte(got), &result))
	require.Empty(t, result.Problems, got)
	require.NotNil(t, result.Now, got)
	require.NotNil(t, result.Applied, got)
	assert.Equal(t, apigen.IamPolicyTrialDecision("allow"), *result.Now)
	assert.Equal(t, apigen.IamPolicyTrialDecision("deny"), *result.Applied)
	assert.Equal(t, before, s.ids(t), "nothing is stored")

	status, got = s.send(t, http.MethodPost, "/try", s.other, trial)
	assert.Equal(t, http.StatusForbidden, status, "a member writes no guardrail: %s", got)

	status, got = s.auditRecords(t, s.owner, "?pageSize=1")
	require.Equal(t, http.StatusOK, status, got)
	var page apigen.AuditRecordPage
	require.NoError(t, json.Unmarshal([]byte(got), &page))
	require.Len(t, page.Records, 1)
	record := page.Records[0]
	assert.Equal(t, apigen.AuditRecordKind("trial"), record.Kind, got)
	assert.Equal(t, bob, record.Subject)
	require.NotNil(t, record.Trial, got)
	assert.Equal(t, s.ownerGRN.String(), record.Trial.By)
	assert.Equal(t, apigen.IamPolicyTrialDecision("deny"), record.Trial.Applied)
}
