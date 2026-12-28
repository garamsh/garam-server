package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/grn"
)

// Internal: the setting is read by serve, which no test starts.
func TestRemoteAccess(t *testing.T) {
	ada, bob := grn.New(grn.RootOwner, "user", "usr-ada"), grn.New(grn.RootOwner, "user", "usr-bob")

	on, accounts, err := remoteAccess("false")
	require.NoError(t, err)
	assert.False(t, on)
	assert.Nil(t, accounts)

	on, accounts, err = remoteAccess("true")
	require.NoError(t, err)
	assert.True(t, on)
	assert.Nil(t, accounts, "everyone")

	on, accounts, err = remoteAccess(ada.String() + ", " + bob.String())
	require.NoError(t, err)
	assert.True(t, on)
	assert.Equal(t, []grn.GRN{ada, bob}, accounts)

	for _, refused := range []string{
		"", "yes", "1", "0", "t", "f", "T", "TRUE", "True", "true,true", ",", ada.String() + ",", "usr-ada", ada.String() + " " + bob.String(),
		grn.Org("acme").String(), grn.New("acme", "user", "usr-ada").String(),
		ada.String() + "#x",
	} {
		on, accounts, err = remoteAccess(refused)
		require.Error(t, err, refused)
		assert.False(t, on, refused)
		assert.Nil(t, accounts, refused)
		assert.NotContains(t, err.Error(), "usr-", "what was set is not said")
	}
}
