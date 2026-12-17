package api_test

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"net/http"
	"sync"
	"testing"

	"github.com/garamsh/mvmd/lib/machineapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/modelkey"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
)

// keyGateway is a Machine API that keeps the secrets put in it.
type keyGateway struct {
	mu      sync.Mutex
	keys    []machineapi.GatewayKey
	secrets map[string]machineapi.SecretRequest
}

func (g *keyGateway) Caller() string { return "garam" }
func (g *keyGateway) GatewayKeys(context.Context) ([]machineapi.GatewayKey, error) {
	return g.keys, nil
}
func (g *keyGateway) PutSecret(_ context.Context, name string, r machineapi.SecretRequest) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.secrets[name] = r
	return nil
}
func (g *keyGateway) DeleteSecret(_ context.Context, name string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.secrets, name)
	return nil
}

// keyStore keeps keys in memory, sealed values included.
type keyStore struct {
	mu   sync.Mutex
	keys map[string]modelkey.Stored
}

func (s *keyStore) Put(_ context.Context, k modelkey.Stored) (modelkey.Key, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, held := s.keys[k.Org.String()+k.Name]
	s.keys[k.Org.String()+k.Name] = k
	return k.Key, !held, nil
}
func (s *keyStore) List(_ context.Context, o grn.GRN) ([]modelkey.Key, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []modelkey.Key{}
	for _, k := range s.keys {
		if k.Org == o {
			out = append(out, k.Key)
		}
	}
	return out, nil
}
func (s *keyStore) Get(_ context.Context, o grn.GRN, name string) (modelkey.Key, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, ok := s.keys[o.String()+name]
	if !ok {
		return modelkey.Key{}, modelkey.ErrNotFound
	}
	return k.Key, nil
}
func (s *keyStore) Delete(_ context.Context, o grn.GRN, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.keys[o.String()+name]; !ok {
		return modelkey.ErrNotFound
	}
	delete(s.keys, o.String()+name)
	return nil
}

// TestModelKeys_AreEnteredByAnAdministratorAndNeverAnswered holds
// ADR-0307 at the browser route: a server without clusters answers
// unavailable; a person without iam:org.update cannot enter a key; an
// administrator enters one, which is put sealed and answered without
// its value, replaced, listed and deleted.
func TestModelKeys_AreEnteredByAnAdministratorAndNeverAnswered(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	path := "/orgs/" + slug + "/model-keys"
	body := `{"cluster":"default","value":"sk-ant-secret","provider":"anthropic","allowedModels":["claude-sonnet-4-5"]}`

	f.permit(permission{userGRNOf("owner-sub"), org.ActionOrgUpdate}, permission{userGRNOf("owner-sub"), org.ActionOrgRead})
	assert.Equal(t, http.StatusServiceUnavailable, f.do(t, "PUT", path+"/claude", body, owner).Code)

	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	require.NoError(t, err)
	key := machineapi.NewGatewayKey(priv.PublicKey().Bytes())
	g := &keyGateway{keys: []machineapi.GatewayKey{key}, secrets: map[string]machineapi.SecretRequest{}}
	f.server.WithModelKeys(modelkey.NewService(&keyStore{keys: map[string]modelkey.Stored{}},
		[]modelkey.Cluster{{Name: modelkey.DefaultCluster, GatewayKeyID: key.ID, Gateway: g}}))

	other := f.sessionCookieFor(t, "other-sub", "Other")
	assert.Equal(t, http.StatusForbidden, f.do(t, "PUT", path+"/claude", body, other).Code)
	assert.Empty(t, g.secrets)

	rec := f.do(t, "PUT", path+"/claude", body, owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "sk-ant-secret")
	got := decodeBody[apigen.ModelKey](t, rec)
	assert.Equal(t, []string{"claude-sonnet-4-5"}, got.AllowedModels)
	require.Contains(t, g.secrets, got.Binding)
	assert.NotEmpty(t, g.secrets[got.Binding].Sealed)

	assert.Equal(t, http.StatusOK, f.do(t, "PUT", path+"/claude", body, owner).Code, "a key replaced")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "PUT", path+"/claude",
		`{"cluster":"elsewhere","value":"sk","provider":"anthropic"}`, owner).Code)

	rec = f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "sk-ant-secret")
	assert.NotContains(t, rec.Body.String(), g.secrets[got.Binding].Sealed)
	assert.Len(t, decodeBody[apigen.ModelKeyList](t, rec).Keys, 1)

	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", path+"/claude", "", owner).Code)
	assert.Empty(t, g.secrets)
	assert.Equal(t, http.StatusNotFound, f.do(t, "DELETE", path+"/claude", "", owner).Code)
}
