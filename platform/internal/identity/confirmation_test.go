package identity_test

import (
	"net/url"
	"testing"

	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const mobileRedirect = "sh.garam.mobile:/oauth/callback"

func mobileRequest() url.Values {
	q := request()
	q.Set("client_id", "mobile")
	q.Set("redirect_uri", mobileRedirect)
	return q
}

// asked has a signed-in browser make the phone app's request and is
// what the person's yes on the page it lands on would send back.
func asked(t *testing.T, issuer *identity.Issuer) identity.Decision {
	t.Helper()
	location, err := issuer.Authorize(t.Context(), mobileRequest(), "site-cookie")
	require.NoError(t, err)
	page, err := url.Parse(location)
	require.NoError(t, err)
	require.Equal(t, "https://garam.test/oauth/confirm", page.Scheme+"://"+page.Host+page.Path)
	query, err := url.ParseQuery(page.Query().Get("request"))
	require.NoError(t, err)
	return identity.Decision{Request: query, Confirmation: page.Query().Get("confirmation"),
		Account: ada.String(), Approved: true}
}

const askAgain = issuerName + "/oauth/authorize?"

func TestAuthorize_ThePhoneAppGetsNoCodeWithoutTheConfirmation(t *testing.T) {
	issuer, store := codeFixture(t)

	asked(t, issuer)

	assert.Empty(t, store.live)
}

func TestAnswer_AYesRedirectsToTheAppWithACodeOnce(t *testing.T) {
	issuer, store := codeFixture(t)
	decision := asked(t, issuer)

	location, err := issuer.Answer(t.Context(), decision, "site-cookie")

	require.NoError(t, err)
	q := redirected(t, location)
	assert.Contains(t, location, mobileRedirect+"?")
	assert.Equal(t, "xyz", q.Get("state"))
	assert.Contains(t, store.live, q.Get("code"))

	again, err := issuer.Answer(t.Context(), decision, "site-cookie")
	require.NoError(t, err)
	assert.Contains(t, again, askAgain)
	assert.Len(t, store.live, 1)
}

func TestAnswer_AnythingButWhatWasAskedAsksAgain(t *testing.T) {
	for name, change := range map[string]func(*identity.Decision, *string){
		"another state":     func(d *identity.Decision, _ *string) { d.Request.Set("state", "other") },
		"another challenge": func(d *identity.Decision, _ *string) { d.Request.Set("code_challenge", challengeOf(verifier+"a")) },
		"another account":   func(d *identity.Decision, _ *string) { d.Account = "grn:garam::user/bob" },
		"no confirmation":   func(d *identity.Decision, _ *string) { d.Confirmation = "" },
		"no sign-in":        func(_ *identity.Decision, signIn *string) { *signIn = "" },
		"an ended sign-in":  func(_ *identity.Decision, signIn *string) { *signIn = "gone" },
	} {
		issuer, store := codeFixture(t)
		decision, signIn := asked(t, issuer), "site-cookie"
		change(&decision, &signIn)

		location, err := issuer.Answer(t.Context(), decision, signIn)

		require.NoError(t, err, name)
		assert.Contains(t, location, askAgain, name)
		assert.Empty(t, store.live, name)
	}
}

func TestAnswer_ACancelTellsTheAppAccessDenied(t *testing.T) {
	issuer, store := codeFixture(t)
	decision := asked(t, issuer)
	decision.Approved = false

	location, err := issuer.Answer(t.Context(), decision, "site-cookie")

	require.NoError(t, err)
	q := redirected(t, location)
	assert.Contains(t, location, mobileRedirect+"?")
	assert.Equal(t, "access_denied", q.Get("error"))
	assert.Equal(t, "xyz", q.Get("state"))
	assert.Empty(t, store.live)
}

func TestAnswer_TheRequestIsCheckedAgain(t *testing.T) {
	issuer, store := codeFixture(t)

	decision := asked(t, issuer)
	decision.Request.Set("redirect_uri", mobileRedirect+"x")
	_, err := issuer.Answer(t.Context(), decision, "site-cookie")
	assert.ErrorIs(t, err, identity.ErrInvalidRedirectURI)

	decision = asked(t, issuer)
	decision.Request.Del("code_challenge")
	location, err := issuer.Answer(t.Context(), decision, "site-cookie")
	require.NoError(t, err)
	assert.Equal(t, "invalid_request", redirected(t, location).Get("error"))

	decision = asked(t, issuer)
	decision.Request = request()
	_, err = issuer.Answer(t.Context(), decision, "site-cookie")
	assert.ErrorIs(t, err, identity.ErrInvalidRequest, "a client that is never asked about")
	assert.Empty(t, store.live)
}

func TestAuthorize_ThePhoneAppsAddressMatchesByteForByte(t *testing.T) {
	issuer, _ := codeFixture(t)
	for _, redirect := range []string{mobileRedirect + "x", "sh.garam.mobilf:/oauth/callback",
		"https://console.garam.test/auth/callback"} {
		req := mobileRequest()
		req.Set("redirect_uri", redirect)
		_, err := issuer.Authorize(t.Context(), req, "site-cookie")
		assert.ErrorIs(t, err, identity.ErrInvalidRedirectURI, redirect)
	}
}

func TestAuthorize_ThePhoneAppNeedsStateAndPKCE(t *testing.T) {
	issuer, _ := codeFixture(t)
	for _, missing := range []string{"state", "code_challenge", "code_challenge_method"} {
		req := mobileRequest()
		req.Del(missing)
		location, err := issuer.Authorize(t.Context(), req, "site-cookie")
		require.NoError(t, err)
		assert.Equal(t, "invalid_request", redirected(t, location).Get("error"), missing)
	}
}

func TestAuthorize_PromptNoneCannotConfirm(t *testing.T) {
	issuer, store := codeFixture(t)
	req := mobileRequest()
	req.Set("prompt", "none")

	location, err := issuer.Authorize(t.Context(), req, "site-cookie")

	require.NoError(t, err)
	assert.Equal(t, "interaction_required", redirected(t, location).Get("error"))
	assert.Empty(t, store.confirmations)
}

func TestAuthorize_TheDesktopAppIsNotAsked(t *testing.T) {
	issuer, store := codeFixture(t)
	req := request()
	req.Set("client_id", "desktop")
	req.Set("redirect_uri", "http://127.0.0.1:50123/callback")

	location, err := issuer.Authorize(t.Context(), req, "site-cookie")

	require.NoError(t, err)
	assert.Contains(t, store.live, redirected(t, location).Get("code"))
}
