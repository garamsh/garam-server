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
	_, err = authnpg.NewAuthorizationCodeStore(p).OpenDevice(ctx, g, "mobile", key, "Ada's phone", signedIn, first)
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
