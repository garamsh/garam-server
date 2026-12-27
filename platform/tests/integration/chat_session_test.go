//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/device"
	devicepg "github.com/garamsh/garam-server/platform/internal/device/postgres"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// ADR-0460 decision 1: a chat session is read by the routes of a
// person's devices, GET /v1/me and the sign-out, and by nothing else.
func TestChatSession_ReachesTheDevicesTheAccountAndTheSignOutAlone(t *testing.T) {
	r := newRemoteStack(t)
	chat := r.s.chat(t)
	chat.do(http.StatusOK, "GET", "/v1/me", nil, nil)
	chat.do(http.StatusOK, "GET", "/v1/me/remote", nil, nil)
	chat.do(http.StatusUnauthorized, "GET", "/v1/me/sessions", nil, nil)
	chat.do(http.StatusUnauthorized, "GET", "/v1/me/sign-ins", nil, nil)

	presented := &http.Request{Header: http.Header{}}
	chat.present(presented)
	cookie, err := presented.Cookie("garam_session")
	require.NoError(t, err)
	store := authnpg.NewSessionStore(r.s.pool)
	read, err := store.GetWithChat(t.Context(), cookie.Value)
	require.NoError(t, err)
	assert.Equal(t, authn.SessionChat, read.Kind)
	_, err = store.Get(t.Context(), cookie.Value)
	assert.ErrorIs(t, err, authn.ErrSessionNotFound)
	_, err = store.GetByID(t.Context(), read.ID)
	assert.ErrorIs(t, err, authn.ErrSessionNotFound, "what a token exchanged from it would be asked of")
	err = authnpg.NewAuthorizationCodeStore(r.s.pool).Issue(t.Context(), cookie.Value, "a code",
		authn.AuthorizationCode{ClientID: "console", RedirectURI: "https://console.example/auth/callback",
			CodeChallenge: "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM", Scope: "openid"}, authn.AuthorizationCodeTTL)
	assert.ErrorIs(t, err, authn.ErrSessionNotFound, "no client is signed in from it")

	// The person's list of sessions says it is a browser's.
	ada := person{t: t, s: r.s, present: sessionCookie(r.s.ada)}
	var listed []apigen.Session
	ada.do(http.StatusOK, "GET", "/v1/me/sessions", nil, &listed)
	shown := map[string]apigen.SessionKind{}
	for _, s := range listed {
		shown[s.Id] = s.Kind
	}
	assert.Equal(t, apigen.SessionKindBrowser, shown[read.ID])

	chat.do(http.StatusNoContent, "POST", "/v1/auth/logout", nil, nil)
	chat.do(http.StatusUnauthorized, "GET", "/v1/me", nil, nil)
}

// ADR-0460 decision 3: a browser's device is claimed by a chat session
// alone, and a chat session claims no other kind.
func TestChatSession_ABrowsersDeviceIsItsAlone(t *testing.T) {
	r := newRemoteStack(t)
	path := "/v1/me/remote/devices/"
	console := r.s.another(t)
	got := console.do(http.StatusForbidden, "PUT", path+r.browser.object.ID().String()+"/session",
		wireDocument(r.browser.claim(t, console.session())), nil)
	assert.Contains(t, got, "chat's origin")
	chat := r.s.chat(t)
	got = chat.do(http.StatusForbidden, "PUT", path+r.pc.object.ID().String()+"/session",
		wireDocument(r.pc.claim(t, chat.session())), nil)
	assert.Contains(t, got, "only an app")
	phone := newRemoteDevice(t, r.s.adaGRN, remote.KindPhone, remote.RoleViewer)
	adds := addedBy(t, r.list, r.pc, phone)
	r.atPC.do(http.StatusCreated, "POST", r.entries(), wireDocument(adds), nil)
	chat.do(http.StatusForbidden, "PUT", path+phone.object.ID().String()+"/session",
		wireDocument(phone.claim(t, chat.session())), nil)
	chat.claim(r.browser)
}

// unlisted is a store whose read of one device, outside the list's
// lock, has none yet: as where a device is approved between that read
// and the claim.
type unlisted struct{ device.Store }

func (unlisted) ListedDevice(context.Context, grn.GRN, remote.Hash) (device.Device, error) {
	return device.Device{}, device.ErrUnknownDevice
}

// What kind of device a claim is for is asked of the list the claim is
// judged by.
func TestChatSession_AClaimIsJudgedByTheListItFinds(t *testing.T) {
	r := newRemoteStackWith(t, func(p *pgxpool.Pool, srv *api.Server) {
		srv.WithRemoteDevices(device.NewService(unlisted{devicepg.New(p)}, time.Now), api.RemoteStreams{})
	})
	path := "/v1/me/remote/devices/"
	console := r.s.another(t)
	console.do(http.StatusForbidden, "PUT", path+r.browser.object.ID().String()+"/session",
		wireDocument(r.browser.claim(t, console.session())), nil)
	chat := r.s.chat(t)
	chat.do(http.StatusForbidden, "PUT", path+r.pc.object.ID().String()+"/session",
		wireDocument(r.pc.claim(t, chat.session())), nil)
}

// The session a chat client's code opens is one more of the sign-in:
// signing out of it ends the sign-in.
func TestChatSession_IsOpenedFromTheSignInAndEndsIt(t *testing.T) {
	ctx := t.Context()
	p := pool(t)
	sessions := authnpg.NewSessionStore(p)
	codes := authnpg.NewAuthorizationCodeStore(p)
	site, _ := signIn(t, ctx, sessions, userpg.New(p), "ada")
	code, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, codes.Issue(ctx, site, code, authn.AuthorizationCode{
		ClientID: "chat", RedirectURI: "https://chat.example/auth/callback",
		CodeChallenge: "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM", Scope: "openid",
	}, authn.AuthorizationCodeTTL))
	spent, err := codes.Spend(ctx, code)
	require.NoError(t, err)
	_, err = codes.OpenOfSignIn(ctx, spent.SignIn, "the chat's", authn.SessionChat)
	require.NoError(t, err)
	opened, err := sessions.GetWithChat(ctx, "the chat's")
	require.NoError(t, err)
	assert.Equal(t, authn.SessionChat, opened.Kind)

	require.NoError(t, sessions.Delete(ctx, "the chat's"))
	_, err = sessions.Get(ctx, site)
	assert.ErrorIs(t, err, authn.ErrSessionNotFound)
}

// What answers for a session to another service reads no chat session.
func TestChatSession_IsNoTokenOfTheIssuers(t *testing.T) {
	s := newIssuerStack(t)
	ctx := t.Context()
	store := authnpg.NewSessionStore(s.pool)
	issuer, err := identity.NewIssuer(issuerURL, s.key, store, nil, identity.WithClients(
		[]identity.Client{{ID: "chat", Kind: identity.ClientChat,
			RedirectURIs: []string{"https://chat.example/auth/callback"}}},
		authnpg.NewAuthorizationCodeStore(s.pool), store, userpg.New(s.pool)))
	require.NoError(t, err)
	presented := &http.Request{Header: http.Header{}}
	s.chat(t).present(presented)
	cookie, err := presented.Cookie("garam_session")
	require.NoError(t, err)

	_, err = issuer.UserInfo(ctx, s.ada.Value)
	require.NoError(t, err, "a browser's session answers")
	_, err = issuer.UserInfo(ctx, cookie.Value)
	assert.ErrorIs(t, err, identity.ErrInvalidToken)
	resp, dump := s.exchange(t, cookie.Value, "policy")
	require.Equal(t, http.StatusBadRequest, resp.StatusCode, dump)
	assert.Equal(t, apigen.InvalidGrant, oauthError(t, bodyOf(dump)).Error)
}

// A sign-in that lasts 30 days opens no chat session.
func TestChatSession_IsOpenedFromNoLongSignIn(t *testing.T) {
	ctx := t.Context()
	p := pool(t)
	sessions := authnpg.NewSessionStore(p)
	codes := authnpg.NewAuthorizationCodeStore(p)
	owner := grn.New(grn.RootOwner, user.ServiceType, "long-"+uuid.NewString())
	require.NoError(t, userpg.New(p).Create(ctx, user.New(owner, "Long")))
	for lasts, want := range map[time.Duration]error{
		30*24*time.Hour - time.Minute: nil,
		30 * 24 * time.Hour:           authn.ErrSessionNotFound,
	} {
		token := uuid.NewString()
		require.NoError(t, sessions.Create(ctx, token, authn.NewSession(owner, lasts)))
		from, err := sessions.Get(ctx, token)
		require.NoError(t, err)
		_, err = codes.OpenOfSignIn(ctx, from.SignIn, "chat "+token, authn.SessionChat)
		assert.ErrorIs(t, err, want, lasts)
		_, err = codes.OpenOfSignIn(ctx, from.SignIn, "web "+token, authn.SessionBrowser)
		assert.NoError(t, err, lasts)
	}
}
