package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

func TestPasswordChange_EndsEveryOtherSignInAndRecordsIt(t *testing.T) {
	p := pool(t)
	ctx := context.Background()
	users := userpg.New(p)
	alice := grn.New(grn.RootOwner, user.ServiceType, "local-alice")
	other := grn.New(grn.RootOwner, user.ServiceType, "local-bob")
	require.NoError(t, users.Create(ctx, user.New(alice, "alice")))
	require.NoError(t, users.Create(ctx, user.New(other, "bob")))
	credentials := authnpg.NewPasswordCredentialStore(p)
	held, err := authn.NewVerifier(integrationPassword)
	require.NoError(t, err)
	require.NoError(t, credentials.Create(ctx, alice, held))

	sessions := authnpg.NewSessionStore(p)
	create := func(token string, owner grn.GRN) {
		require.NoError(t, sessions.Create(ctx, token, authn.NewSession(owner, time.Hour)))
	}
	create("sign-in", alice)
	create("elsewhere", alice)
	create("bobs", other)
	// The console's session is one a web client opened from the sign-in,
	// and the change is made on it.
	_, err = p.Exec(ctx, `INSERT INTO sessions (token_hash, user_grn, created_at, expires_at, signed_in_from)
		SELECT $1, user_grn, now(), expires_at, id FROM sessions WHERE token_hash = $2`,
		authn.HashToken("console"), authn.HashToken("sign-in"))
	require.NoError(t, err)
	tokens, err := authn.NewCLITokens(time.Now())
	require.NoError(t, err)
	_, err = p.Exec(ctx, `INSERT INTO sessions (token_hash, user_grn, created_at, expires_at, kind, refresh_hash, refresh_expires_at)
		VALUES ($1, $2, now(), $3, 'cli', $4, $5)`,
		authn.HashToken(tokens.Access), alice.String(), tokens.AccessExpiresAt,
		authn.HashToken(tokens.Refresh), tokens.RefreshExpiresAt)
	require.NoError(t, err)
	current, err := sessions.Get(ctx, "console")
	require.NoError(t, err)
	root, err := sessions.Get(ctx, "sign-in")
	require.NoError(t, err)
	require.Equal(t, root.ID, root.SignIn)
	require.Equal(t, root.ID, current.SignIn, "a session names the sign-in it was opened from, whose tries it shares")
	require.NotEqual(t, root.ID, current.ID)
	codes := authnpg.NewAuthorizationCodeStore(p)
	elsewhere, err := sessions.Get(ctx, "elsewhere")
	require.NoError(t, err)
	for token, from := range map[string]*authn.Session{"chat here": root, "chat elsewhere": elsewhere} {
		_, err = codes.OpenOfSignIn(ctx, from.SignIn, token, authn.SessionChat)
		require.NoError(t, err)
	}
	acme := orgRootGRN("acme")
	require.NoError(t, orgpg.New(p).CreateOrg(ctx, org.NewOrganization(acme, "acme")))
	// A preview session and its unused code name the person and no sign-in.
	_, err = p.Exec(ctx, `INSERT INTO preview_sessions (token_hash, code_hash, code_expires_at,
		user_grn, org_grn, bot_id, workspace, sandbox, port, expires_at)
		SELECT sha256(u::bytea), sha256(('code' || u)::bytea), now() + interval '1 minute',
		u, $1, 'bot', 'workspace', repeat('0', 32), 8080, now() + interval '1 hour'
		FROM unnest($2::text[]) AS u`,
		acme.String(), []string{alice.String(), other.String()})
	require.NoError(t, err)

	fresh, err := authn.NewVerifier("another-horse-battery-staple")
	require.NoError(t, err)
	require.NoError(t, credentials.Change(ctx, alice, held, fresh, current.ID))

	stored, err := credentials.Get(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, fresh, stored)
	for _, token := range []string{"console", "sign-in", "bobs"} {
		_, err = sessions.Get(ctx, token)
		assert.NoError(t, err, token)
	}
	for _, token := range []string{"elsewhere", tokens.Access} {
		_, err = sessions.Get(ctx, token)
		assert.ErrorIs(t, err, authn.ErrSessionNotFound)
	}
	_, err = sessions.GetWithChat(ctx, "chat here")
	assert.NoError(t, err)
	_, err = sessions.GetWithChat(ctx, "chat elsewhere")
	assert.ErrorIs(t, err, authn.ErrSessionNotFound)
	next, err := authn.NewCLITokens(time.Now())
	require.NoError(t, err)
	_, err = sessions.Refresh(ctx, tokens.Refresh, next)
	assert.ErrorIs(t, err, authn.ErrRefreshTokenNotLive)
	const events = `SELECT count(*) FROM audit_account_events WHERE subject_grn = $1 AND change = 'password_changed'`
	assert.Equal(t, 1, countRows(t, p, events, alice.String()))
	const previews = `SELECT count(*) FROM preview_sessions WHERE user_grn = $1`
	assert.Equal(t, 0, countRows(t, p, previews, alice.String()))
	assert.Equal(t, 1, countRows(t, p, previews, other.String()))

	// A sign-in that checked the old password re-hashes it after the change.
	rehashed, err := authn.NewVerifier(integrationPassword)
	require.NoError(t, err)
	require.ErrorIs(t, credentials.Replace(ctx, alice, held, rehashed), authn.ErrPasswordRejected)
	stored, err = credentials.Get(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, fresh, stored, "the new password stands")

	// The verifier the change was checked against is gone, so a second
	// change over it writes and records nothing.
	assert.ErrorIs(t, credentials.Change(ctx, alice, held, fresh, current.ID), authn.ErrPasswordRejected)
	assert.Equal(t, 1, countRows(t, p, events, alice.String()))
}
