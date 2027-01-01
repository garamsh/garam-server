package integration_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
)

// TestBotTrustPolicy_IsKeptForTheOrganizationAndWakesItsInstances holds
// the trusted signers' store (garam-server#45, DECL-17, REP-13): an
// organization keeps none until one is put, each of its instances reads
// it, a put and a delete wake every instance's polls, and what an
// instance reported of its cluster's policy is answered with its access.
func TestBotTrustPolicy_IsKeptForTheOrganizationAndWakesItsInstances(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := pool(t)
	s := botpg.New(p, keySpace(t, p))
	records := declarationRecords(t, p, 2)
	reported, quiet := records[0], records[1]
	acme := grn.Org(reported.Organization)

	kept, err := s.TrustPolicy(ctx, acme)
	require.NoError(t, err)
	assert.Nil(t, kept, "an organization keeps none until one is put")
	kept, err = s.InstanceTrustPolicy(ctx, reported)
	require.NoError(t, err)
	assert.Nil(t, kept)

	wakes := bot.NewWakes()
	woken, stop := wakes.Subscribe(quiet)
	defer stop()
	go func() { _ = botpg.ListenDeclarations(ctx, botpg.New(p, keySpace(t, p)), wakes) }()
	policy := bot.TrustPolicy{RequireSignature: true}
	policy.Cosign.PublicKeys = []string{"-----BEGIN PUBLIC KEY-----\nk\n-----END PUBLIC KEY-----\n"}
	// The listener's LISTEN may follow the first put, so the put is
	// repeated until one is heard.
	deadline := time.After(20 * time.Second)
	for heard := false; !heard; {
		require.NoError(t, s.PutTrustPolicy(ctx, acme, policy))
		select {
		case <-woken:
			heard = true
		case <-time.After(200 * time.Millisecond):
		case <-deadline:
			t.Fatal("a put woke no poll of the organization's instances")
		}
	}
	kept, err = s.InstanceTrustPolicy(ctx, quiet)
	require.NoError(t, err)
	assert.Equal(t, &policy, kept)

	require.NoError(t, s.KeepReport(ctx, reported, bot.Report{ObservedAt: time.Now(),
		Connector: bot.ReportConnector{Version: "0.11.0", Mode: "apply", Namespaces: []string{},
			TrustPolicyAccess: bot.TrustPolicyAccessRead, TrustPolicy: json.RawMessage(`{"notation":{"identities":["*"]}}`)},
		Declarations: []bot.DeclarationOutcome{}, Objects: []bot.ReportedObject{}}))
	instances, err := s.InstanceTrustPolicies(ctx, acme)
	require.NoError(t, err)
	require.Len(t, instances, 1, "an instance that never reported is left out")
	assert.Equal(t, reported, instances[0].Instance)
	assert.Equal(t, bot.TrustPolicyAccessRead, instances[0].Access)
	assert.JSONEq(t, `{"notation":{"identities":["*"]}}`, string(instances[0].Policy))

	select {
	case <-woken:
	default:
	}
	require.NoError(t, s.DeleteTrustPolicy(ctx, acme))
	select {
	case <-woken:
	case <-time.After(20 * time.Second):
		t.Fatal("a delete woke no poll of the organization's instances")
	}
	kept, err = s.TrustPolicy(ctx, acme)
	require.NoError(t, err)
	assert.Nil(t, kept)

	assert.ErrorIs(t, s.PutTrustPolicy(ctx, grn.Org("nobody"), policy), org.ErrOrgNotFound)
	_, err = s.InstanceTrustPolicy(ctx, grn.New(reported.Organization, app.InstanceType, "0000000000000000"))
	assert.ErrorIs(t, err, app.ErrInstanceNotFound)
}
