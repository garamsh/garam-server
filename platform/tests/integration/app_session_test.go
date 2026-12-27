package integration_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
)

func deviceOpening(t *testing.T, key string) authn.DeviceOpening {
	t.Helper()
	tokens, err := authn.NewDeviceTokens(time.Now())
	require.NoError(t, err)
	return authn.DeviceOpening{Client: "mobile", Key: key, Name: "Ada's phone", Tokens: tokens}
}

// A device session opens on a password only while the password that was
// checked is still the account's, and only while the way it came by is.
func TestSessionStore_ADeviceSessionByPasswordNeedsThePasswordThatWasChecked(t *testing.T) {
	ctx := context.Background()
	p, sessions, ada := deviceFixture(t)
	credentials := authnpg.NewPasswordCredentialStore(p)
	username, err := authn.UsernameSignIn("ada")
	require.NoError(t, err)
	require.NoError(t, addWay(ctx, p, ada, username, nil))
	checked, err := authn.NewVerifier(integrationPassword)
	require.NoError(t, err)
	require.NoError(t, credentials.Create(ctx, ada, checked))
	fresh, err := authn.NewVerifier("another fine passphrase")
	require.NoError(t, err)
	require.NoError(t, credentials.Replace(ctx, ada, checked, fresh))

	stale := deviceOpening(t, strings.Repeat("a", 43))
	stale.SignedInBy = authn.SignInUsername
	assert.Error(t, sessions.CreateDeviceByPassword(ctx, ada, stale, checked))
	_, err = sessions.Get(ctx, stale.Tokens.Access)
	assert.ErrorIs(t, err, authn.ErrSessionNotFound)

	now := deviceOpening(t, strings.Repeat("b", 43))
	now.SignedInBy = authn.SignInEmail
	assert.Error(t, sessions.CreateDeviceByPassword(ctx, ada, now, fresh))
	now.SignedInBy = authn.SignInUsername
	require.NoError(t, sessions.CreateDeviceByPassword(ctx, ada, now, fresh))
	session, err := sessions.Get(ctx, now.Tokens.Access)
	require.NoError(t, err)
	assert.Equal(t, ada, session.User)
	assert.Equal(t, now.Key, session.Key)
}

// A code that sets a new password from the app ends the account's other
// sessions and opens the phone's, which refreshes with its key.
func TestEmailCodeStore_AResetFromTheAppEndsWhatWasAndOpensTheDevice(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	ada := emailAccount(t, p, "ada@example.com", "before")
	codes := authnpg.NewEmailCodeStore(p)
	asked := codeFor(t, "ada@example.com", near, false)
	require.NoError(t, codes.Issue(ctx, asked))
	fresh, err := authn.NewVerifier("another fine passphrase")
	require.NoError(t, err)
	d := deviceOpening(t, strings.Repeat("c", 43))
	require.NoError(t, codes.Reset(ctx, asked.Flow, asked.Address, fresh, authn.Opening{User: ada, Device: &d}))

	sessions := authnpg.NewSessionStore(p)
	_, err = sessions.Get(ctx, "before")
	assert.ErrorIs(t, err, authn.ErrSessionNotFound)
	session, err := sessions.Get(ctx, d.Tokens.Access)
	require.NoError(t, err)
	assert.Equal(t, d.Key, session.Key)
	next, err := authn.NewDeviceTokens(time.Now())
	require.NoError(t, err)
	_, err = sessions.WithNativeClients([]string{"mobile"}).RefreshDevice(ctx, d.Tokens.Refresh, "mobile", d.Key, next)
	assert.NoError(t, err)
}
