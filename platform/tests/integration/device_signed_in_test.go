package integration_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
)

// TestDeviceSession_RefreshKeepsWhenItsPersonSignedIn: what asks for a
// sign-in made just now, deleting an account among it (ADR-0461), is not
// answered by a new pair of tokens.
func TestDeviceSession_RefreshKeepsWhenItsPersonSignedIn(t *testing.T) {
	key := strings.Repeat("A", 43)
	ctx := context.Background()
	p := pool(t)
	s := authnpg.NewSessionStore(p)
	g := grnOf("user", "ada")
	require.NoError(t, userpg.New(p).Create(ctx, user.New(g, "Ada")))
	first, err := authn.NewDeviceTokens(time.Now())
	require.NoError(t, err)
	signedIn := time.Now().Add(-time.Hour)
	_, err = authnpg.NewAuthorizationCodeStore(p).OpenDevice(ctx, g, "mobile", key, "Ada's phone", signedIn, "", first)
	require.NoError(t, err)

	next, err := authn.NewDeviceTokens(time.Now())
	require.NoError(t, err)
	_, err = s.RefreshDevice(ctx, first.Refresh, "mobile", key, next)
	require.NoError(t, err)

	sess, err := s.GetClosing(ctx, next.Access)
	require.NoError(t, err)
	assert.WithinDuration(t, signedIn, sess.SignedInAt, time.Second)
	assert.Equal(t, "mobile", sess.Name)
	assert.Equal(t, key, sess.Key)
}

// TestAccountDeletion_TakingItBackKeepsTheSessionItIsTakenBackWith: the
// phone that keeps its account stays signed in and refreshes; a session
// from before the request and any other device's do not (ADR-0461).
func TestAccountDeletion_TakingItBackKeepsTheSessionItIsTakenBackWith(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	accounts, s := accountpg.New(p, keySpace(t, p)), authnpg.NewSessionStore(p)
	g := grnOf("user", "ada")
	require.NoError(t, userpg.New(p).Create(ctx, user.New(g, "Ada")))
	key := strings.Repeat("A", 43)
	before, _ := openDevice(t, p, g, key, "before")
	_, _, err := accounts.Request(ctx, g)
	require.NoError(t, err)
	phone, held := openDevice(t, p, g, key, "phone")
	other, _ := openDevice(t, p, g, key, "other")

	require.NoError(t, accounts.Cancel(ctx, g, held.ID))

	_, err = s.Get(ctx, phone.Access)
	require.NoError(t, err)
	next, err := authn.NewDeviceTokens(time.Now())
	require.NoError(t, err)
	_, err = s.RefreshDevice(ctx, phone.Refresh, "desktop", key, next)
	require.NoError(t, err)
	for _, gone := range []authn.CLITokens{before, other} {
		_, err = s.Get(ctx, gone.Access)
		assert.ErrorIs(t, err, authn.ErrSessionNotFound)
	}
}
