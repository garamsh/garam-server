package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
)

// TestConfirmation_IsNeverSpentAsACodeNorACodeAsAConfirmation presents
// each where the other is answered: both refuse and leave the row, so
// the control spends it afterwards.
func TestConfirmation_IsNeverSpentAsACodeNorACodeAsAConfirmation(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	codes := authnpg.NewAuthorizationCodeStore(p)
	token, _ := signIn(t, ctx, authnpg.NewSessionStore(p), userpg.New(p), "ada")
	grant := authn.AuthorizationCode{
		ClientID: "mobile", RedirectURI: "sh.garam.mobile:/oauth/callback",
		CodeChallenge: "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM", Scope: "openid",
	}
	require.NoError(t, codes.IssueConfirmation(ctx, token, "confirmation", grant, time.Minute))
	require.NoError(t, codes.Issue(ctx, token, "code", grant, time.Minute))

	_, err := codes.Spend(ctx, "confirmation")
	assert.ErrorIs(t, err, authn.ErrAuthorizationCodeNotLive)
	assert.ErrorIs(t, codes.SpendConfirmation(ctx, "code"), authn.ErrAuthorizationCodeNotLive)

	_, err = codes.Spend(ctx, "code")
	assert.NoError(t, err)
	assert.NoError(t, codes.SpendConfirmation(ctx, "confirmation"))
	assert.ErrorIs(t, codes.SpendConfirmation(ctx, "confirmation"), authn.ErrAuthorizationCodeNotLive, "once")
}

// TestConfirmation_ALapsedOneAnswersNothingAndIsSwept issues beside a
// lapsed confirmation and counts what is left.
func TestConfirmation_ALapsedOneAnswersNothingAndIsSwept(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	codes := authnpg.NewAuthorizationCodeStore(p)
	token, _ := signIn(t, ctx, authnpg.NewSessionStore(p), userpg.New(p), "ada")
	grant := authn.AuthorizationCode{ClientID: "mobile", RedirectURI: "sh.garam.mobile:/oauth/callback",
		CodeChallenge: "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM", Scope: "openid"}
	require.NoError(t, codes.IssueConfirmation(ctx, token, "lapsed", grant, -time.Second))

	assert.ErrorIs(t, codes.SpendConfirmation(ctx, "lapsed"), authn.ErrAuthorizationCodeNotLive)
	require.NoError(t, codes.Issue(ctx, token, "code", grant, time.Minute))

	var rows int
	require.NoError(t, p.QueryRow(ctx, "SELECT count(*) FROM oauth_authorization_codes").Scan(&rows))
	assert.Equal(t, 1, rows)
}
