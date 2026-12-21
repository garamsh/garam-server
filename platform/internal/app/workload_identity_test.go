package app_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/workload"
	connection "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam/lib/grn"
)

const (
	clusterIssuer  = "https://oidc.acme-cluster.example"
	clusterAccount = "system:serviceaccount:garam-system:connector"
)

// workloadIdentity is interface 4's WorkloadIdentity for the cluster's
// issuer, holding one RSA key under kid.
func workloadIdentity(t *testing.T, kid string) map[string]any {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	jwks, err := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
		{Key: &key.PublicKey, KeyID: kid, Algorithm: "RS256", Use: "sig"}}})
	require.NoError(t, err)
	return map[string]any{"kind": "kubernetes", "issuer": clusterIssuer, "subject": clusterAccount,
		"jwks": json.RawMessage(jwks)}
}

func marshal(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}

// TestRegister_HoldsTheWorkloadIdentityItCarries holds REG-9: the
// identity a registration sends is bound beside its key, none sent
// holds none, and one that does not read as WID-1 is refused once the
// token is spent, binding nothing.
func TestRegister_HoldsTheWorkloadIdentityItCarries(t *testing.T) {
	svc, store := newService(t)
	_, err := svc.Register(context.Background(), "192.0.2.1", liveToken, publicJWK(t, current),
		marshal(t, workloadIdentity(t, "k1")))
	require.NoError(t, err)
	require.Len(t, store.identities, 1)
	require.NotNil(t, store.identities[0])
	assert.Equal(t, workload.KindKubernetes, store.identities[0].Kind())
	assert.Equal(t, clusterIssuer, store.identities[0].Issuer())
	assert.Equal(t, clusterAccount, store.identities[0].Subject())

	for _, none := range [][]byte{nil, []byte("null")} {
		_, err = svc.Register(context.Background(), "192.0.2.1", liveToken, publicJWK(t, current), none)
		require.NoError(t, err)
		assert.Nil(t, store.identities[len(store.identities)-1], "none sent holds none: %q", none)
	}

	malformed := workloadIdentity(t, "k1")
	malformed["issuer"] = "http://oidc.acme-cluster.example"
	spent := len(store.spent)
	_, err = svc.Register(context.Background(), "192.0.2.1", liveToken, publicJWK(t, current), marshal(t, malformed))
	assert.ErrorIs(t, err, app.ErrWorkloadIdentityInvalid)
	assert.Len(t, store.spent, spent+1, "the token is spent however the identity fares (REG-3)")
	assert.Len(t, store.bound, 3, "a refused identity binds nothing")
}

// TestSetWorkloadIdentity_NeedsALiveKeysAuthorization holds WID-2 and
// WID-3: the request a live key of the record signed replaces the
// identity whole and answers it, the control, and each way the JWS
// fails to prove that key is refused invalid_proof before the store is
// asked. The dates against the database's clock and the jti's spend
// are the store's, held by the integration tests.
func TestSetWorkloadIdentity_NeedsALiveKeysAuthorization(t *testing.T) {
	svc, store := newService(t)
	identity := workloadIdentity(t, "k2")
	authorization := func(k *rsa.PrivateKey, typ string, claims map[string]any) string {
		return sign(t, k, kid(t, current), typ, claims)
	}
	claims := func(change func(map[string]any)) map[string]any {
		c := requestClaims(workloadIdentityURL, map[string]any{"workloadIdentity": identity})
		if change != nil {
			change(c)
		}
		return c
	}

	with := func(name string, value any) func(map[string]any) {
		return func(c map[string]any) { c[name] = value }
	}
	signed := func(change func(map[string]any)) string {
		return authorization(current, connection.WorkloadIdentityType, claims(change))
	}

	got, err := svc.SetWorkloadIdentity(context.Background(), self,
		authorization(current, connection.WorkloadIdentityType, claims(nil)))
	require.NoError(t, err)
	assert.Equal(t, clusterIssuer, got.Issuer())
	require.Len(t, store.set, 1)
	assert.Equal(t, got, store.set[0])

	for name, jws := range map[string]string{
		"the bearer token alone":       "",
		"signed by another key":        authorization(stranger, connection.WorkloadIdentityType, claims(nil)),
		"of another type":              authorization(current, app.TypeKeyRotation, claims(nil)),
		"for another audience":         signed(with("aud", rotationURL)),
		"of another issuer":            signed(with("iss", "acme")),
		"of another subject":           signed(with("sub", "acme")),
		"living past sixty seconds":    signed(with("exp", time.Now().Add(61*time.Second).Unix())),
		"without a jti":                signed(func(c map[string]any) { delete(c, "jti") }),
		"under a kid the record lacks": sign(t, current, kid(t, stranger), connection.WorkloadIdentityType, claims(nil)),
		"not a compact JWS":            "not.a.jws",
	} {
		// A service each, so the cases stay inside the bound.
		svc, store := newService(t)
		_, err := svc.SetWorkloadIdentity(context.Background(), self, jws)
		assert.ErrorIs(t, err, app.ErrWorkloadIdentityUnproved, name)
		assert.Zero(t, store.setAsked, "no refused request reaches the store: %s", name)
	}
	_, err = svc.SetWorkloadIdentity(context.Background(), grn.New("acme", "user", "ada"),
		authorization(current, connection.WorkloadIdentityType, claims(nil)))
	assert.ErrorIs(t, err, app.ErrWorkloadIdentityUnproved, "a caller that is no instance")
	assert.Len(t, store.set, 1)
}

// TestSetWorkloadIdentity_RefusesAnIdentityNotOfWID1 holds WID-2's
// invalid_request: an authorization over 16 KiB, and a signed one whose
// workloadIdentity is absent or does not read as WID-1.
func TestSetWorkloadIdentity_RefusesAnIdentityNotOfWID1(t *testing.T) {
	testKeys(t)
	malformed := workloadIdentity(t, "k2")
	malformed["subject"] = "connector"
	for name, jws := range map[string]string{
		"no workloadIdentity": sign(t, current, kid(t, current), connection.WorkloadIdentityType,
			requestClaims(workloadIdentityURL, nil)),
		"one not of WID-1": sign(t, current, kid(t, current), connection.WorkloadIdentityType,
			requestClaims(workloadIdentityURL, map[string]any{"workloadIdentity": malformed})),
		"over 16 KiB": strings.Repeat("a", connection.MaxWorkloadIdentityAuthorization+1),
	} {
		svc, store := newService(t)
		_, err := svc.SetWorkloadIdentity(context.Background(), self, jws)
		assert.ErrorIs(t, err, app.ErrWorkloadIdentityInvalid, name)
		assert.Zero(t, store.setAsked, name)
		assert.NotErrorIs(t, err, app.ErrWorkloadIdentityUnproved, name)
	}
}

// TestSetWorkloadIdentity_IsBoundedPerInstanceBeforeAnySignatureIsVerified
// holds the route to RotationsPerInstance, shared with rotations.
func TestSetWorkloadIdentity_IsBoundedPerInstanceBeforeAnySignatureIsVerified(t *testing.T) {
	svc, store := newService(t)
	for range app.RotationsPerInstance {
		_, err := svc.SetWorkloadIdentity(context.Background(), self, "")
		require.ErrorIs(t, err, app.ErrWorkloadIdentityUnproved)
	}
	_, err := svc.SetWorkloadIdentity(context.Background(), self,
		sign(t, current, kid(t, current), connection.WorkloadIdentityType,
			requestClaims(workloadIdentityURL, map[string]any{"workloadIdentity": workloadIdentity(t, "k2")})))
	var exceeded *operator.Exceeded
	require.ErrorAs(t, err, &exceeded)
	assert.Empty(t, store.set)
}

// TestSetWorkloadIdentity_AnswersAListenerServingNoRouteAsGaramsFailure
// holds a listener whose token URL derives no route to refusing every
// request as its own configuration's failure.
func TestSetWorkloadIdentity_AnswersAListenerServingNoRouteAsGaramsFailure(t *testing.T) {
	testKeys(t)
	svc := app.NewService(&credentials{t: t}, app.Config{TokenEndpoint: operator.NewTokenEndpoint(tokenURL, "")})
	_, err := svc.SetWorkloadIdentity(context.Background(), self, "")
	assert.ErrorIs(t, err, app.ErrWorkloadIdentityUnavailable)
}
