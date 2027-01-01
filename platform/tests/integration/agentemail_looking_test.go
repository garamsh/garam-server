package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
)

func TestAgentEmailLooking_OneServerAtATimeLooksAtTheDomains(t *testing.T) {
	store := agentemailpg.New(pool(t))
	ran := 0
	count := func(context.Context) error { ran++; return nil }

	require.NoError(t, store.Looking(t.Context(), func(ctx context.Context) error {
		return store.Looking(ctx, count)
	}))
	assert.Zero(t, ran, "another was looking")

	require.NoError(t, store.Looking(t.Context(), count))
	assert.Equal(t, 1, ran, "the lock was given back")

	assert.ErrorIs(t, store.Looking(t.Context(), func(context.Context) error { return assert.AnError }), assert.AnError)
	require.NoError(t, store.Looking(t.Context(), count))
	assert.Equal(t, 2, ran, "and after one that failed")
}
