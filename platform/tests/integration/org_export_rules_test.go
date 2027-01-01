package integration_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	"github.com/garamsh/garam-server/platform/internal/blob/memory"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	relaygrpc "github.com/garamsh/garam-server/platform/internal/policyrelay/grpc"
	"github.com/garamsh/garam/lib/grn"
)

// companyRules stands for the policy service: it has one of each rule
// and of each record for an organization whose word it knows, and none
// for another. Guardrails of all others that it knows decided on the
// refusal too.
type companyRules map[string]string

func (c companyRules) ExportPolicies(_ context.Context, org grn.GRN, after policyrelay.VersionPlace, _ int) ([]policyrelay.ExportedVersion, error) {
	word := c[org.String()]
	if word == "" || after != (policyrelay.VersionPlace{}) {
		return nil, nil
	}
	at := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	version := func(id string, body policyrelay.Body) policyrelay.ExportedVersion {
		return policyrelay.ExportedVersion{
			PolicyGRN: grn.New(org.Identifier, "policy", word+"-"+id).String(), CreatedAt: at,
			Policy:  policyrelay.Policy{Name: word + "-rule-name-" + id, Kind: body.Kind, Status: policyrelay.StatusDraft, DefaultVersion: 1, UpdatedAt: at, ManagedBy: policyrelay.ManagedByMembers},
			Version: policyrelay.Version{Number: 1, CreatedAt: at, CreatedBy: word + "-rule-writer", Body: body},
		}
	}
	return []policyrelay.ExportedVersion{
		version("link", policyrelay.Body{Kind: policyrelay.KindRoleLink, Link: &policyrelay.RoleLink{
			Role: policyrelay.RoleMember, Scope: policyrelay.ScopeOrganization, Principal: grn.New(org.Identifier, "group", word+"-rule-principal"), Resource: org,
		}}),
		version("permit", policyrelay.Body{Kind: policyrelay.KindPermit, Text: word + "-rule-text"}),
	}, nil
}

func (c companyRules) ExportRecords(_ context.Context, org grn.GRN, after int64, _ int) ([]policyrelay.AuditRecord, error) {
	word := c[org.String()]
	if word == "" || after != 0 {
		return nil, nil
	}
	at := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	bot := grn.New(org.Identifier, "bot", word+"-record-bot").String()
	// The owner that newRegistrationWorld makes, who has a name.
	owner := grnOf("user", org.Identifier+"-owner").String()
	decided := []string{word + "-record-decided"}
	for other, its := range c {
		if other != org.String() {
			decided = append(decided, other+"/"+grn.New(its, "policy", its+"-guardrail").String())
		}
	}
	return []policyrelay.AuditRecord{
		{ID: 1, Kind: policyrelay.AuditWrite, FirstAt: at, Subject: owner, Resource: word + "-record-rule", Outcome: "renamed", NameFrom: word + "-record-before", NameTo: word + "-record-after", VersionFrom: 1, VersionTo: 2, Change: "1"},
		{ID: 2, Kind: policyrelay.AuditDenial, FirstAt: at, LastAt: at, Count: 1, Subject: owner, Actor: bot, Askers: []string{word + "-record-asker", owner}, Action: "iam:bot.watch", Resource: word + "-record-resource", Outcome: "deny", PolicyIDs: decided},
	}, nil
}

// companyRuleWords are what companyRules says of an organization, behind
// its word.
var companyRuleWords = []string{
	"-rule-name-link", "-rule-name-permit", "-rule-writer", "-rule-principal", "-rule-text",
	"-record-rule", "-record-before", "-record-after", "-record-bot", "-record-asker", "-record-resource", "-record-decided",
}

// TestOrgExport_IsNotReadyWhileThePolicyServiceIsAway has nothing where
// the policy service should be: the file waits for it, and fails in the
// end.
func TestOrgExport_IsNotReadyWhileThePolicyServiceIsAway(t *testing.T) {
	conn, err := grpc.NewClient("127.0.0.1:1", grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	w, store := newExportWorld(t, "exportnorules"), memory.New()
	e := w.prepare(t)
	asked := &counting{Exporter: relaygrpc.New(policyv1.NewPolicyServiceClient(conn))}
	pace := exportPace
	pace.Patience = 100 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		orgexport.NewService(w.rows, store, []orgexport.Part{w.orgs, policyrelay.NewExport(asked, w.users)}, exportRoom, pace).Run(ctx)
	}()
	t.Cleanup(func() { cancel(); <-done })

	failed := w.becomes(t, e.ID, orgexport.Failed)

	assert.Nil(t, failed.ReadyAt)
	assert.Greater(t, asked.calls.Load(), int32(orgexport.MaxFailures), "each try asks again while it waits")
}

// counting counts what the policy service is asked for its policies.
type counting struct {
	policyrelay.Exporter
	calls atomic.Int32
}

func (c *counting) ExportPolicies(ctx context.Context, org grn.GRN, after policyrelay.VersionPlace, limit int) ([]policyrelay.ExportedVersion, error) {
	c.calls.Add(1)
	return c.Exporter.ExportPolicies(ctx, org, after, limit)
}
