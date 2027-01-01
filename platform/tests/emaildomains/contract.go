// Package emaildomains is the contract every adapter of
// agentemail.Domains holds.
package emaildomains

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam/lib/errorx"
)

// Run holds an adapter to the contract, over a name it was not told of.
func Run(t *testing.T, domains agentemail.Domains, name string) {
	t.Helper()
	ctx := t.Context()

	made, err := domains.Add(ctx, name)
	require.NoError(t, err)
	assert.True(t, made, "a new name is made")
	made, err = domains.Add(ctx, name)
	require.NoError(t, err)
	assert.True(t, made, "a name garam put there before is garam's still")

	records, err := domains.Records(ctx, name)
	require.NoError(t, err)
	assert.NotEmpty(t, records.Signing)
	assert.NotEmpty(t, records.Receiving)

	seen, err := domains.Seen(ctx, name)
	require.NoError(t, err)
	assert.Equal(t, agentemail.SightPending, seen, "nobody wrote the records")

	require.NoError(t, domains.Remove(ctx, name))
	require.NoError(t, domains.Remove(ctx, name), "a name that is not there")
	_, err = domains.Records(ctx, name)
	assert.Error(t, err)
	_, err = domains.Seen(ctx, name)
	assert.True(t, errorx.IsKind(err, errorx.KindNotFound), "%v", err)
}
