package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// signIn stores a browser session for a fresh user, as the site's
// sign-in does, and answers its token.
func signIn(t *testing.T, ctx context.Context, s *authnpg.SessionStore, users *userpg.Store, name string) (string, grn.GRN) {
	t.Helper()
	g := grnOf("user", name)
	require.NoError(t, users.Create(ctx, user.New(g, name)))
	token, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, s.Create(ctx, token, authn.NewSession(g, time.Hour)))
	return token, g
}

// openWebClient issues an authorization code on the session token
// belongs to, spends it and opens the web client's session, as the
// issuer does for the console (garam ADR 0340), and answers that
// session's token.
func openWebClient(t *testing.T, ctx context.Context, codes *authnpg.AuthorizationCodeStore, token string) string {
	t.Helper()
	code, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, codes.Issue(ctx, token, code, authn.AuthorizationCode{
		ClientID: "console", RedirectURI: "https://console.example/auth/callback",
		CodeChallenge: "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM", Scope: "openid",
	}, authn.AuthorizationCodeTTL))
	spent, err := codes.Spend(ctx, code)
	require.NoError(t, err)
	opened, err := authn.NewToken()
	require.NoError(t, err)
	_, err = codes.OpenOfSignIn(ctx, spent.SignIn, opened, authn.SessionBrowser)
	require.NoError(t, err)
	return opened
}

// TestWebClientSession_SigningOutAnywhereEndsTheSignIn signs out on the
// site and on the console, each in a sign-in of its own: either one
// ends the sign-in on both hosts (garam ADR 0340 decision 6). The
// console's session read live before each sign-out, and another
// person's sign-in left untouched, are the controls that the delete is
// the sign-in's alone.
func TestWebClientSession_SigningOutAnywhereEndsTheSignIn(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := authnpg.NewSessionStore(p)
	codes := authnpg.NewAuthorizationCodeStore(p)
	users := userpg.New(p)
	other, _ := signIn(t, ctx, s, users, "carol")

	t.Run("on the site", func(t *testing.T) {
		site, _ := signIn(t, ctx, s, users, "ada")
		console := openWebClient(t, ctx, codes, site)
		_, err := s.Get(ctx, console)
		require.NoError(t, err, "control: the console's session is live")

		require.NoError(t, s.Delete(ctx, site))

		_, err = s.Get(ctx, console)
		assert.ErrorIs(t, err, authn.ErrSessionNotFound)
	})
	t.Run("on the console", func(t *testing.T) {
		site, _ := signIn(t, ctx, s, users, "bob")
		console := openWebClient(t, ctx, codes, site)
		again := openWebClient(t, ctx, codes, console)

		require.NoError(t, s.Delete(ctx, console))

		for _, token := range []string{site, console, again} {
			_, err := s.Get(ctx, token)
			assert.ErrorIs(t, err, authn.ErrSessionNotFound)
		}
	})
	_, err := s.Get(ctx, other)
	assert.NoError(t, err)
}

// TestWebClientSession_RevokingItEndsTheSignIn revokes the console's
// session from the sessions list: the sign-in it came from goes with
// it, or a revoked browser could be issued a code again.
func TestWebClientSession_RevokingItEndsTheSignIn(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := authnpg.NewSessionStore(p)
	codes := authnpg.NewAuthorizationCodeStore(p)
	users := userpg.New(p)
	site, ada := signIn(t, ctx, s, users, "ada")
	other, _ := signIn(t, ctx, s, users, "bob")
	console := openWebClient(t, ctx, codes, site)
	opened, err := s.Get(ctx, console)
	require.NoError(t, err)

	require.NoError(t, s.Revoke(ctx, ada, opened.ID))

	_, err = s.Get(ctx, site)
	assert.ErrorIs(t, err, authn.ErrSessionNotFound)
	_, err = s.Get(ctx, other)
	assert.NoError(t, err)
}
