package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/device"
	operatormocks "github.com/garamsh/garam-server/platform/internal/operator/mocks"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	policydecisionmocks "github.com/garamsh/garam-server/platform/internal/policydecision/mocks"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam-server/platform/internal/watch"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// fixture wires a Server to in-memory doubles.
type fixture struct {
	handler      http.Handler
	server       *api.Server
	users        *fakeUserStore
	orgs         *fakeOrgStore
	bots         *fakeBotStore
	operators    *fakeOperatorStore
	leases       *fakeWatchLeases
	relay        *fakeTurnEvents
	sessions     *fakeSessionStore
	states       *fakeOAuthStateStore
	credentials  *fakePasswordCredentialStore
	attempts     *fakePasswordAttemptStore
	signIns      *fakeSignInStore
	heldSignIns  *fakeHeldSignInStore
	signUps      *fakeSignUpAttemptStore
	provider     *fakeProvider
	decisions    *policydecisionmocks.MockService
	authority    *operatormocks.MockAuthorityService
	devices      *fakeDeviceStore
	apps         *fakeAppStore
	instanceKeys *fakeInstanceCredentials
	declared     *fakeDeclarations
	reports      *fakeReports
	// policies is the policy relay as an install and an uninstall
	// write through it.
	policies *fakePolicies
	// botTokens records each installation whose bot tokens were revoked.
	botTokens *fakeBotTokens
	// availability answers each bot's availability from what a test sets.
	availability *fakeAvailability
	// batches counts the calls that asked several questions at once.
	batches atomic.Int32
}

// fixtureTokenURL is the token endpoint every fixture is configured
// with, which an issued key's answer carries (ADR-0102).
const fixtureTokenURL = "https://machine.garam.test/oauth/token"

func newFixture(t *testing.T, extra ...authn.Provider) *fixture {
	t.Helper()
	return newFixtureConfigured(t, api.Config{SessionTTL: time.Hour, TokenURL: fixtureTokenURL}, extra...)
}

// newFixtureConfigured wires a Server configured as cfg says.
func newFixtureConfigured(t *testing.T, cfg api.Config, extra ...authn.Provider) *fixture {
	t.Helper()
	f := &fixture{
		users:       newFakeUserStore(),
		orgs:        newFakeOrgStore(),
		bots:        newFakeBotStore(),
		operators:   newFakeOperatorStore(),
		leases:      newFakeWatchLeases(),
		relay:       newFakeTurnEvents(),
		sessions:    newFakeSessionStore(),
		states:      newFakeOAuthStateStore(),
		credentials: newFakePasswordCredentialStore(),
		attempts:    newFakePasswordAttemptStore(),
		signUps:     newFakeSignUpAttemptStore(),
		provider:    &fakeProvider{name: "google"},
		decisions:   policydecisionmocks.NewMockService(t),
		authority:   operatormocks.NewMockAuthorityService(t),
		devices:     &fakeDeviceStore{},
		apps:        newFakeAppStore(),
		policies:    &fakePolicies{},
		botTokens:   &fakeBotTokens{},
	}
	f.signIns = &fakeSignInStore{f: f, held: map[string]grn.GRN{}, addresses: map[string]*authn.VerifiedAddress{}, added: map[string]time.Time{}}
	f.heldSignIns = &fakeHeldSignInStore{f: f, rows: map[string]authn.HeldSignIn{}}
	f.instanceKeys = newFakeInstanceCredentials(f.apps)
	f.declared = newFakeDeclarations(f.apps)
	f.reports = newFakeReports(f.apps)
	f.availability = &fakeAvailability{kept: map[string]bot.Availability{}}
	// The events a stream carries were forwarded to another process, so
	// this one delivers what the relay announces to the watches it holds
	// (ADR-0017) — the goroutine `serve api` runs. The lease is short so
	// a test sees what a quiet stream carries without waiting on it.
	watches, err := watch.NewService(f.leases, f.relay, watch.Config{Lease: 300 * time.Millisecond})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = watches.Receive(ctx) }()
	srv := api.NewServer(f.users, f.orgs, f.bots, f.operators, watches, f.sessions, f.states, f.credentials, f.attempts, append([]authn.Provider{f.provider}, extra...), f.decisions, f.authority, cfg).
		WithDeviceGrant(f.devices).
		WithSignIns(f.signIns).
		WithHeldSignIns(f.heldSignIns).
		WithSignUps(f.signUps).
		WithApps(f.apps, f.instanceKeys, f.declared, f.reports, f.botTokens).
		WithPolicyRelay(f.policies).
		WithMemberships(unmovedMemberships{}).
		WithBotAvailability(bot.NewAvailabilityService(f.availability, f.apps, bot.AvailabilityConfig{Recheck: time.Hour}))
	// Wired as `serve api` wires it: a binding failure is refused
	// before any handler runs, so the option is what decides the body.
	// Every route is served, so that the walks over them reach those of a
	// person's devices too.
	srv.WithRemoteDevices(device.NewService(nil, time.Now), api.RemoteStreams{})
	f.server = srv.WithBotRuns(&heldRuns{})
	f.handler = apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{
		Middlewares:      []apigen.MiddlewareFunc{api.WithOutsideWords},
		ErrorHandlerFunc: api.BindingError,
	})
	return f
}

// permission pairs a subject with an action the policy service permits.
type permission struct {
	subject grn.GRN
	action  string
}

// permit stubs the policy service: only the listed subject × action
// pairs are allowed; every other question is denied, whether it comes
// alone or in a batch.
func (f *fixture) permit(perms ...permission) {
	f.answers(func(q policydecision.Question) (bool, error) {
		return slices.Contains(perms, permission{q.Subject, q.Action}), nil
	})
}

// answers stubs the policy service to answer each question as decide
// says, alone or in a batch. An error comes with the denying zero
// Decision, as the service's client answers one; in a batch it is the
// batch's, but for a bot that is not its subject's, whose entry alone
// is denied.
func (f *fixture) answers(decide func(policydecision.Question) (bool, error)) {
	f.decisions.EXPECT().Evaluate(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, q policydecision.Question) (policydecision.Decision, error) {
			allowed, err := decide(q)
			if err != nil {
				return policydecision.Decision{}, err
			}
			return policydecision.Decision{Allowed: allowed}, nil
		}).Maybe()
	f.decisions.EXPECT().Evaluations(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, qs []policydecision.Question) ([]policydecision.Decision, error) {
			f.batches.Add(1)
			out := make([]policydecision.Decision, len(qs))
			for i, q := range qs {
				allowed, err := decide(q)
				if errors.Is(err, policydecision.ErrActorNotSubjects) {
					out[i] = policydecision.Decision{ActorRefused: true, Reasons: policydecision.Reasons{{Error: err.Error()}: {}}}
					continue
				}
				if err != nil {
					return nil, err
				}
				out[i] = policydecision.Decision{Allowed: allowed}
			}
			return out, nil
		}).Maybe()
}

// apiPrefix is the browser API's version prefix (ADR-0327). A test
// names a route by the rest of its path and versioned puts the prefix
// on, so the prefix is written once.
const apiPrefix = "/v1"

// versioned is path under apiPrefix, unless it is one of the issuer's
// paths OpenID Connect discovery fixes, which carry none, or already
// carries it.
func versioned(path string) string {
	for _, exempt := range []string{"/.well-known/", "/oauth/", apiPrefix + "/"} {
		if strings.HasPrefix(path, exempt) {
			return path
		}
	}
	return apiPrefix + path
}

// do issues a request and returns the recorder.
func (f *fixture) do(t *testing.T, method, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var rdr *strings.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	} else {
		rdr = strings.NewReader("")
	}
	req := httptest.NewRequest(method, versioned(path), rdr)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

// sessionCookieFor seeds a signed-in user and returns its cookie.
func (f *fixture) sessionCookieFor(t *testing.T, subject, nickname string) *http.Cookie {
	t.Helper()
	g := grn.New("root", user.ServiceType, subject)
	require.NoError(t, f.users.Create(testCtx(t), user.New(g, nickname)))
	token, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, f.sessions.Create(testCtx(t), token, authn.NewSession(g, time.Hour)))
	return &http.Cookie{Name: "garam_session", Value: token}
}

func testCtx(t *testing.T) context.Context {
	t.Helper()
	return context.Background()
}

// problem is the body writeError answers for status, kind and detail,
// on a writer that names no request path, as a test's recorder does.
func problem(status int, kind, detail string) apigen.Error {
	return apigen.Error{
		Type:   "about:blank",
		Title:  http.StatusText(status),
		Status: status,
		Detail: &detail,
		Kind:   kind,
	}
}

// detailOf is a problem body's detail, empty where it carries none.
func detailOf(body apigen.Error) string {
	if body.Detail == nil {
		return ""
	}
	return *body.Detail
}

func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &v))
	return v
}

func TestLogin_Redirects(t *testing.T) {
	f := newFixture(t)
	rec := f.do(t, "GET", "/auth/login/google", "")
	assert.Equal(t, http.StatusFound, rec.Code)
	assert.Contains(t, rec.Header().Get("Location"), "https://idp.example/auth?state=")

	var state, verifier bool
	for _, c := range rec.Result().Cookies() {
		switch c.Name {
		case "garam_oauth_state":
			state = true
		case "garam_oauth_verifier":
			verifier = true
		}
	}
	assert.True(t, state, "state cookie set")
	assert.True(t, verifier, "verifier cookie set")
}

// TestLogin_UnknownProvider holds the refusal the callback half of this
// flow makes too: a provider nothing registered is not there, and
// `Login` says so. The registered provider beside it is the control —
// the same route under a name the fixture registered redirects, so the
// 404 tracks the provider rather than a surface that refuses every
// login.
func TestLogin_UnknownProvider(t *testing.T) {
	f := newFixture(t)

	rec := f.do(t, "GET", "/auth/login/github", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)

	rec = f.do(t, "GET", "/auth/login/google", "")
	assert.Equal(t, http.StatusFound, rec.Code)
}

// TestOauthCallback_UnknownProvider holds the refusal the other half of
// this flow already makes: a provider nothing registered is not there,
// and the callback says so the way `Login` does. The registered
// provider beside it is the control — the same request, missing the
// same cookies, is refused as unauthenticated instead, so the 404
// tracks the provider rather than a surface that refuses every
// callback.
func TestOauthCallback_UnknownProvider(t *testing.T) {
	f := newFixture(t)

	rec := f.do(t, "GET", "/auth/callback/github?code=ok&state=s", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)

	rec = f.do(t, "GET", "/auth/callback/google?code=ok&state=s", "")
	assert.Equal(t, http.StatusUnauthorized, rec.Code,
		"past the provider check a callback carrying no state is refused for another reason")
}

// TestLogin_ShedsLoadPastTheLiveStateBound drives the endpoint at the
// rate the code before the bound accepted: one request, one write,
// nothing in the way. Every login up to MaxLiveOAuthStates redirects;
// the one past the bound is refused with 429 rather than written. A
// spent state then admits one more — the control: the refusal tracks
// the states still live, not the number of requests the endpoint has
// seen, which would refuse this one too.
func TestLogin_ShedsLoadPastTheLiveStateBound(t *testing.T) {
	f := newFixture(t)
	// Each request is from an address of its own, so what refuses is the
	// deployment's bound and not one address's.
	var sent int
	login := func() *httptest.ResponseRecorder {
		sent++
		req := httptest.NewRequest(http.MethodGet, versioned("/auth/login/google"), nil)
		req.RemoteAddr = fmt.Sprintf("198.51.%d.%d:1234", sent/256, sent%256)
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		return rec
	}
	for range authn.MaxLiveOAuthStates {
		rec := login()
		require.Equal(t, http.StatusFound, rec.Code)
	}

	rec := login()
	assert.Equal(t, http.StatusTooManyRequests, rec.Code)

	// A completed callback spends its state; stand in for it.
	var spent string
	for spent = range f.states.expiryOf {
		break
	}
	_, err := f.states.Consume(testCtx(t), spent)
	require.NoError(t, err)
	rec = login()
	assert.Equal(t, http.StatusFound, rec.Code)
}

func TestListProviders_ReflectsRegistration(t *testing.T) {
	// A provider the server was never given is absent from the list;
	// the one it was given is the control, so the absence is
	// registration and not an endpoint that names nothing.
	f := newFixture(t)
	rec := f.do(t, "GET", "/auth/providers", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []string{"google"}, decodeBody[[]string](t, rec))

	f = newFixture(t, &fakeProvider{name: "second"})
	rec = f.do(t, "GET", "/auth/providers", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []string{"google", "second"}, decodeBody[[]string](t, rec))
}

// oauthStateCookie is the state cookie the callback compares against.
func oauthStateCookie(value string) *http.Cookie {
	return &http.Cookie{Name: "garam_oauth_state", Value: value}
}

// oauthVerifierCookie is the PKCE verifier cookie the callback requires.
func oauthVerifierCookie(value string) *http.Cookie {
	return &http.Cookie{Name: "garam_oauth_verifier", Value: value}
}

// callbackFixture wires a fixture whose provider returns an identity,
// so a callback that clears both guards reaches a session.
func callbackFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.provider.identity = &authn.Identity{Subject: "123", Nickname: "Ada"}
	return f
}

func TestOauthCallback_StateAndVerifierGuards(t *testing.T) {
	// The state the provider hands back in the callback URL. Every
	// case below sends it; only the cookies differ.
	const returnedState = "state-abc"
	const verifier = "verifier-xyz"

	// The accepted case is the control: every refusal below is that
	// same request with one cookie changed, so removing a guard turns
	// its refusal into the control's 302 instead of leaving a 401 that
	// arrives for another reason. Both refusals answer
	// `unauthenticated`, so the message is what separates the state
	// guard from the verifier guard.
	tests := []struct {
		name        string
		cookies     []*http.Cookie
		wantStatus  int
		wantMessage string
	}{
		{
			name:       "matching state and a present verifier",
			cookies:    []*http.Cookie{oauthStateCookie(returnedState), oauthVerifierCookie(verifier)},
			wantStatus: http.StatusFound,
		},
		{
			name:        "state cookie holds a different value",
			cookies:     []*http.Cookie{oauthStateCookie("state-zzz"), oauthVerifierCookie(verifier)},
			wantStatus:  http.StatusUnauthorized,
			wantMessage: "oauth state mismatch",
		},
		{
			name:        "state cookie holds a prefix of the returned state",
			cookies:     []*http.Cookie{oauthStateCookie("state-ab"), oauthVerifierCookie(verifier)},
			wantStatus:  http.StatusUnauthorized,
			wantMessage: "oauth state mismatch",
		},
		{
			name:        "state cookie extends the returned state",
			cookies:     []*http.Cookie{oauthStateCookie(returnedState + "d"), oauthVerifierCookie(verifier)},
			wantStatus:  http.StatusUnauthorized,
			wantMessage: "oauth state mismatch",
		},
		{
			name:        "state cookie is empty",
			cookies:     []*http.Cookie{oauthStateCookie(""), oauthVerifierCookie(verifier)},
			wantStatus:  http.StatusUnauthorized,
			wantMessage: "oauth state mismatch",
		},
		{
			name:        "state cookie is absent",
			cookies:     []*http.Cookie{oauthVerifierCookie(verifier)},
			wantStatus:  http.StatusUnauthorized,
			wantMessage: "oauth state mismatch",
		},
		{
			name:        "verifier cookie is absent",
			cookies:     []*http.Cookie{oauthStateCookie(returnedState)},
			wantStatus:  http.StatusUnauthorized,
			wantMessage: "missing pkce verifier",
		},
		{
			name:        "verifier cookie is empty",
			cookies:     []*http.Cookie{oauthStateCookie(returnedState), oauthVerifierCookie("")},
			wantStatus:  http.StatusUnauthorized,
			wantMessage: "missing pkce verifier",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := callbackFixture(t)
			// The login that started this flow issued the state the
			// query carries; only the cookies differ between cases.
			require.NoError(t, f.states.Issue(testCtx(t), returnedState, time.Minute, signingUp))

			rec := f.do(t, "GET", "/auth/callback/google?code=ok&state="+returnedState, "", tt.cookies...)

			require.Equal(t, tt.wantStatus, rec.Code)
			if tt.wantStatus == http.StatusFound {
				assert.Equal(t, "/console", rec.Header().Get("Location"))
				return
			}
			body := decodeBody[apigen.Error](t, rec)
			assert.Equal(t, "unauthenticated", body.Kind)
			assert.Equal(t, tt.wantMessage, detailOf(body))
		})
	}
}

// sessionCookieIn returns the session cookie the response sets, or nil
// when it sets none.
func sessionCookieIn(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == "garam_session" {
			return c
		}
	}
	return nil
}

// signingUp is what a login started from the register page asked for,
// with the age confirmed.
var signingUp = authn.LoginAsked{AgeConfirmed: true}

// startSignUp starts a login with provider as the register page does,
// with the age confirmed.
func (f *fixture) startSignUp(t *testing.T, provider string) *httptest.ResponseRecorder {
	t.Helper()
	rec := f.postForm(t, "/auth/login/"+provider, "ageConfirmed=true")
	require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
	return rec
}

// accountBy is the account provider's subject signs in to.
func (f *fixture) accountBy(t *testing.T, provider, subject string) grn.GRN {
	t.Helper()
	signIn, err := authn.ProviderSignIn(provider, subject)
	require.NoError(t, err)
	g, err := f.signIns.Find(testCtx(t), signIn)
	require.NoError(t, err)
	return g
}

// accountNamed is the account username signs in to.
func (f *fixture) accountNamed(t *testing.T, username string) grn.GRN {
	t.Helper()
	signIn, err := authn.UsernameSignIn(username)
	require.NoError(t, err)
	g, err := f.signIns.Find(testCtx(t), signIn)
	require.NoError(t, err)
	return g
}

// callback issues the callback a login's redirect would produce for
// state, carrying the cookies that login set.
func (f *fixture) callback(t *testing.T, state string) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, "GET", "/auth/callback/google?code=ok&state="+state, "",
		oauthStateCookie(state), oauthVerifierCookie("verifier-xyz"))
}

// TestOauthCallback_StateIsSingleUse is the replay: the same callback
// request twice, cookies included, as anyone holding a captured one
// would send it. Expiring the cookies asks the browser to drop them
// and binds nobody else, so the first attempt is the control — the
// second is refused because the state was spent, not because the
// request differs from one that worked.
func TestOauthCallback_StateIsSingleUse(t *testing.T) {
	const returnedState = "state-abc"
	f := callbackFixture(t)
	require.NoError(t, f.states.Issue(testCtx(t), returnedState, time.Minute, signingUp))

	rec := f.callback(t, returnedState)
	require.Equal(t, http.StatusFound, rec.Code)
	require.NotNil(t, sessionCookieIn(rec), "session cookie set")

	rec = f.callback(t, returnedState)

	require.Equal(t, http.StatusUnauthorized, rec.Code)
	body := decodeBody[apigen.Error](t, rec)
	assert.Equal(t, "unauthenticated", body.Kind)
	assert.Equal(t, "oauth state not live", detailOf(body))
	assert.Nil(t, sessionCookieIn(rec), "no session for the replay")
}

// TestOauthCallback_StateMustBeLive covers the two states a callback
// meets that no replay produced: one no login issued — a code with a
// state of the sender's own choosing — and one whose flow has run out.
// The accepted case is the control, and its message separates this
// refusal from the state guard's.
func TestOauthCallback_StateMustBeLive(t *testing.T) {
	const returnedState = "state-abc"
	tests := []struct {
		name       string
		issue      bool
		ttl        time.Duration
		wantStatus int
	}{
		{
			name:       "a state a login issued and nothing has spent",
			issue:      true,
			ttl:        time.Minute,
			wantStatus: http.StatusFound,
		},
		{
			name:       "a state no login issued",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "a state whose flow has run out",
			issue:      true,
			ttl:        -time.Minute,
			wantStatus: http.StatusUnauthorized,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := callbackFixture(t)
			if tt.issue {
				require.NoError(t, f.states.Issue(testCtx(t), returnedState, tt.ttl, signingUp))
			}

			rec := f.callback(t, returnedState)

			require.Equal(t, tt.wantStatus, rec.Code)
			if tt.wantStatus == http.StatusFound {
				assert.NotNil(t, sessionCookieIn(rec), "session cookie set")
				return
			}
			body := decodeBody[apigen.Error](t, rec)
			assert.Equal(t, "unauthenticated", body.Kind)
			assert.Equal(t, "oauth state not live", detailOf(body))
			assert.Nil(t, sessionCookieIn(rec), "no session")
		})
	}
}

// TestOauthCallback_RefusedExchangeLeavesStateLive holds the decision
// that a failed callback spends nothing: the state is spent where a
// session is about to exist, not where a request arrives, so a probe
// that cannot pass the provider costs the browser its sign-in.
func TestOauthCallback_RefusedExchangeLeavesStateLive(t *testing.T) {
	const returnedState = "state-abc"
	f := callbackFixture(t)
	require.NoError(t, f.states.Issue(testCtx(t), returnedState, time.Minute, signingUp))
	f.provider.identity, f.provider.err = nil, errorx.New(errorx.KindUnauthenticated, "token exchange")

	rec := f.callback(t, returnedState)
	require.Equal(t, http.StatusUnauthorized, rec.Code)
	require.Equal(t, "token exchange", detailOf(decodeBody[apigen.Error](t, rec)))

	// The control: the browser that owns the state completes with it
	// afterwards, which it cannot do if the refusal spent it.
	f.provider.identity, f.provider.err = &authn.Identity{Subject: "123", Nickname: "Ada"}, nil

	rec = f.callback(t, returnedState)

	require.Equal(t, http.StatusFound, rec.Code)
	assert.NotNil(t, sessionCookieIn(rec), "session cookie set")
}

func TestOauthCallback_ExpiresSingleUseCookies(t *testing.T) {
	const returnedState = "state-abc"
	f := callbackFixture(t)
	require.NoError(t, f.states.Issue(testCtx(t), returnedState, time.Minute, signingUp))

	rec := f.do(t, "GET", "/auth/callback/google?code=ok&state="+returnedState, "",
		oauthStateCookie(returnedState), oauthVerifierCookie("verifier-xyz"))
	require.Equal(t, http.StatusFound, rec.Code)

	set := map[string]*http.Cookie{}
	for _, c := range rec.Result().Cookies() {
		set[c.Name] = c
	}
	require.NotNil(t, set["garam_session"], "session cookie set")

	// Expiry is an instruction to the browser, so the property is a
	// Set-Cookie carrying a negative MaxAge — not the absence of one.
	for _, name := range []string{"garam_oauth_state", "garam_oauth_verifier"} {
		c := set[name]
		require.NotNil(t, c, "%s cleared", name)
		assert.Negative(t, c.MaxAge, "%s cleared", name)
		assert.Empty(t, c.Value, "%s cleared", name)
	}
}

func TestLoginCallbackMeLogout_RoundTrip(t *testing.T) {
	f := newFixture(t)
	f.provider.identity = &authn.Identity{Subject: "123", Nickname: "Ada"}

	// Login to obtain state and verifier cookies.
	rec := f.startSignUp(t, "google")
	var cookies []*http.Cookie
	var state string
	for _, c := range rec.Result().Cookies() {
		cookies = append(cookies, c)
		if c.Name == "garam_oauth_state" {
			state = c.Value
		}
	}
	require.NotEmpty(t, state)

	// Callback issues a session cookie and makes the user.
	rec = f.do(t, "GET", "/auth/callback/google?code=ok&state="+state, "", cookies...)
	require.Equal(t, http.StatusFound, rec.Code)
	var session *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "garam_session" {
			session = c
		}
	}
	require.NotNil(t, session, "session cookie set")

	// Me returns the user made.
	rec = f.do(t, "GET", "/me", "", session)
	require.Equal(t, http.StatusOK, rec.Code)
	me := decodeBody[apigen.User](t, rec)
	assert.Equal(t, "Ada", me.Nickname)
	assert.Equal(t, f.accountBy(t, "google", "123").String(), me.Grn)

	// Logout revokes the session.
	rec = f.do(t, "POST", "/auth/logout", "", session)
	assert.Equal(t, http.StatusNoContent, rec.Code)
	rec = f.do(t, "GET", "/me", "", session)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

// TestMe_NoSession reads the request with a session against the same
// request without one: the control is what stops being answered if
// /me starts refusing every caller.
func TestMe_NoSession(t *testing.T) {
	f := newFixture(t)

	rec := f.do(t, "GET", "/me", "", f.sessionCookieFor(t, "ada", "Ada"))
	require.Equal(t, http.StatusOK, rec.Code)

	rec = f.do(t, "GET", "/me", "")
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestPrincipal_RecordedOnlyWhenAuthenticated(t *testing.T) {
	tests := []struct {
		name   string
		signIn bool
		want   string
	}{
		{name: "signed in", signIn: true, want: "grn:root/iam/user/ada"},
		{name: "anonymous"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			req := httptest.NewRequest("GET", versioned("/me"), nil)
			if tt.signIn {
				req.AddCookie(f.sessionCookieFor(t, "ada", "Ada"))
			}

			var principal api.Principal
			f.handler.ServeHTTP(httptest.NewRecorder(), api.WithPrincipal(req, &principal))

			assert.Equal(t, tt.want, principal.GRN)
		})
	}
}

// reports collects what the handlers write to the default logger, which
// is where a failure a handler decided not to raise is the only
// evidence there is. A handler may still be running on another
// goroutine when a test reads this, so the buffer is guarded.
type reports struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (r *reports) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.Write(p)
}

func (r *reports) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.String()
}

// captureReports points the default logger at a buffer for the length
// of one test. slog.Default is process-wide, so the previous one is put
// back; nothing in this package runs in parallel.
func captureReports(t *testing.T) *reports {
	t.Helper()
	out := &reports{}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(out, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return out
}

// createOrg creates an org via the API and returns its identifier.
func createOrg(t *testing.T, f *fixture, owner *http.Cookie, name string) string {
	t.Helper()
	rec := f.do(t, "POST", "/orgs", `{"name":"`+name+`"}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code)
	body := decodeBody[apigen.Organization](t, rec)
	g, err := grn.Parse(body.Grn)
	require.NoError(t, err)
	return g.Identifier
}

// TestOrgUpdate_RefusesANameThatIsEmpty covers the check between the
// body and the store. An empty name is well-formed JSON in a
// well-typed field, so nothing upstream refuses it and the store would
// take it: what a caller renaming an organization to nothing gets is
// decided here and nowhere else.
//
// The rename that succeeds is the control, so what the refusal answers
// is the empty name and not a handler refusing every patch.
func TestOrgUpdate_RefusesANameThatIsEmpty(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit(permission{grn.New("root", user.ServiceType, "owner-sub"), org.ActionOrgEdit})

	rec := f.do(t, "PATCH", "/orgs/"+slug, `{"name":""}`, owner)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Equal(t, "invalid_argument", decodeBody[apigen.Error](t, rec).Kind)

	rec = f.do(t, "PATCH", "/orgs/"+slug, `{"name":"acme2"}`, owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "acme2", decodeBody[apigen.Organization](t, rec).Name)
}

func TestOrgFlow_RoleEnforcement(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	stranger := f.sessionCookieFor(t, "stranger-sub", "Stranger")

	slug := createOrg(t, f, owner, "acme")
	ownerGRN := grn.New("root", user.ServiceType, "owner-sub")
	memberGRN := grn.New("root", user.ServiceType, "member-sub")
	f.permit(
		permission{ownerGRN, org.ActionOrgRead},
		permission{ownerGRN, org.ActionOrgEdit},
		permission{ownerGRN, org.ActionOrgDelete},
		permission{memberGRN, org.ActionOrgRead},
		permission{memberGRN, org.ActionOrgMemberList},
	)

	// Owner reads and renames.
	rec := f.do(t, "GET", "/orgs/"+slug, "", owner)
	assert.Equal(t, http.StatusOK, rec.Code)
	rec = f.do(t, "PATCH", "/orgs/"+slug, `{"name":"acme2"}`, owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "acme2", decodeBody[apigen.Organization](t, rec).Name)

	// Stranger is forbidden, and the error kind says why.
	rec = f.do(t, "GET", "/orgs/"+slug, "", stranger)
	require.Equal(t, http.StatusForbidden, rec.Code)
	assert.Equal(t, "permission_denied", decodeBody[apigen.Error](t, rec).Kind)

	// A plain member can read but not update or delete.
	member := f.sessionCookieFor(t, "member-sub", "Member")
	orgGRN := grn.Org(slug)
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRN, memberGRN, org.RoleMember)))

	rec = f.do(t, "GET", "/orgs/"+slug, "", member)
	assert.Equal(t, http.StatusOK, rec.Code)
	rec = f.do(t, "PATCH", "/orgs/"+slug, `{"name":"nope"}`, member)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	rec = f.do(t, "DELETE", "/orgs/"+slug, "", member)
	assert.Equal(t, http.StatusForbidden, rec.Code)

	// Membership list shows both members.
	rec = f.do(t, "GET", "/orgs/"+slug+"/members", "", member)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Len(t, decodeBody[[]apigen.Member](t, rec), 2)

	// Only the owner can delete, and with another member only what they
	// were shown.
	rec = f.do(t, "DELETE", "/orgs/"+slug, "", owner)
	assert.Equal(t, http.StatusConflict, rec.Code)
	f.server.WithPolicyRelay(&storedPolicies{})
	rec = f.do(t, "DELETE", "/orgs/"+slug+"?confirmation="+deletionShown(t, f, slug, owner).Confirmation, "", owner)
	assert.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	rec = f.do(t, "GET", "/orgs/"+slug, "", owner)
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestListOrgMembers_Nicknames(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")

	ownerGRN := grn.New("root", user.ServiceType, "owner-sub")
	adaGRN := grn.New("root", user.ServiceType, "ada-sub")
	f.sessionCookieFor(t, "ada-sub", "Ada")
	orgGRN := grn.Org(slug)
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRN, adaGRN, org.RoleMember)))
	f.permit(permission{ownerGRN, org.ActionOrgMemberList})

	nicknames := func(t *testing.T) map[string]*string {
		t.Helper()
		rec := f.do(t, "GET", "/orgs/"+slug+"/members", "", owner)
		require.Equal(t, http.StatusOK, rec.Code)
		members := decodeBody[[]apigen.Member](t, rec)
		require.Len(t, members, 2)
		byGRN := make(map[string]*string, len(members))
		for _, m := range members {
			byGRN[m.UserGrn] = m.Nickname
		}
		return byGRN
	}

	got := nicknames(t)
	require.NotNil(t, got[ownerGRN.String()])
	assert.Equal(t, "Owner", *got[ownerGRN.String()])
	require.NotNil(t, got[adaGRN.String()])
	assert.Equal(t, "Ada", *got[adaGRN.String()])

	// The membership read and the name read are separate queries. A
	// user deleted between them resolves to no nickname; the listing
	// still succeeds, and the GRN is not offered as a substitute.
	f.users.remove(adaGRN)
	got = nicknames(t)
	assert.Nil(t, got[adaGRN.String()])
	require.NotNil(t, got[ownerGRN.String()])
	assert.Equal(t, "Owner", *got[ownerGRN.String()])
}

func TestListOrgs_OnlyMine(t *testing.T) {
	f := newFixture(t)
	alice := f.sessionCookieFor(t, "alice-sub", "Alice")
	bob := f.sessionCookieFor(t, "bob-sub", "Bob")

	createOrg(t, f, alice, "alice-org")
	createOrg(t, f, bob, "bob-org")

	rec := f.do(t, "GET", "/orgs", "", alice)
	require.Equal(t, http.StatusOK, rec.Code)
	orgs := decodeBody[apigen.OrganizationPage](t, rec).Organizations
	require.Len(t, orgs, 1)
	assert.Equal(t, "alice-org", orgs[0].Name)
	require.NotNil(t, orgs[0].Role)
	assert.Equal(t, apigen.Role("owner"), *orgs[0].Role)
}

// TestCreateOrg_RequiresAuth reads the same body under a session
// against the same body without one: the control is what stops being
// created if the route starts refusing every caller, or if the body
// itself is what the 401 is really about.
func TestCreateOrg_RequiresAuth(t *testing.T) {
	f := newFixture(t)

	rec := f.do(t, "POST", "/orgs", `{"name":"acme"}`, f.sessionCookieFor(t, "ada", "Ada"))
	require.Equal(t, http.StatusCreated, rec.Code)

	rec = f.do(t, "POST", "/orgs", `{"name":"acme"}`)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestInvitationFlow_Lifecycle(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")

	// Members cannot invite; owners (admin+) can.
	member := f.sessionCookieFor(t, "member-sub", "Member")
	orgGRN := grn.Org(slug)
	memberGRN := grn.New("root", user.ServiceType, "member-sub")
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRN, memberGRN, org.RoleMember)))
	f.permit(permission{grn.New("root", user.ServiceType, "owner-sub"), org.ActionOrgInvitationManage})

	rec := f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member"}`, member)
	assert.Equal(t, http.StatusForbidden, rec.Code)

	rec = f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member"}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code)
	created := decodeBody[apigen.Invitation](t, rec).Token
	require.NotNil(t, created, "a link invitation answers its token")
	token := *created
	require.NotEmpty(t, token)

	// The invitee accepts and joins with the invitation role.
	invitee := f.sessionCookieFor(t, "invitee-sub", "Invitee")
	rec = f.do(t, "POST", "/invitations/"+token+"/accept", "", invitee)
	require.Equal(t, http.StatusOK, rec.Code)
	m := decodeBody[apigen.Member](t, rec)
	assert.Equal(t, apigen.RoleMember, m.Role)
	assert.Equal(t, "grn:root/iam/user/invitee-sub", m.UserGrn)
	require.NotNil(t, m.Nickname)
	assert.Equal(t, "Invitee", *m.Nickname)

	// Used tokens are rejected.
	rec = f.do(t, "POST", "/invitations/"+token+"/accept", "", invitee)
	assert.Equal(t, http.StatusConflict, rec.Code)

	// Unknown tokens 404.
	rec = f.do(t, "POST", "/invitations/nope/accept", "", invitee)
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestCreateInvitation_DefaultsExpiry(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit(permission{grn.New("root", user.ServiceType, "owner-sub"), org.ActionOrgInvitationManage})

	rec := f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member"}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code)
	inv := decodeBody[apigen.Invitation](t, rec)
	assert.WithinDuration(t, time.Now().UTC().Add(7*24*time.Hour), inv.ExpiresAt, time.Minute)
}

func TestAcceptInvitation_Expired(t *testing.T) {
	f := newFixture(t)
	invitee := f.sessionCookieFor(t, "invitee-sub", "Invitee")

	orgGRN := grn.Org("acme")
	creator := grn.New("root", user.ServiceType, "owner-sub")
	expired := org.NewInvitation("expired-tok", orgGRN, org.RoleMember, creator, time.Now().Add(-time.Hour))
	require.NoError(t, f.orgs.CreateInvitation(testCtx(t), expired))

	rec := f.do(t, "POST", "/invitations/expired-tok/accept", "", invitee)
	require.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, "failed_precondition", decodeBody[apigen.Error](t, rec).Kind)
}

// TestListPaging_RefusesWhatNoPageAnswered holds the one scheme every
// list pages by (#2957): a negative size and a token no page of the
// list answered are each refused with 400 before the store is read,
// and the unpaged read is the control that the endpoint answers.
func TestListPaging_RefusesWhatNoPageAnswered(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit(
		permission{userGRNOf("owner-sub"), org.ActionGroupRead},
		permission{userGRNOf("owner-sub"), org.ActionProjectRead},
		permission{userGRNOf("owner-sub"), org.ActionBotRead},
	)

	endpoints := map[string]string{
		"orgs":     "/orgs",
		"groups":   "/orgs/" + slug + "/groups",
		"projects": "/orgs/" + slug + "/projects",
		"bots":     "/orgs/" + slug + "/bots",
	}
	refused := []struct{ name, kind, param, query string }{
		{"negative size", "out_of_range", "pageSize", "pageSize=-1"},
		{"size past int32", "invalid_argument", "pageSize", "pageSize=4294967296"},
		{"a token no page answered", "invalid_argument", "pageToken", "pageToken=nonsense"},
		{"a token that is no pair", "invalid_argument", "pageToken", "pageToken=e30"},
	}
	for endpoint, path := range endpoints {
		t.Run(endpoint, func(t *testing.T) {
			control := f.do(t, "GET", path, "", owner)
			require.Equal(t, http.StatusOK, control.Code, "the endpoint answers its first page")

			for _, tt := range refused {
				t.Run(tt.name, func(t *testing.T) {
					rec := f.do(t, "GET", path+"?"+tt.query, "", owner)

					require.Equal(t, http.StatusBadRequest, rec.Code)
					body := decodeBody[apigen.Error](t, rec)
					assert.Equal(t, tt.kind, body.Kind)
					assert.Contains(t, detailOf(body), tt.param)
				})
			}
		})
	}
}

// TestListPaging_ASizePastTheBoundIsTheBound holds that no size reads a
// list whole: the largest int32 is accepted and answers a page, which
// is the control that a refusal above is the parameter's range and not
// a list that has stopped answering.
func TestListPaging_ASizePastTheBoundIsTheBound(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	createOrg(t, f, owner, "acme")
	createOrg(t, f, owner, "beta")
	createOrg(t, f, owner, "gamma")

	for _, query := range []string{"", "?pageSize=0", "?pageSize=2147483647"} {
		rec := f.do(t, "GET", "/orgs"+query, "", owner)
		require.Equal(t, http.StatusOK, rec.Code, query)
		page := decodeBody[apigen.OrganizationPage](t, rec)
		assert.Len(t, page.Organizations, 3, query)
		assert.Nil(t, page.NextPageToken, "three organizations fit one page")
	}
}

func TestUpdateMe_ChangesOnlyTheSessionsOwnNickname(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")
	f.sessionCookieFor(t, "bo", "Bo")

	rec := f.do(t, "PATCH", "/me", `{"nickname":"  Ada L.  ","grn":"grn:root/iam/user/bo"}`, ada)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "Ada L.", decodeBody[apigen.User](t, rec).Nickname)
	rec = f.do(t, "GET", "/me", "", ada)
	assert.Equal(t, "Ada L.", decodeBody[apigen.User](t, rec).Nickname)
	bo, err := f.users.Get(testCtx(t), grn.New("root", user.ServiceType, "bo"))
	require.NoError(t, err)
	assert.Equal(t, "Bo", bo.Nickname, "a request names no one but its session's user")
}

func TestUpdateMe_RefusesWhatIsNotANickname(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")
	for name, body := range map[string]string{
		"empty":    `{"nickname":""}`,
		"blank":    `{"nickname":"   "}`,
		"too long": `{"nickname":"` + strings.Repeat("a", user.NicknameMaxLength+1) + `"}`,
		"NUL":      `{"nickname":"a\u0000b"}`,
		"no field": `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			rec := f.do(t, "PATCH", "/me", body, ada)

			assert.Equal(t, http.StatusBadRequest, rec.Code)
			me := f.do(t, "GET", "/me", "", ada)
			assert.Equal(t, "Ada", decodeBody[apigen.User](t, me).Nickname)
		})
	}
}

func TestMyPreferences_ReadEveryNotificationAsOnForAPersonWhoChoseNothing(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")

	rec := f.do(t, "GET", "/me/preferences", "", ada)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, apigen.Notifications{Chats: true, HandOffs: true, Faults: true},
		decodeBody[apigen.Preferences](t, rec).Notifications)
}

func TestUpdateMyPreferences_ChangesTheNamedFieldsOfTheSessionsOwnUserOnly(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")
	bo := f.sessionCookieFor(t, "bo", "Bo")

	rec := f.do(t, "PATCH", "/me/preferences", `{"notifications":{"chats":false}}`, ada)

	require.Equal(t, http.StatusOK, rec.Code)
	want := apigen.Notifications{Chats: false, HandOffs: true, Faults: true}
	assert.Equal(t, want, decodeBody[apigen.Preferences](t, rec).Notifications)
	rec = f.do(t, "GET", "/me/preferences", "", ada)
	assert.Equal(t, want, decodeBody[apigen.Preferences](t, rec).Notifications, "kept")
	rec = f.do(t, "PATCH", "/me/preferences", `{"notifications":{"faults":false}}`, ada)
	assert.Equal(t, apigen.Notifications{Chats: false, HandOffs: true, Faults: false},
		decodeBody[apigen.Preferences](t, rec).Notifications, "a field left out stays as it was")
	rec = f.do(t, "GET", "/me/preferences", "", bo)
	assert.Equal(t, apigen.Notifications{Chats: true, HandOffs: true, Faults: true},
		decodeBody[apigen.Preferences](t, rec).Notifications, "another person's are untouched")
}

func TestMyPreferences_MailNothingUntilThePersonTurnsEmailOn(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")
	bo := f.sessionCookieFor(t, "bo", "Bo")

	rec := f.do(t, "GET", "/me/preferences", "", ada)
	assert.False(t, decodeBody[apigen.Preferences](t, rec).Notifications.Email, "off for a person who chose nothing")

	rec = f.do(t, "PATCH", "/me/preferences", `{"notifications":{"email":true}}`, ada)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, apigen.Notifications{Chats: true, HandOffs: true, Faults: true, Email: true},
		decodeBody[apigen.Preferences](t, rec).Notifications, "the choice leaves the other kinds on")

	rec = f.do(t, "PATCH", "/me/preferences", `{"notifications":{"chats":false}}`, ada)
	assert.True(t, decodeBody[apigen.Preferences](t, rec).Notifications.Email, "a patch naming another kind keeps it")
	rec = f.do(t, "GET", "/me/preferences", "", bo)
	assert.False(t, decodeBody[apigen.Preferences](t, rec).Notifications.Email, "another person's is untouched")
	rec = f.do(t, "PATCH", "/me/preferences", `{"notifications":{"email":"yes"}}`, ada)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestUpdateMyPreferences_RefusesWhatIsNotABoolean(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")
	for name, body := range map[string]string{
		"not a boolean": `{"notifications":{"chats":"no"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			rec := f.do(t, "PATCH", "/me/preferences", body, ada)

			assert.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}

func TestUpdateMe_NeedsASession(t *testing.T) {
	f := newFixture(t)

	rec := f.do(t, "PATCH", "/me", `{"nickname":"Ada"}`)

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestMyPreferences_NeedASession(t *testing.T) {
	f := newFixture(t)

	assert.Equal(t, http.StatusUnauthorized, f.do(t, "GET", "/me/preferences", "").Code)
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "PATCH", "/me/preferences", `{}`).Code)
}

func TestMyLanguage_FollowsTheSystemUntilChosenAndIsKeptPerPerson(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")
	bo := f.sessionCookieFor(t, "bo", "Bo")

	rec := f.do(t, "GET", "/me/preferences", "", ada)
	assert.Equal(t, apigen.LanguageSystem, decodeBody[apigen.Preferences](t, rec).Language)

	rec = f.do(t, "PATCH", "/me/preferences", `{"language":"ko"}`, ada)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, apigen.LanguageKo, decodeBody[apigen.Preferences](t, rec).Language)

	rec = f.do(t, "PATCH", "/me/preferences", `{"notifications":{"chats":false}}`, ada)
	assert.Equal(t, apigen.LanguageKo, decodeBody[apigen.Preferences](t, rec).Language, "a notification change leaves the language")
	rec = f.do(t, "GET", "/me/preferences", "", bo)
	assert.Equal(t, apigen.LanguageSystem, decodeBody[apigen.Preferences](t, rec).Language, "another person's is untouched")
}

func TestUpdateMyPreferences_RefusesALanguageItDoesNotKnow(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")

	for _, body := range []string{`{"language":"fr"}`, `{"language":""}`} {
		rec := f.do(t, "PATCH", "/me/preferences", body, ada)

		assert.Equal(t, http.StatusBadRequest, rec.Code, body)
	}
	rec := f.do(t, "GET", "/me/preferences", "", ada)
	assert.Equal(t, apigen.LanguageSystem, decodeBody[apigen.Preferences](t, rec).Language)
}

// TestServer_AnswersTheBrowserAPIUnderV1Alone holds the version prefix
// (ADR-0327): the same route answers under /v1 and is not there
// without it, since nothing keeps the unversioned path as an alias.
func TestServer_AnswersTheBrowserAPIUnderV1Alone(t *testing.T) {
	f := newFixture(t)
	cookie := f.sessionCookieFor(t, "ada", "Ada")

	for path, want := range map[string]int{
		apiPrefix + "/me": http.StatusOK,
		"/me":             http.StatusNotFound,
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		assert.Equal(t, want, rec.Code, path)
	}
}

// A person keeps their menu of an organization they are a member of,
// named by its slug, and of no other; what they kept of one they left is
// not answered.
func TestMyPreferences_KeepTheMenuOfAMembersOwnOrganizations(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")
	bo := f.sessionCookieFor(t, "bo", "Bo")
	acme := createOrg(t, f, ada, "acme")

	rec := f.do(t, "PATCH", "/me/preferences", `{"cowork":{"`+acme+`":{"order":["a","b"],"favorites":[]}}}`, ada)
	require.Equal(t, http.StatusOK, rec.Code)
	// A patch that knows no menu leaves it.
	require.Equal(t, http.StatusOK, f.do(t, "PATCH", "/me/preferences", `{"language":"ko"}`, ada).Code)
	rec = f.do(t, "GET", "/me/preferences", "", ada)
	menus := decodeBody[apigen.Preferences](t, rec).Cowork
	require.NotNil(t, menus)
	assert.Equal(t, map[string]apigen.CoworkMenu{acme: {Order: &[]string{"a", "b"}, Favorites: &[]string{}}}, *menus)

	rec = f.do(t, "PATCH", "/me/preferences", `{"cowork":{"`+acme+`":{"order":["a"]}}}`, bo)
	assert.Equal(t, http.StatusNotFound, rec.Code, "not a member")
	assert.Nil(t, decodeBody[apigen.Preferences](t, f.do(t, "GET", "/me/preferences", "", bo)).Cowork)

	rec = f.do(t, "PATCH", "/me/preferences", `{"cowork":{"a\u0000b":{"order":["a"]}}}`, ada)
	assert.Equal(t, http.StatusBadRequest, rec.Code, "not an organization's name")

	long := strings.Repeat("a", 65)
	rec = f.do(t, "PATCH", "/me/preferences", `{"cowork":{"`+acme+`":{"order":["`+long+`"]}}}`, ada)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

// unmovedMemberships answers that a change of who is in what moves no
// party, as the fixture holds no guardrail.
type unmovedMemberships struct{}

func (unmovedMemberships) Proposed(
	context.Context, policyfeed.Membership, []policyfeed.Entity,
) ([]policyfeed.Entry, error) {
	return nil, nil
}
