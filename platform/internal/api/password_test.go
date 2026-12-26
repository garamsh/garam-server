package api_test

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/argon2"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The password these tests register with. It is a fixture of this file
// and no account outside it is created with one.
const registeredPassword = "correct-horse-battery-staple"

// inviteTo seeds an organization and a live invitation into it,
// returning the token. Joining an organization is authorized by
// holding one (ADR-0006), so the tests of a registration that joins
// start from an invitation.
func inviteTo(t *testing.T, f *fixture, slug, token string) string {
	t.Helper()
	orgGRN := grn.Org(slug)
	require.NoError(t, f.orgs.CreateOrg(testCtx(t), org.NewOrganization(orgGRN, slug)))
	creator := grn.New("root", user.ServiceType, "owner-sub")
	inv := org.NewInvitation(token, orgGRN, org.RoleMember, creator, time.Now().UTC().Add(time.Hour))
	require.NoError(t, f.orgs.CreateInvitation(testCtx(t), inv))
	return token
}

// registerBody renders a registration request.
func registerBody(token, username, password string) string {
	return fmt.Sprintf(`{"invitationToken":%q,"username":%q,"password":%q,"ageConfirmed":true}`, token, username, password)
}

// openRegisterBody renders a registration request that presents no
// invitation (ADR-0353).
func openRegisterBody(username, password string) string {
	return fmt.Sprintf(`{"username":%q,"password":%q,"ageConfirmed":true}`, username, password)
}

// loginBody renders a sign-in request.
func loginBody(username, password string) string {
	return fmt.Sprintf(`{"username":%q,"password":%q}`, username, password)
}

// accountsNamed counts the users nickname names.
func (f *fixture) accountsNamed(nickname string) int {
	f.users.mu.Lock()
	defer f.users.mu.Unlock()
	n := 0
	for _, u := range f.users.byID {
		if u.Nickname == nickname {
			n++
		}
	}
	return n
}

// sessionCookie returns the session cookie a response set, or nil.
func sessionCookie(rec *http.Response) *http.Cookie {
	for _, c := range rec.Cookies() {
		if c.Name == "garam_session" && c.Value != "" {
			return c
		}
	}
	return nil
}

// TestRegisterPassword_CreatesTheAccountTheInvitationNames walks the
// whole route: an invitation becomes an account, a membership, and a
// session, with no provider anywhere in it.
func TestRegisterPassword_CreatesTheAccountTheInvitationNames(t *testing.T) {
	f := newFixture(t)
	token := inviteTo(t, f, "acme", "invite-tok")

	rec := f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", registeredPassword))
	require.Equal(t, http.StatusCreated, rec.Code)

	created := decodeBody[apigen.PasswordRegistrationResult](t, rec)
	alice := f.accountNamed(t, "alice").String()
	assert.Equal(t, alice, created.User.Grn)
	assert.Regexp(t, `^grn:root/iam/user/usr-[0-9a-f]{32}$`, alice, "the identifier says nothing of the username")
	require.NotNil(t, created.Membership, "the invitation's membership is answered")
	assert.Equal(t, apigen.RoleMember, created.Membership.Role)
	assert.Equal(t, alice, created.Membership.UserGrn)

	cookie := sessionCookie(rec.Result())
	require.NotNil(t, cookie, "registration signs the new account in")

	rec = f.do(t, "GET", "/me", "", cookie)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, alice, decodeBody[apigen.User](t, rec).Grn)
}

// TestRegisterPassword_WithoutAnInvitationCreatesAnAccountInNoOrganization
// is the open half of ADR-0353: anyone may register, the account is
// signed in and can sign in again, and it joins no organization.
func TestRegisterPassword_WithoutAnInvitationCreatesAnAccountInNoOrganization(t *testing.T) {
	f := newFixture(t)

	rec := f.do(t, "POST", "/auth/password/register", openRegisterBody("bob", registeredPassword))
	require.Equal(t, http.StatusCreated, rec.Code)

	created := decodeBody[apigen.PasswordRegistrationResult](t, rec)
	assert.Equal(t, f.accountNamed(t, "bob").String(), created.User.Grn)
	assert.Nil(t, created.Membership, "no invitation, no membership")
	assert.Equal(t, 0, f.orgs.claimed(), "no invitation was claimed")

	cookie := sessionCookie(rec.Result())
	require.NotNil(t, cookie, "registration signs the new account in")
	rec = f.do(t, "GET", "/me", "", cookie)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, f.accountNamed(t, "bob").String(), decodeBody[apigen.User](t, rec).Grn)

	rec = f.do(t, "POST", "/auth/password/login", loginBody("bob", registeredPassword))
	assert.Equal(t, http.StatusOK, rec.Code, "the password signs the account in again")

	rec = f.do(t, "POST", "/auth/password/register", openRegisterBody("bob", registeredPassword))
	assert.Equal(t, http.StatusConflict, rec.Code, "the username is taken")
}

// signUpFrom posts a registration as a connection from remote would,
// carrying forwarded as its X-Forwarded-For where it is not empty.
func signUpFrom(t *testing.T, f *fixture, remote, forwarded, body string) *httptest.ResponseRecorder {
	t.Helper()
	return postFrom(f, "/v1/auth/password/register", remote, forwarded, body)
}

func postFrom(f *fixture, path, remote, forwarded, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = remote
	if forwarded != "" {
		req.Header.Set("X-Forwarded-For", forwarded)
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

// TestRegisterPassword_WithoutAnInvitationKeepsToABoundOfItsOwn holds
// that a flood of sign-ups sheds sign-ups and never a password sign-in:
// the sign-up keeps a slot in the sign-ups' own bound and none in the
// password-attempt one, and past its bound it creates nothing.
func TestRegisterPassword_WithoutAnInvitationKeepsToABoundOfItsOwn(t *testing.T) {
	f := newFixture(t)
	token := inviteTo(t, f, "acme", "invite-tok")
	require.Equal(t, http.StatusCreated,
		f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", registeredPassword)).Code)

	require.Equal(t, http.StatusCreated,
		f.do(t, "POST", "/auth/password/register", openRegisterBody("bob", registeredPassword)).Code)
	assert.Len(t, f.signUps.clients(), 1, "the sign-up keeps its slot")
	assert.Empty(t, f.attempts.live, "and takes none of the password sign-ins'")

	f.signUps.fill(authn.MaxLiveSignUps)
	rec := f.do(t, "POST", "/auth/password/register", openRegisterBody("carol", registeredPassword))
	assert.Equal(t, http.StatusTooManyRequests, rec.Code, "shed before anything is hashed")
	assert.Nil(t, sessionCookie(rec.Result()))
	assert.Zero(t, f.accountsNamed("carol"), "and nothing is created")

	// The controls: with the sign-up bound full, a password sign-in and
	// a registration an invitation gates are both answered.
	assert.Equal(t, http.StatusOK,
		f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword)).Code)
	second := inviteTo(t, f, "globex", "second-tok")
	assert.Equal(t, http.StatusCreated,
		f.do(t, "POST", "/auth/password/register", registerBody(second, "dave", registeredPassword)).Code)
}

// TestRegisterPassword_WithoutAnInvitationBoundsEachClientAddress holds
// the per-address bound: one address takes MaxSignUpsPerClient sign-ups
// a window, and another address is not refused for it.
func TestRegisterPassword_WithoutAnInvitationBoundsEachClientAddress(t *testing.T) {
	f := newFixture(t)

	for i := range authn.MaxSignUpsPerClient {
		rec := signUpFrom(t, f, "203.0.113.7:4000", "", openRegisterBody(fmt.Sprintf("user-%d", i), registeredPassword))
		require.Equal(t, http.StatusCreated, rec.Code, "sign-up %d of the address", i)
	}
	rec := signUpFrom(t, f, "203.0.113.7:4001", "", openRegisterBody("one-too-many", registeredPassword))
	assert.Equal(t, http.StatusTooManyRequests, rec.Code, "the address has spent its sign-ups")

	// The control: another address signs up in the same window.
	rec = signUpFrom(t, f, "198.51.100.4:4000", "", openRegisterBody("elsewhere", registeredPassword))
	assert.Equal(t, http.StatusCreated, rec.Code)
}

// TestRegisterPassword_BoundsOneIPv6Network holds the bound of a /48,
// whose holder has an address for each sign-up.
func TestRegisterPassword_BoundsOneIPv6Network(t *testing.T) {
	f := newFixture(t)
	for i := range authn.MaxSignUpsPerNetwork {
		require.NoError(t, f.signUps.Record(testCtx(t), fmt.Sprint(i),
			authn.Client{Address: fmt.Sprintf("2001:db8:1:%x::/64", i), Network: "2001:db8:1::/48"}))
	}
	rec := signUpFrom(t, f, "[2001:db8:1:ffff::9]:4000", "", openRegisterBody("within", registeredPassword))
	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
	rec = signUpFrom(t, f, "[2001:db8:2:ffff::9]:4000", "", openRegisterBody("beside", registeredPassword))
	assert.Equal(t, http.StatusCreated, rec.Code)
}

// TestRegisterPassword_ReadsTheClientThroughTrustedProxiesAlone holds
// whose address a sign-up is counted against: X-Forwarded-For is read
// only from a trusted peer, from its right end, past the trusted hops,
// so what a client writes into it cannot choose its own key.
func TestRegisterPassword_ReadsTheClientThroughTrustedProxiesAlone(t *testing.T) {
	cfg := api.Config{SessionTTL: time.Hour, TokenURL: fixtureTokenURL,
		Proxies: api.Proxies{
			Own:  []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("192.0.2.0/25")},
			Edge: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")},
		}}

	for _, tc := range []struct {
		name      string
		remote    string
		forwarded string
		want      string
	}{
		{"through a trusted proxy", "10.1.2.3:5000", "203.0.113.9", "203.0.113.9"},
		{"past trusted hops", "10.1.2.3:5000", "203.0.113.9, 10.0.0.5", "203.0.113.9"},
		{"a client-written entry left of it", "10.1.2.3:5000", "198.51.100.66, 203.0.113.9", "203.0.113.9"},
		{"an untrusted peer's header", "198.51.100.4:5000", "203.0.113.9", "198.51.100.4"},
		{"a trusted peer with no header", "10.1.2.3:5000", "", "10.1.2.3"},
		{"through the edge", "10.1.2.3:5000", "203.0.113.9, 192.0.2.200, 10.0.0.5", "203.0.113.9"},
		{"a made up entry, one who sends through the edge, and the edge", "10.1.2.3:5000", "203.0.113.9, 192.0.2.150, 192.0.2.200", "192.0.2.150"},
		{"an own address before the edge", "10.1.2.3:5000", "203.0.113.9, 10.0.0.5, 192.0.2.200", "10.0.0.5"},
		{"a range of both lists, which is the edge's", "10.1.2.3:5000", "203.0.113.9, 192.0.2.7, 192.0.2.8", "192.0.2.7"},
		{"the edge as the peer", "192.0.2.200:5000", "198.51.100.66, 203.0.113.9", "203.0.113.9"},
		{"the edge as the end of the chain", "10.1.2.3:5000", "192.0.2.200", "192.0.2.200"},
		{"nothing readable before the edge", "10.1.2.3:5000", "not-an-address, 192.0.2.200", "10.1.2.3"},
		{"a hop that does not parse", "10.1.2.3:5000", "not-an-address", "10.1.2.3"},
		{"an IPv6 address, by its /64", "10.1.2.3:5000", "2001:db8:1:2:3:4:5:6", "2001:db8:1:2::/64"},
		{"an IPv6 peer", "[2001:db8:1:2::9]:5000", "", "2001:db8:1:2::/64"},
		{"an IPv4 address written as IPv6", "10.1.2.3:5000", "::ffff:203.0.113.9", "203.0.113.9"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixtureConfigured(t, cfg)
			rec := signUpFrom(t, f, tc.remote, tc.forwarded, openRegisterBody("alice", registeredPassword))
			require.Equal(t, http.StatusCreated, rec.Code)
			assert.Equal(t, []string{tc.want}, f.signUps.clients())
		})
	}
}

// TestRegisterPassword_WithoutAnInvitationAFailureLeavesNoUser holds
// the cleanup of an open registration: a credential that could not be
// stored takes the user it was for with it, so the username stays free.
func TestRegisterPassword_WithoutAnInvitationAFailureLeavesNoUser(t *testing.T) {
	f := newFixture(t)

	f.credentials.refuseCreates(true)
	rec := f.do(t, "POST", "/auth/password/register", openRegisterBody("alice", registeredPassword))
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Nil(t, sessionCookie(rec.Result()))
	assert.Zero(t, f.accountsNamed("alice"), "the user it created is gone")

	// The control: once the store answers, the same request succeeds.
	f.credentials.refuseCreates(false)
	rec = f.do(t, "POST", "/auth/password/register", openRegisterBody("alice", registeredPassword))
	assert.Equal(t, http.StatusCreated, rec.Code)
}

// TestLoginPassword_RoundTrip signs out and back in, which is the
// property the whole change exists for: a person signs in with a
// username and a password and gets the session an OAuth callback gives
// (ADR-0005).
func TestLoginPassword_RoundTrip(t *testing.T) {
	f := newFixture(t)
	token := inviteTo(t, f, "acme", "invite-tok")
	rec := f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", registeredPassword))
	require.Equal(t, http.StatusCreated, rec.Code)
	require.Equal(t, http.StatusNoContent, f.do(t, "POST", "/auth/logout", "", sessionCookie(rec.Result())).Code)

	rec = f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, f.accountNamed(t, "alice").String(), decodeBody[apigen.User](t, rec).Grn)

	cookie := sessionCookie(rec.Result())
	require.NotNil(t, cookie)
	rec = f.do(t, "GET", "/me", "", cookie)
	assert.Equal(t, http.StatusOK, rec.Code)
}

// TestLoginPassword_UnknownUserAndWrongPasswordAreOneAnswer is the
// defect this endpoint is most likely to introduce: a refusal that
// says which of the two was wrong hands out the account list one
// username at a time. The two responses are compared whole — status
// and body — and neither may set a session.
//
// The accepted case is the control. Without it a handler that refused
// every request identically would satisfy every assertion here.
func TestLoginPassword_UnknownUserAndWrongPasswordAreOneAnswer(t *testing.T) {
	f := newFixture(t)
	token := inviteTo(t, f, "acme", "invite-tok")
	require.Equal(t, http.StatusCreated,
		f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", registeredPassword)).Code)

	wrongPassword := f.do(t, "POST", "/auth/password/login", loginBody("alice", "wrong-password-entirely"))
	unknownUser := f.do(t, "POST", "/auth/password/login", loginBody("mallory", "wrong-password-entirely"))

	assert.Equal(t, http.StatusUnauthorized, wrongPassword.Code)
	assert.Equal(t, unknownUser.Code, wrongPassword.Code, "one status")
	assert.Equal(t, unknownUser.Body.String(), wrongPassword.Body.String(), "one body, byte for byte")
	assert.Nil(t, sessionCookie(wrongPassword.Result()))
	assert.Nil(t, sessionCookie(unknownUser.Result()))

	// The control for the two searches below: each body is a real
	// refusal with a detail in it, so what is absent is the username
	// and not the response.
	require.Contains(t, wrongPassword.Body.String(), "detail")
	require.Contains(t, unknownUser.Body.String(), "detail")

	// Nor does either name the username it was asked about.
	assert.NotContains(t, wrongPassword.Body.String(), "alice")
	assert.NotContains(t, unknownUser.Body.String(), "mallory")

	// The control.
	accepted := f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword))
	require.Equal(t, http.StatusOK, accepted.Code, "the right password is still accepted")
	require.NotNil(t, sessionCookie(accepted.Result()))
}

// TestLoginPassword_RefusalCarriesNothingThatWasSent holds the rule
// that a password is never placed in an error message (ADR-0041).
func TestLoginPassword_RefusalCarriesNothingThatWasSent(t *testing.T) {
	f := newFixture(t)
	token := inviteTo(t, f, "acme", "invite-tok")
	require.Equal(t, http.StatusCreated,
		f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", registeredPassword)).Code)

	const sent = "swordfish-swordfish-swordfish"
	rec := f.do(t, "POST", "/auth/password/login", loginBody("alice", sent))
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	body := rec.Body.String()
	// The control for the search itself: the body is a real refusal
	// with a detail in it, so the absence below is the password's and
	// not an empty response's.
	require.Contains(t, body, "detail")
	assert.NotContains(t, body, sent, "the password does not reach the error body")
	assert.NotContains(t, body, "swordfish")

	// The same holds for a refusal raised before any account is looked
	// up, where the password is what was wrong. It takes a live
	// invitation of its own: the first registration spent token.
	second := inviteTo(t, f, "acme", "invite-tok-2")
	rec = f.do(t, "POST", "/auth/password/register", registerBody(second, "bob", "short"))
	require.Equal(t, http.StatusBadRequest, rec.Code)
	assert.NotContains(t, rec.Body.String(), "short")
	assert.Contains(t, rec.Body.String(), fmt.Sprint(authn.MinPasswordLength), "it names the bound instead")
}

// TestLoginPassword_ShedsLoadPastTheLiveAttemptBound establishes that
// the bound reaches this path, by driving it rather than by reading
// the code. ADR-0030 bounds the OAuth login endpoint because it
// writes; this endpoint spends an Argon2id computation instead, and
// the bound is what decides whether that happens at all — so a request
// carrying the *right* password is shed too.
//
// Releasing one slot and repeating is the control: it shows the
// refusal tracks the attempts still live rather than the number of
// requests seen, which would refuse the last one as well.
func TestLoginPassword_ShedsLoadPastTheLiveAttemptBound(t *testing.T) {
	f := newFixture(t)
	token := inviteTo(t, f, "acme", "invite-tok")
	require.Equal(t, http.StatusCreated,
		f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", registeredPassword)).Code)

	f.attempts.fill(authn.MaxLivePasswordAttempts)

	rec := f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword))
	assert.Equal(t, http.StatusTooManyRequests, rec.Code, "shed before anything is hashed")
	assert.Nil(t, sessionCookie(rec.Result()))

	f.attempts.releaseOne()
	rec = f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword))
	assert.Equal(t, http.StatusOK, rec.Code)
}

// TestLoginPassword_OneClientKeepsNobodyElseOut holds ADR-0415: what one
// client gets wrong, for one username or for many, refuses that client
// and leaves everybody else's way in open.
func TestLoginPassword_OneClientKeepsNobodyElseOut(t *testing.T) {
	const near, far = "203.0.113.7:4000", "198.51.100.4:4000"
	f := newFixture(t)
	for _, name := range []string{"alice", "bob"} {
		require.Equal(t, http.StatusCreated, signUpFrom(t, f, far, "", openRegisterBody(name, registeredPassword)).Code)
	}
	login := func(from, username, password string) *httptest.ResponseRecorder {
		return postFrom(f, "/v1/auth/password/login", from, "", loginBody(username, password))
	}
	wrong := func(username string) string {
		var last *httptest.ResponseRecorder
		for range authn.MaxPasswordAttemptsPerHolder {
			require.Equal(t, http.StatusUnauthorized, login(near, username, "wrong-password-entirely").Code)
		}
		last = login(near, username, "wrong-password-entirely")
		require.Equal(t, http.StatusTooManyRequests, last.Code)
		return last.Body.String()
	}
	assert.Equal(t, wrong("alice"), wrong("mallory"), "an account that is not there is counted and refused alike")
	assert.Equal(t, http.StatusTooManyRequests, login(near, "alice", registeredPassword).Code, "nor is the right one tried there")
	assert.Equal(t, http.StatusOK, login(far, "alice", registeredPassword).Code, "who holds the account signs in from elsewhere")
	assert.Equal(t, http.StatusOK, login(near, "bob", registeredPassword).Code, "and another person from there")

	for i := range authn.MaxPasswordAttemptsPerClient - 2*authn.MaxPasswordAttemptsPerHolder {
		require.NoError(t, f.attempts.Record(testCtx(t), authn.NewSignInAttempt(fmt.Sprint(i), authn.Client{Address: "203.0.113.7"}, fmt.Sprint("name-", i))))
	}
	assert.Equal(t, http.StatusTooManyRequests, login(near, "bob", registeredPassword).Code, "the client has spent all of its own")
	assert.Equal(t, http.StatusOK, login(far, "bob", registeredPassword).Code)
}

// TestLoginPassword_ReleasesTheSlotItVerified holds the property that
// keeps the bound off ordinary traffic: only failures accumulate.
func TestLoginPassword_ReleasesTheSlotItVerified(t *testing.T) {
	f := newFixture(t)
	token := inviteTo(t, f, "acme", "invite-tok")
	require.Equal(t, http.StatusCreated,
		f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", registeredPassword)).Code)

	require.Equal(t, http.StatusOK,
		f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword)).Code)
	assert.Empty(t, f.attempts.live, "a verification that succeeded holds no slot")

	require.Equal(t, http.StatusUnauthorized,
		f.do(t, "POST", "/auth/password/login", loginBody("alice", "wrong-password-entirely")).Code)
	assert.Len(t, f.attempts.live, 1, "one that failed does")
}

// TestLoginPassword_ReportsASlotItCouldNotRelease covers the failure
// that arrives after the answer is settled. The verification succeeded,
// so the sign-in stands either way; what a store that cannot free the
// slot costs is one held against the live-attempt bound until it
// lapses, and the line is the only record that it happened. Both
// directions are asserted, because a report raised on the branch where
// the release worked is silence exactly where one is needed.
func TestLoginPassword_ReportsASlotItCouldNotRelease(t *testing.T) {
	reported := captureReports(t)
	f := newFixture(t)
	token := inviteTo(t, f, "acme", "invite-tok")
	require.Equal(t, http.StatusCreated,
		f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", registeredPassword)).Code)

	require.Equal(t, http.StatusOK,
		f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword)).Code)
	require.NotContains(t, reported.String(), "password attempt not released",
		"a release that worked is not reported")

	f.attempts.refuseRelease()
	require.Equal(t, http.StatusOK,
		f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword)).Code,
		"the sign-in stands: freeing the slot is what failed")
	assert.Contains(t, reported.String(), "password attempt not released")
}

// TestLoginPassword_ReportsAVerifierItCouldNotUpgrade covers the other
// half of the rule the upgrade is written to: the failure is reported
// and not raised, because refusing a valid sign-in over maintenance
// would cost more than carrying the old parameters one login longer
// (ADR-0041). A sign-in that succeeds is only half of that — one whose
// upgrade failed silently succeeds too, and leaves nothing saying the
// stored population stopped converging.
func TestLoginPassword_ReportsAVerifierItCouldNotUpgrade(t *testing.T) {
	reported := captureReports(t)
	f := newFixture(t)
	token := inviteTo(t, f, "acme", "invite-tok")
	require.Equal(t, http.StatusCreated,
		f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", registeredPassword)).Code)
	alice := f.accountNamed(t, "alice")

	require.NoError(t, f.credentials.Replace(testCtx(t), alice, f.credentials.held(alice), supersededVerifier(t, registeredPassword)))
	require.Equal(t, http.StatusOK,
		f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword)).Code)
	require.NotContains(t, reported.String(), "password verifier not upgraded",
		"an upgrade that worked is not reported")

	require.NoError(t, f.credentials.Replace(testCtx(t), alice, f.credentials.held(alice), supersededVerifier(t, registeredPassword)))
	f.credentials.refuseReplace()
	require.Equal(t, http.StatusOK,
		f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword)).Code,
		"the sign-in stands: rewriting the verifier is what failed")
	assert.Contains(t, reported.String(), "password verifier not upgraded")
	assert.False(t, f.credentials.held(alice).AtCurrentPolicy(),
		"and what is stored is still the superseded verifier")
}

// TestLoginPassword_UpgradedByAnotherMeanwhile: a sign-in whose verifier
// another took the place of while it re-hashed is checked against that one,
// so both of two at once succeed, and a password changed meanwhile does
// not sign in.
func TestLoginPassword_UpgradedByAnotherMeanwhile(t *testing.T) {
	for name, tc := range map[string]struct {
		password string
		want     int
	}{
		"by the same password": {registeredPassword, http.StatusOK},
		"by another password":  {"another " + registeredPassword, http.StatusUnauthorized},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			token := inviteTo(t, f, "acme", "invite-tok")
			require.Equal(t, http.StatusCreated,
				f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", registeredPassword)).Code)
			alice := f.accountNamed(t, "alice")
			superseded := supersededVerifier(t, registeredPassword)
			require.NoError(t, f.credentials.Replace(testCtx(t), alice, f.credentials.held(alice), superseded))
			meanwhile, err := authn.NewVerifier(authn.Password(tc.password))
			require.NoError(t, err)
			f.credentials.beforeReplace = func() {
				f.credentials.beforeReplace = nil
				require.NoError(t, f.credentials.Replace(testCtx(t), alice, superseded, meanwhile))
			}

			assert.Equal(t, tc.want, f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword)).Code)
			assert.Equal(t, meanwhile, f.credentials.held(alice), "what took its place stands")
		})
	}
}

// TestLoginPassword_UpgradesASupersededVerifier holds the upgrade path
// end to end: a credential stored under weaker parameters still signs
// in, and is rewritten at the current policy on the way out, so the
// stored population converges without anyone being asked to reset
// (ADR-0041).
func TestLoginPassword_UpgradesASupersededVerifier(t *testing.T) {
	f := newFixture(t)
	token := inviteTo(t, f, "acme", "invite-tok")
	require.Equal(t, http.StatusCreated,
		f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", registeredPassword)).Code)

	alice := f.accountNamed(t, "alice")
	superseded := supersededVerifier(t, registeredPassword)
	require.NoError(t, f.credentials.Replace(testCtx(t), alice, f.credentials.held(alice), superseded))
	require.False(t, f.credentials.held(alice).AtCurrentPolicy())

	require.Equal(t, http.StatusOK,
		f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword)).Code)

	held := f.credentials.held(alice)
	assert.NotEqual(t, superseded, held, "the verifier was rewritten")
	assert.True(t, held.AtCurrentPolicy(), "at the current parameters")
	assert.NoError(t, held.Match(registeredPassword), "and still the same password")
}

func TestRegisterPassword_RefusesWithoutALiveInvitation(t *testing.T) {
	f := newFixture(t)
	// The control: with a live invitation the same request is accepted,
	// so the refusals below are the invitation's state and nothing else.
	live := inviteTo(t, f, "acme", "live-tok")
	require.Equal(t, http.StatusCreated,
		f.do(t, "POST", "/auth/password/register", registerBody(live, "alice", registeredPassword)).Code)

	orgGRN := grn.Org("acme")
	creator := grn.New("root", user.ServiceType, "owner-sub")
	expired := org.NewInvitation("expired-tok", orgGRN, org.RoleMember, creator, time.Now().UTC().Add(-time.Hour))
	require.NoError(t, f.orgs.CreateInvitation(testCtx(t), expired))

	for _, tc := range []struct {
		name  string
		token string
		want  int
	}{
		{"unknown", "no-such-token", http.StatusNotFound},
		{"expired", "expired-tok", http.StatusConflict},
		{"already accepted", "live-tok", http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := f.do(t, "POST", "/auth/password/register", registerBody(tc.token, "bob", registeredPassword))
			assert.Equal(t, tc.want, rec.Code)
			assert.Nil(t, sessionCookie(rec.Result()))
		})
	}
}

func TestRegisterPassword_RefusesAUsernameThatIsTakenOrUnusable(t *testing.T) {
	f := newFixture(t)
	first := inviteTo(t, f, "acme", "first-tok")
	require.Equal(t, http.StatusCreated,
		f.do(t, "POST", "/auth/password/register", registerBody(first, "alice", registeredPassword)).Code)

	orgGRN := grn.Org("acme")
	creator := grn.New("root", user.ServiceType, "owner-sub")
	second := org.NewInvitation("second-tok", orgGRN, org.RoleMember, creator, time.Now().UTC().Add(time.Hour))
	require.NoError(t, f.orgs.CreateInvitation(testCtx(t), second))

	rec := f.do(t, "POST", "/auth/password/register", registerBody("second-tok", "alice", registeredPassword))
	assert.Equal(t, http.StatusConflict, rec.Code, "the username is taken")

	for _, username := range []string{"", "Alice", "al ice", "alice!", strings.Repeat("a", 64)} {
		rec = f.do(t, "POST", "/auth/password/register", registerBody("second-tok", username, registeredPassword))
		assert.Equal(t, http.StatusBadRequest, rec.Code, "username %q cannot name an account", username)
	}

	// None of the refusals spent the invitation: an unusable username
	// is refused before the claim, and a taken one releases it.
	rec = f.do(t, "POST", "/auth/password/register", registerBody("second-tok", "bob", registeredPassword))
	assert.Equal(t, http.StatusCreated, rec.Code)
}

// TestRegisterPassword_RefusesAnUnusablePasswordBeforeClaiming holds
// that a password of the wrong length is refused before the claim, so
// it never holds the invitation a concurrent valid request could have
// spent (#1381).
func TestRegisterPassword_RefusesAnUnusablePasswordBeforeClaiming(t *testing.T) {
	f := newFixture(t)
	token := inviteTo(t, f, "acme", "invite-tok")

	for _, password := range []string{"short", strings.Repeat("p", authn.MaxPasswordLength+1)} {
		rec := f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", password))
		assert.Equal(t, http.StatusBadRequest, rec.Code)
	}
	assert.Equal(t, 0, f.orgs.claimed(), "neither refusal claimed the invitation")

	// The control: an acceptable password claims it, so the count above
	// reads claims rather than standing still.
	rec := f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", registeredPassword))
	require.Equal(t, http.StatusCreated, rec.Code)
	assert.Equal(t, 1, f.orgs.claimed())
}

// TestRegisterPassword_AFailureAfterTheUserIsCreatedLeavesNothing
// holds the cleanup a claimed registration owes (#1381): the user it
// created is deleted and the invitation is released, so a retry with
// the same username and token is not refused as taken or spent.
func TestRegisterPassword_AFailureAfterTheUserIsCreatedLeavesNothing(t *testing.T) {
	f := newFixture(t)
	token := inviteTo(t, f, "acme", "invite-tok")

	f.credentials.refuseCreates(true)
	rec := f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", registeredPassword))
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Nil(t, sessionCookie(rec.Result()))

	assert.Zero(t, f.accountsNamed("alice"), "the user it created is gone")
	assert.False(t, f.orgs.spent(token), "the invitation is live again")

	// The control: the same request, once the credential store answers,
	// is accepted, so the refusal above was the failure under test.
	f.credentials.refuseCreates(false)
	rec = f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", registeredPassword))
	assert.Equal(t, http.StatusCreated, rec.Code)
	assert.True(t, f.orgs.spent(token))
}

// TestRegisterPassword_ACompletionThatFailsReleasesTheClaim: the last
// step, naming the new user on the claim, failing deletes the user and
// leaves the invitation live; the same request completing is the
// control.
func TestRegisterPassword_ACompletionThatFailsReleasesTheClaim(t *testing.T) {
	f := newFixture(t)
	token := inviteTo(t, f, "acme", "invite-tok")

	f.orgs.completeErr = errorx.New(errorx.KindUnavailable, "complete claim")
	rec := f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", registeredPassword))
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Zero(t, f.accountsNamed("alice"))
	assert.False(t, f.orgs.spent(token), "the claim was released")

	// The fake keeps the membership the user's deletion cascades away
	// in Postgres, so the control registers another name.
	f.orgs.completeErr = nil
	rec = f.do(t, "POST", "/auth/password/register", registerBody(token, "bob", registeredPassword))
	assert.Equal(t, http.StatusCreated, rec.Code)
	assert.True(t, f.orgs.spent(token))
}

// TestOauthCallback_RefusesAProviderSubjectInTheReservedSpace is the
// other half of the collision guard: a provider that asserts a subject
// in the space local accounts are minted from would otherwise be
// handed that account's row (ADR-0041).
func TestOauthCallback_RefusesAProviderSubjectInTheReservedSpace(t *testing.T) {
	f := newFixture(t)
	token := inviteTo(t, f, "acme", "invite-tok")
	require.Equal(t, http.StatusCreated,
		f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", registeredPassword)).Code)

	// The control: an ordinary subject completes the callback, so the
	// refusal below is the reserved prefix and not the flow.
	f.provider.identity = &authn.Identity{Subject: "ordinary-sub", Nickname: "Ordinary"}
	require.Equal(t, http.StatusFound, callbackFor(t, f).Code)

	f.provider.identity = &authn.Identity{Subject: "local-alice", Nickname: "Not Alice"}
	rec := callbackFor(t, f)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Nil(t, sessionCookie(rec.Result()))

	// Alice's account is untouched: her password still signs her in.
	require.Equal(t, http.StatusOK,
		f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword)).Code)
}

// callbackFor drives one complete OAuth login and callback, returning
// the callback's response.
func callbackFor(t *testing.T, f *fixture) *httptest.ResponseRecorder {
	t.Helper()
	login := f.startSignUp(t, "google")
	var state, verifier *http.Cookie
	for _, c := range login.Result().Cookies() {
		switch c.Name {
		case "garam_oauth_state":
			state = c
		case "garam_oauth_verifier":
			verifier = c
		}
	}
	require.NotNil(t, state)
	require.NotNil(t, verifier)
	return f.do(t, "GET", "/auth/callback/google?code=c&state="+state.Value, "", state, verifier)
}

// supersededVerifier builds the verifier a weaker policy would have
// stored, computing the tag here rather than through the code under
// test.
func supersededVerifier(t *testing.T, p string) authn.Verifier {
	t.Helper()
	const (
		memory      = 7168
		iterations  = 5
		parallelism = 1
	)
	salt := []byte("sixteen-byte-slt")
	tag := argon2.IDKey([]byte(p), salt, iterations, memory, parallelism, 32)
	return authn.Verifier(fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, memory, iterations, parallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(tag)))
}
