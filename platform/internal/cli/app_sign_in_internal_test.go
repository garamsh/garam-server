package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The app signs in only with the ID tokens of clients the environment
// names, and only with a provider the web signs in with too.
func TestAppSignInSettings_NamesEachProvidersClients(t *testing.T) {
	none, err := appSignInSettings{}.audiences()
	require.NoError(t, err)
	assert.Empty(t, none)

	web, err := appSignInSettings{googleClientID: "web", appleClientID: "services"}.audiences()
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"google": {"web"}}, web, "apple has no app sign-in until the app's id is named")

	both, err := appSignInSettings{googleClientID: "web", googleAppClientIDs: " ios, ,android ",
		appleClientID: "services", appleAppClientID: "app"}.audiences()
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"google": {"web", "ios", "android"}, "apple": {"app"}}, both,
		"the web's Services ID is not an audience of the app's tokens")

	for _, refused := range []appSignInSettings{{googleAppClientIDs: "ios"}, {appleAppClientID: "app"}} {
		_, err := refused.audiences()
		assert.Error(t, err)
	}
}
