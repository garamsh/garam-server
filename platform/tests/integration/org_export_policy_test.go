//go:build policyservice

package integration_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/blob/memory"
	"github.com/garamsh/garam-server/platform/internal/cli"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	relaygrpc "github.com/garamsh/garam-server/platform/internal/policyrelay/grpc"
)

// TestOrgExport_HasTheRulesAndRecordsThatItsOwnerMayNotRead has an
// owner who forbade themselves to read rules and records. The file they
// ask for has every one of them, with its versions, and none of another
// organization's.
func TestOrgExport_HasTheRulesAndRecordsThatItsOwnerMayNotRead(t *testing.T) {
	s := newRelayStack(t, realRelay)
	status, got := s.create(t, s.owner, textBody("permit", relayPermit))
	require.Equal(t, http.StatusCreated, status, got)
	permit := policyID(t, got)
	second := strings.Replace(relayPermit, "bot.read", "bot.watch", 1)
	status, got = s.send(t, http.MethodPost, "/"+permit+"/versions", s.owner, `{"body":`+textBody("permit", second)+`}`)
	require.Less(t, status, 300, got)
	status, got = s.create(t, s.other, textBody("permit", relayPermit))
	require.Equal(t, http.StatusForbidden, status, "a member's write is the refusal to record: %s", got)
	blind := `forbid (principal == Iam::User::"` + s.ownerGRN.String() + `", action in [Iam::Action::"policy.read", Iam::Action::"audit.read"], resource);`
	status, got = s.create(t, s.owner, textBody("guardrail", blind))
	require.Equal(t, http.StatusCreated, status, got)
	guardrail := policyID(t, got)
	status, got = s.send(t, http.MethodPost, "/"+guardrail+"/activate", s.owner, "")
	require.Less(t, status, 300, got)
	// The stack reads the rules as their owner when it clears them away.
	t.Cleanup(func() {
		status, got := s.send(t, http.MethodDelete, "/"+guardrail, s.admin, "")
		assert.Equal(t, http.StatusNoContent, status, got)
	})
	// Control: what answers a reader leaves it all out.
	status, _ = s.send(t, http.MethodGet, "", s.owner, "")
	require.Equal(t, http.StatusForbidden, status)
	status, _ = s.auditRecords(t, s.owner, "")
	require.Equal(t, http.StatusForbidden, status)

	p := s.rp.pool
	e := exportWorldOf(t, registrationWorldOver(t, p, s.acme, s.ownerGRN))
	store := memory.New()
	export := e.prepare(t)
	e.serve(t, store, cli.CompanyParts(p, documentpg.New(p, yjsEngine(t), spaceKeys(t)), memory.New(), relaygrpc.New(s.rp.client))...)
	e.becomes(t, export.ID, orgexport.Ready)
	unpacked := e.unpack(t, store, export.ID)

	var rules []struct {
		GRN      string
		Versions []struct{ Text string }
	}
	require.NoError(t, json.Unmarshal([]byte(unpacked["organization/rules.json"]), &rules))
	texts := map[string][]string{}
	for _, r := range rules {
		assert.True(t, strings.HasPrefix(r.GRN, "grn:acme/"), r.GRN)
		for _, v := range r.Versions {
			texts[r.GRN] = append(texts[r.GRN], v.Text)
		}
	}
	assert.Equal(t, []string{relayPermit, second}, texts[policyRef(permit)])
	assert.Equal(t, []string{blind}, texts[policyRef(guardrail)])

	events := map[string]bool{}
	for text := range strings.Lines(unpacked["records/rules-and-refusals.jsonl"]) {
		var line struct {
			Event, Result string
			Who           struct{ GRN, Name string }
			Item          struct{ GRN string }
		}
		require.NoError(t, json.Unmarshal([]byte(text), &line), text)
		events[line.Event+" "+line.Result+" "+line.Item.GRN+" "+line.Who.Name] = true
		assert.NotContains(t, text, "/rival", "a record of another organization")
	}
	for _, want := range []string{
		"rule.created allowed " + policyRef(permit) + " ada",
		"rule.version-added allowed " + policyRef(permit) + " ada",
		"rule.activated allowed " + policyRef(guardrail) + " ada",
		"iam:permit.write denied " + s.acme.String() + " bob",
		"iam:policy.read denied " + s.acme.String() + " ada",
	} {
		assert.True(t, events[want], "%s: %v", want, events)
	}
}
