package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/modelkey"
	modelkeypg "github.com/garamsh/garam-server/platform/internal/modelkey/postgres"
)

// TestModelKeyStore_KeepsTheSealedKeyAndAnswersItNever holds ADR-0307
// against the schema: a key is written and replaced under its
// organization and name, answered without its sealed value, one
// organization reads none of another's, and a key goes with its
// organization.
func TestModelKeyStore_KeepsTheSealedKeyAndAnswersItNever(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	createOrgs(t, p, "keyacme", "keyglobex")
	acme, globex := orgRootGRN("keyacme"), orgRootGRN("keyglobex")
	store := modelkeypg.New(p)
	at := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	key := modelkey.Stored{Key: modelkey.Key{Org: acme, Name: "claude", Cluster: modelkey.DefaultCluster,
		Provider: modelkey.ProviderAnthropic, AllowedModels: []string{"claude-sonnet-4-5"},
		Limits: modelkey.Limits{RequestsPerMinute: 30}, Binding: "mk-acme", KeyID: "k1",
		CreatedAt: at, UpdatedAt: at}, Sealed: "c2VhbGVk"}

	_, created, err := store.Put(ctx, key)
	require.NoError(t, err)
	assert.True(t, created)
	key.KeyID, key.UpdatedAt = "k2", at.Add(time.Hour)
	replaced, created, err := store.Put(ctx, key)
	require.NoError(t, err)
	assert.False(t, created)
	assert.True(t, at.Equal(replaced.CreatedAt), "a replacement keeps when the key was entered")

	got, err := store.Get(ctx, acme, "claude")
	require.NoError(t, err)
	assert.Equal(t, "k2", got.KeyID)
	assert.Equal(t, []string{"claude-sonnet-4-5"}, got.AllowedModels)
	assert.Equal(t, int64(30), got.Limits.RequestsPerMinute)
	var sealed string
	require.NoError(t, p.QueryRow(ctx, `SELECT sealed FROM model_keys WHERE org_grn = $1`, acme.String()).Scan(&sealed))
	assert.Equal(t, "c2VhbGVk", sealed)

	_, err = store.Get(ctx, globex, "claude")
	assert.ErrorIs(t, err, modelkey.ErrNotFound)
	listed, err := store.List(ctx, globex)
	require.NoError(t, err)
	assert.Empty(t, listed)
	assert.ErrorIs(t, store.Delete(ctx, globex, "claude"), modelkey.ErrNotFound)

	listed, err = store.List(ctx, acme)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.NoError(t, store.Delete(ctx, acme, "claude"))
	assert.ErrorIs(t, store.Delete(ctx, acme, "claude"), modelkey.ErrNotFound)
}
