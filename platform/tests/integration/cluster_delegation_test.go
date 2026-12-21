package integration_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/audit"
	auditpg "github.com/garamsh/garam-server/platform/internal/audit/postgres"
	"github.com/garamsh/garam-server/platform/internal/workload"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// workloadIdentity is a cluster OIDC issuer's identity holding n fresh
// keys, kid0 to kid<n-1>.
func workloadIdentity(t *testing.T, kind workload.Kind, issuer, subject string, n int) workload.Identity {
	t.Helper()
	set := jose.JSONWebKeySet{}
	for i := range n {
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		require.NoError(t, err)
		set.Keys = append(set.Keys, jose.JSONWebKey{Key: &key.PublicKey, KeyID: "kid" + string(rune('0'+i)),
			Algorithm: string(jose.RS256), Use: "sig"})
	}
	raw, err := json.Marshal(set)
	require.NoError(t, err)
	id, err := workload.NewIdentity(kind, issuer, subject, raw)
	require.NoError(t, err)
	return id
}

// TestClusterDelegation_AWorkloadIdentityIsRecordedReplacedAndRead
// holds the record of ADR-0362 decision 8 (REG-9, WID-3): a
// registration that sends none holds none, one that sends one holds
// it, the route replaces it whole, and a registration again without
// one holds none in place of it.
func TestClusterDelegation_AWorkloadIdentityIsRecordedReplacedAndRead(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := apppg.New(p)
	key := connectorKeys(t)[0]
	g := registeredCluster(t, p, s, key)

	_, err := s.WorkloadIdentity(ctx, g)
	require.ErrorIs(t, err, app.ErrWorkloadIdentityNotFound)

	first := workloadIdentity(t, workload.KindKubernetes, "https://oidc.cluster.test",
		"system:serviceaccount:garam:connector", 1)
	require.NoError(t, s.BindKey(ctx, g, key, &first))
	got, err := s.WorkloadIdentity(ctx, g)
	require.NoError(t, err)
	assert.Equal(t, first.Kind(), got.Kind())
	assert.Equal(t, first.Issuer(), got.Issuer())
	assert.Equal(t, first.Subject(), got.Subject())
	assertSameKeys(t, first, got)

	rotated := workloadIdentity(t, workload.KindSPIFFE, "spiffe://cluster.test",
		"spiffe://cluster.test/ns/garam/sa/connector", 2)
	live := liveKey(t, s, g, key)
	require.NoError(t, s.SetWorkloadIdentity(ctx, g, rotated, signed(t, g, live.ID, "wid-1")))
	got, err = s.WorkloadIdentity(ctx, g)
	require.NoError(t, err)
	assert.Equal(t, workload.KindSPIFFE, got.Kind())
	assertSameKeys(t, rotated, got)
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM instance_workload_identities WHERE instance_grn = $1", g.String()))

	require.NoError(t, s.BindKey(ctx, g, key, nil))
	_, err = s.WorkloadIdentity(ctx, g)
	assert.ErrorIs(t, err, app.ErrWorkloadIdentityNotFound, "a registration without one holds none")
}

// TestClusterDelegation_AWorkloadIdentityRequestIsAdmittedOnce holds
// WID-2 at the store: the request's jti is spent once, a request signed
// by a key the record no longer holds live and an untimely one are
// refused unproved, and none of them replaces the identity.
func TestClusterDelegation_AWorkloadIdentityRequestIsAdmittedOnce(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := apppg.New(p)
	keys := connectorKeys(t)
	g := registeredCluster(t, p, s, keys[0])
	first := workloadIdentity(t, workload.KindKubernetes, "https://oidc.cluster.test",
		"system:serviceaccount:garam:connector", 1)
	other := workloadIdentity(t, workload.KindKubernetes, "https://oidc.cluster.test",
		"system:serviceaccount:garam:other", 1)
	live := liveKey(t, s, g, keys[0])

	require.NoError(t, s.SetWorkloadIdentity(ctx, g, first, signed(t, g, live.ID, "wid-a")))
	assert.ErrorIs(t, s.SetWorkloadIdentity(ctx, g, other, signed(t, g, live.ID, "wid-a")),
		app.ErrWorkloadIdentityUnproved, "a repeated jti")

	expired := signed(t, g, live.ID, "wid-b")
	expired.IssuedAt, expired.ExpiresAt = time.Now().Add(-3*time.Minute), time.Now().Add(-2*time.Minute)
	assert.ErrorIs(t, s.SetWorkloadIdentity(ctx, g, other, expired), app.ErrWorkloadIdentityUnproved, "an expired request")

	require.NoError(t, s.BindKey(ctx, g, keys[1], &first))
	assert.ErrorIs(t, s.SetWorkloadIdentity(ctx, g, other, signed(t, g, live.ID, "wid-c")),
		app.ErrWorkloadIdentityUnproved, "a key withdrawn by the registration since")

	got, err := s.WorkloadIdentity(ctx, g)
	require.NoError(t, err)
	assert.Equal(t, first.Subject(), got.Subject(), "no refused request replaced the identity")
}

func assertSameKeys(t *testing.T, want, got workload.Identity) {
	t.Helper()
	wantSet, err := want.JWKS()
	require.NoError(t, err)
	gotSet, err := got.JWKS()
	require.NoError(t, err)
	assert.JSONEq(t, string(wantSet), string(gotSet))
}

// TestClusterDelegation_ABotAssertionsJTIIsSpentOncePerInstance holds
// check 6's replay refusal at the store: a jti is spent once for its
// instance, and another instance's equal jti is its own.
func TestClusterDelegation_ABotAssertionsJTIIsSpentOncePerInstance(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := apppg.New(p)
	records := declarationRecords(t, p, 2)
	g, other := records[0], records[1]
	require.NoError(t, s.BindKey(ctx, g, connectorKeys(t)[0], nil))
	require.NoError(t, s.BindKey(ctx, other, connectorKeys(t)[1], nil))
	until := time.Now().Add(time.Minute)

	require.NoError(t, s.SpendJTI(ctx, g, "assertion-1", until))
	err := s.SpendJTI(ctx, g, "assertion-1", until)
	assert.ErrorIs(t, err, app.ErrJTISpent)
	assert.True(t, errorx.IsKind(err, errorx.KindUnauthenticated), "%v", err)
	assert.NoError(t, s.SpendJTI(ctx, other, "assertion-1", until), "another instance's jti is its own")
	assert.NoError(t, s.SpendJTI(ctx, g, "assertion-2", until), "control: a fresh jti is spent")
}

// TestClusterDelegation_AnExchangesEventNamesOwnerDeviceAndAudience
// holds ADR-0362 decision 4's credential event at the store, issued and
// refused, and that no other event may carry those names.
func TestClusterDelegation_AnExchangesEventNamesOwnerDeviceAndAudience(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := apppg.New(p)
	device := registeredCluster(t, p, s, connectorKeys(t)[0])
	owner := grn.Org(device.Organization)
	placed := grn.New(device.Organization, "bot", "decl-a")
	named := audit.Delegation{Owner: owner, Device: device, Audience: "codehub.test"}
	events := auditpg.NewCredentialStore(p)

	now := time.Now().UTC().Truncate(time.Second)
	require.NoError(t, events.RecordCredential(ctx, audit.DelegationIssued(placed, named,
		audit.Validity{NotBefore: now, NotAfter: now.Add(10 * time.Minute)})))
	require.NoError(t, events.RecordCredential(ctx, audit.DelegationRefused(device,
		audit.Delegation{Owner: owner, Device: device, Audience: "codehub.test"}, errorx.KindInvalidArgument)))

	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM audit_credential_events
		WHERE credential = 'bot_delegation' AND outcome = 'issued' AND subject_grn = $1
		AND owner_grn = $2 AND device_grn = $3 AND audience = 'codehub.test'`,
		placed.String(), owner.String(), device.String()))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM audit_credential_events
		WHERE credential = 'bot_delegation' AND outcome = 'refused' AND subject_grn = $1 AND device_grn = $1`,
		device.String()))

	_, err := p.Exec(ctx, `INSERT INTO audit_credential_events
		(subject_grn, org_grn, credential, action, outcome, recorded_at, device_grn)
		VALUES ($1, $2, 'bot_access_token', 'issue', 'issued', now(), $1)`, device.String(), owner.String())
	assert.Error(t, err, "an event of another credential names no device")
}
