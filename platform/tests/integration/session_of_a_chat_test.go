package integration_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
)

// A row of kind chat is one a release before ADR-0468 made: no read
// finds it, so its token signs nobody in.
func TestSessions_ARowOfAChatIsFoundByNoRead(t *testing.T) {
	p := pool(t)
	ctx := t.Context()
	ada := grnOf("user", "ada")
	require.NoError(t, userpg.New(p).Create(ctx, user.New(ada, ada.Identifier)))
	sessions := authnpg.NewSessionStore(p)
	require.NoError(t, sessions.Create(ctx, "a-token", &authn.Session{
		User: ada, CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour), Kind: authn.SessionBrowser}))
	kept, err := sessions.Get(ctx, "a-token")
	require.NoError(t, err)
	execSQL(t, p, `UPDATE sessions SET kind = 'chat'`)

	_, err = sessions.Get(ctx, "a-token")
	assert.ErrorIs(t, err, authn.ErrSessionNotFound)
	_, err = sessions.GetClosing(ctx, "a-token")
	assert.ErrorIs(t, err, authn.ErrSessionNotFound)
	_, err = sessions.GetByID(ctx, kept.ID)
	assert.ErrorIs(t, err, authn.ErrSessionNotFound)
	listed, err := sessions.List(ctx, ada)
	require.NoError(t, err)
	assert.Empty(t, listed)
}
