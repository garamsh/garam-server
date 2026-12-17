package bot_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

func TestNewGRN_IsOwnedByTheOrgAndUnique(t *testing.T) {
	orgGRN := grn.New(grn.RootOwner, "org", "acme")

	g, err := bot.NewGRN(orgGRN)
	require.NoError(t, err)
	assert.Equal(t, "acme", g.Organization)
	assert.Empty(t, g.Ancestors)
	assert.Equal(t, bot.ServiceType, g.ServiceType)
	assert.Len(t, g.Identifier, 16, "eight random bytes, hex-encoded")

	other, err := bot.NewGRN(orgGRN)
	require.NoError(t, err)
	assert.NotEqual(t, g, other)
}

func TestNew_StartsBeforeProvisioningAndBeforeRunning(t *testing.T) {
	orgGRN := grn.New(grn.RootOwner, "org", "acme")
	g, err := bot.NewGRN(orgGRN)
	require.NoError(t, err)

	a, err := bot.New(g, orgGRN)
	require.NoError(t, err)
	assert.Equal(t, g, a.GRN)
	assert.Equal(t, orgGRN, a.Organization)
	assert.Equal(t, bot.ProvisioningStatePending, a.ProvisioningState)
	assert.Equal(t, bot.RuntimeStateUnknown, a.RuntimeState)
}

func TestNew_RejectsAGRNTheOrganizationDoesNotOwn(t *testing.T) {
	orgGRN := grn.New(grn.RootOwner, "org", "acme")

	tests := []struct {
		name string
		g    grn.GRN
	}{
		{
			name: "another service type",
			g:    grn.New("acme", bot.ServiceTypeOperator, "one"),
		},
		{
			name: "another organization",
			g:    grn.New("evilcorp", bot.ServiceType, "deadbeef"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, err := bot.New(tt.g, orgGRN)
			assert.Nil(t, a)
			assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument))
		})
	}
}

func TestParseProvisioningState(t *testing.T) {
	for _, state := range []bot.ProvisioningState{
		bot.ProvisioningStatePending,
		bot.ProvisioningStateProvisioned,
		bot.ProvisioningStateReady,
		bot.ProvisioningStateFailed,
	} {
		t.Run(string(state), func(t *testing.T) {
			got, err := bot.ParseProvisioningState(string(state))
			require.NoError(t, err)
			assert.Equal(t, state, got)
		})
	}

	t.Run("unknown state", func(t *testing.T) {
		_, err := bot.ParseProvisioningState("connected")
		assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument))
	})
}

func TestParseRuntimeState(t *testing.T) {
	for _, state := range []bot.RuntimeState{
		bot.RuntimeStateUnknown,
		bot.RuntimeStateConnected,
		bot.RuntimeStateDisconnected,
	} {
		t.Run(string(state), func(t *testing.T) {
			got, err := bot.ParseRuntimeState(string(state))
			require.NoError(t, err)
			assert.Equal(t, state, got)
		})
	}

	t.Run("unknown state", func(t *testing.T) {
		_, err := bot.ParseRuntimeState("ready")
		assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument))
	})
}
