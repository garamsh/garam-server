package api_test

import (
	"cmp"
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/account"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/spectest"
	"github.com/garamsh/garam-server/platform/internal/user"
	garamapi "github.com/garamsh/garam/api"
	"github.com/garamsh/garam/lib/grn"
)

// fakeAccounts keeps deletions as account.Store does, of accounts that own
// alone.
type fakeAccounts struct {
	f     *fixture
	alone []account.Owned
	asked int
}

func (s *fakeAccounts) Standing(ctx context.Context, who grn.GRN) (account.Standing, error) {
	u, err := s.f.users.Get(ctx, who)
	if err != nil {
		return account.Standing{}, err
	}
	return account.Standing{Deletion: u.Deletion, HandOver: s.alone, Connections: 2}, nil
}

func (s *fakeAccounts) Request(ctx context.Context, who grn.GRN) (user.Deletion, []connection.Taken, error) {
	s.asked++
	if len(s.alone) > 0 {
		return user.Deletion{}, nil, &account.LastOwnerError{Organizations: s.alone}
	}
	u, err := s.f.users.Get(ctx, who)
	if err != nil {
		return user.Deletion{}, nil, err
	}
	u.Deletion.RequestedAt = time.Now()
	u.Deletion.DueAt = u.Deletion.RequestedAt.Add(user.DeletionWait)
	return u.Deletion, nil, nil
}

func (s *fakeAccounts) Cancel(ctx context.Context, who grn.GRN, _ string) error {
	u, err := s.f.users.Get(ctx, who)
	if err != nil {
		return err
	}
	if u.Deletion.Started() {
		return user.ErrAccountErasing
	}
	u.Deletion = user.Deletion{}
	return nil
}

// newDeletionFixture is a fixture whose accounts can be deleted.
func newDeletionFixture(t *testing.T) (*fixture, *fakeAccounts) {
	t.Helper()
	f := newFixture(t)
	return f, f.deletable()
}

func (f *fixture) deletable() *fakeAccounts {
	accounts := &fakeAccounts{f: f}
	f.server.WithAccounts(accounts).WithAccountDeletion(true)
	f.sessions.closing = func(g grn.GRN) bool {
		u, err := f.users.Get(context.Background(), g)
		return err == nil && u.Deletion.Requested()
	}
	return accounts
}

// erase begins the erasing of an account.
func (f *fixture) erase(t *testing.T, g grn.GRN) {
	t.Helper()
	u, err := f.users.Get(testCtx(t), g)
	require.NoError(t, err)
	u.Deletion = user.Deletion{RequestedAt: time.Now().Add(-user.DeletionWait), DueAt: time.Now(), StartedAt: time.Now()}
}

// TestMyDeletion_IsAskedForAndTakenBack: the date is seven days off, the
// cookie goes, and until it is taken back the account does nothing else.
func TestMyDeletion_IsAskedForAndTakenBack(t *testing.T) {
	f, _ := newDeletionFixture(t)
	cookie := f.sessionCookieFor(t, "ada", "Ada")

	before := decodeBody[apigen.AccountDeletion](t, f.do(t, "GET", "/me/deletion", "", cookie))
	assert.Equal(t, apigen.AccountDeletion{Nickname: "Ada", HandOver: []apigen.OwnedOrganization{}, Connections: 2, Offered: true}, before)

	rec := f.do(t, "PUT", "/me/deletion", "", cookie)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	due := decodeBody[apigen.AccountDeletionDue](t, rec).DueAt
	assert.WithinDuration(t, time.Now().Add(7*24*time.Hour), due, time.Minute)
	gone := sessionCookieIn(rec)
	require.NotNil(t, gone)
	assert.Negative(t, gone.MaxAge)

	refused := f.do(t, "GET", "/me", "", cookie)
	assert.Equal(t, http.StatusForbidden, refused.Code)
	assert.Equal(t, "account_closing", reasonOf(t, refused))
	after := decodeBody[apigen.AccountDeletion](t, f.do(t, "GET", "/me/deletion", "", cookie))
	require.NotNil(t, after.DueAt)
	assert.WithinDuration(t, due, *after.DueAt, 0)

	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", "/me/deletion", "", cookie).Code)
	assert.Equal(t, http.StatusOK, f.do(t, "GET", "/me", "", cookie).Code)
}

// TestRequestMyDeletion_WhereItIsOff: nothing is asked of the store and
// the person stays signed in, however old the sign-in is, while a
// deletion that was asked for is still read and taken back.
func TestRequestMyDeletion_WhereItIsOff(t *testing.T) {
	f, accounts := newDeletionFixture(t)
	f.server.WithAccountDeletion(false)
	cookie := f.sessionCookieFor(t, "ada", "Ada")
	for _, ago := range []time.Duration{0, time.Hour} {
		f.sessions.byID[cookie.Value].SignedInAt = time.Now().Add(-ago)
		rec := f.do(t, "PUT", "/me/deletion", "", cookie)
		assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), `"reason"`)
		assert.Nil(t, sessionCookie(rec.Result()))
	}
	assert.Zero(t, accounts.asked)
	assert.Equal(t, http.StatusOK, f.do(t, "GET", "/me", "", cookie).Code)
	assert.False(t, decodeBody[apigen.AccountDeletion](t, f.do(t, "GET", "/me/deletion", "", cookie)).Offered)

	f.server.WithAccountDeletion(true)
	f.sessions.byID[cookie.Value].SignedInAt = time.Now()
	require.Equal(t, http.StatusOK, f.do(t, "PUT", "/me/deletion", "", cookie).Code)
	f.server.WithAccountDeletion(false)
	standing := decodeBody[apigen.AccountDeletion](t, f.do(t, "GET", "/me/deletion", "", cookie))
	assert.NotNil(t, standing.DueAt)
	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", "/me/deletion", "", cookie).Code)
	assert.Equal(t, http.StatusOK, f.do(t, "GET", "/me", "", cookie).Code)
}

// TestRequestMyDeletion_Refusals: whoever is refused has asked nothing of
// the store, but the one owner of an organization, who is told which.
func TestRequestMyDeletion_Refusals(t *testing.T) {
	signedIn := func(change func(*authn.Session)) func(*testing.T, *fixture) *http.Cookie {
		return func(t *testing.T, f *fixture) *http.Cookie {
			cookie := f.sessionCookieFor(t, "ada", "Ada")
			change(f.sessions.byID[cookie.Value])
			return cookie
		}
	}
	ago := func(d time.Duration) func(*authn.Session) {
		// The session was opened now, from a sign-in made then.
		return func(s *authn.Session) { s.SignedInAt = time.Now().Add(-d) }
	}
	for name, tc := range map[string]struct {
		cookie func(*testing.T, *fixture) *http.Cookie
		status int
		reason string
	}{
		"signed in nine minutes ago":   {signedIn(ago(9 * time.Minute)), http.StatusOK, ""},
		"signed in eleven minutes ago": {signedIn(ago(11 * time.Minute)), http.StatusForbidden, "sign_in_again"},
		"a CLI's session":              {signedIn(func(s *authn.Session) { s.Kind = authn.SessionCLI }), http.StatusForbidden, ""},
		"no session": {func(*testing.T, *fixture) *http.Cookie {
			return &http.Cookie{Name: "garam_session", Value: "nobody's"}
		}, http.StatusUnauthorized, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f, accounts := newDeletionFixture(t)
			cookie := tc.cookie(t, f)
			rec := f.do(t, "PUT", "/me/deletion", "", cookie)
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
			if tc.status == http.StatusOK {
				assert.Equal(t, 1, accounts.asked)
				return
			}
			assert.Zero(t, accounts.asked)
			assert.Nil(t, sessionCookie(rec.Result()))
			if tc.reason != "" {
				assert.Equal(t, tc.reason, reasonOf(t, rec))
			} else {
				for _, method := range []string{"GET", "DELETE"} {
					assert.Equal(t, tc.status, f.do(t, method, "/me/deletion", "", cookie).Code, method)
				}
			}
		})
	}

	f, accounts := newDeletionFixture(t)
	accounts.alone = []account.Owned{{GRN: grn.Org("acme"), Name: "Acme"}}
	cookie := f.sessionCookieFor(t, "ada", "Ada")
	rec := f.do(t, "PUT", "/me/deletion", "", cookie)
	require.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, "last_owner", reasonOf(t, rec))
	assert.Equal(t, &[]apigen.OwnedOrganization{{Slug: "acme", Name: "Acme"}}, decodeBody[apigen.Error](t, rec).Organizations)
	assert.Nil(t, sessionCookie(rec.Result()))
}

// TestMyDeletion_FromThePhoneApp: the session the app signed in itself
// asks, and after that sign-in ended, a new one reaches the deletion and
// nothing else; the web takes it back (ADR-0461).
func TestMyDeletion_FromThePhoneApp(t *testing.T) {
	f := newAppFixture(t)
	accounts := f.deletable()
	f.registerOnWeb(t, "ada")
	signIn := func() (string, *authn.Session) {
		rec := f.post(t, password("ada", registeredPassword))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		token := decodeBody[apigen.AppSession](t, rec).AccessToken
		sess, err := f.sessions.GetClosing(t.Context(), token)
		require.NoError(t, err)
		return token, sess
	}
	as := func(method, path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(testCtx(t), method, versioned(path), nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		return rec
	}

	token, sess := signIn()
	// A token the issuer signs names no session, whoever holds it.
	bots, err := f.issuer.IssueDelegated(sess.User, userGRNOf("a-bot"), "https://garam.test/api", time.Minute)
	require.NoError(t, err)
	apps, err := f.issuer.IssueFor(sess.User, identity.AudienceCodehub)
	require.NoError(t, err)
	for name, signed := range map[string]string{"a bot's": bots, "an app's": apps.Token} {
		assert.Equal(t, http.StatusUnauthorized, as("PUT", "/me/deletion", signed).Code, name)
	}
	assert.Zero(t, accounts.asked)
	sess.SignedInAt = time.Now().Add(-11 * time.Minute)
	stale := as("PUT", "/me/deletion", token)
	require.Equal(t, http.StatusForbidden, stale.Code, stale.Body.String())
	assert.Equal(t, "sign_in_again", reasonOf(t, stale))
	assert.Zero(t, accounts.asked)

	token, _ = signIn()
	require.Equal(t, http.StatusOK, as("PUT", "/me/deletion", token).Code)

	token, _ = signIn()
	refused := as("GET", "/me", token)
	assert.Equal(t, http.StatusForbidden, refused.Code)
	assert.Equal(t, "account_closing", reasonOf(t, refused))
	standing := decodeBody[apigen.AccountDeletion](t, as("GET", "/me/deletion", token))
	require.NotNil(t, standing.DueAt)
	assert.Equal(t, http.StatusNoContent, as("DELETE", "/me/deletion", token).Code)
	assert.Equal(t, http.StatusOK, as("GET", "/me", token).Code)
}

// TestRequestMyDeletion_OnlyThePhoneAppsDeviceSession: a device's
// session asks only where its client signs a person in itself.
func TestRequestMyDeletion_OnlyThePhoneAppsDeviceSession(t *testing.T) {
	for name, tc := range map[string]struct {
		client, key string
		status      int
	}{
		"the phone app's":              {"mobile", "thumbprint", http.StatusOK},
		"a desktop's":                  {"desktop", "thumbprint", http.StatusForbidden},
		"a client nobody registered":   {"other", "thumbprint", http.StatusForbidden},
		"a CLI's, named after the app": {"mobile", "", http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			f := newAppFixture(t)
			accounts := f.deletable()
			cookie := f.sessionCookieFor(t, "ada", "Ada")
			sess := f.sessions.byID[cookie.Value]
			sess.Kind, sess.Name, sess.Key = authn.SessionCLI, tc.client, tc.key
			rec := f.do(t, "PUT", "/me/deletion", "", cookie)
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
			if tc.status != http.StatusOK {
				assert.Zero(t, accounts.asked)
				for _, method := range []string{"GET", "DELETE"} {
					assert.Equal(t, tc.status, f.do(t, method, "/me/deletion", "", cookie).Code, method)
				}
			}
		})
	}
}

// TestAccountErasing_IsNotSignedInTo: whoever shows they hold the account
// is told, by each way to sign in, and is given no session; a wrong
// password or code says what it says of any account.
func TestAccountErasing_IsNotSignedInTo(t *testing.T) {
	erasing := func(t *testing.T, rec *httptest.ResponseRecorder) {
		t.Helper()
		assert.Equal(t, http.StatusConflict, rec.Code)
		assert.Equal(t, "account_erasing", reasonOf(t, rec))
		assert.Nil(t, sessionCookie(rec.Result()))
	}
	t.Run("a password", func(t *testing.T) {
		f, _ := newDeletionFixture(t)
		token := inviteTo(t, f, "acme", "invite-tok")
		require.Equal(t, http.StatusCreated,
			f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", registeredPassword)).Code)
		f.erase(t, f.accountNamed(t, "alice"))

		rec := f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword))
		erasing(t, rec)
		wrong, nobody := f.do(t, "POST", "/auth/password/login", loginBody("alice", "not this one")), f.do(t, "POST", "/auth/password/login", loginBody("nobody", "not this one"))
		assert.Equal(t, http.StatusUnauthorized, wrong.Code)
		assert.Equal(t, nobody.Body.String(), wrong.Body.String())
	})
	t.Run("a provider", func(t *testing.T) {
		f, _ := newAppleFixture(t)
		f.deletable()
		f.provider.identity = &authn.Identity{Subject: "123", Nickname: "Ada"}
		require.NotNil(t, sessionCookie(signInBy(t, f, "google", map[string][]string{"ageConfirmed": {"true"}}, "en").Result()))
		f.erase(t, f.accountBy(t, "google", "123"))

		rec := signInBy(t, f, "google", nil, "en")
		assert.Equal(t, http.StatusFound, rec.Code)
		assert.Equal(t, "/login?error=account_erasing", rec.Header().Get("Location"))
		assert.Nil(t, sessionCookie(rec.Result()))
	})
	t.Run("a mailed code", func(t *testing.T) {
		f := newEmailFixture(t)
		f.deletable()
		require.Equal(t, http.StatusCreated, f.signUp(t, "ada@example.com", "Ada").Code)
		address, err := mail.ParseAddress("ada@example.com")
		require.NoError(t, err)
		g, err := f.signIns.Find(testCtx(t), authn.EmailSignIn(address))
		require.NoError(t, err)
		f.erase(t, g)

		flow, code := f.code(t, "ada@example.com")
		wrong := f.verify(t, "ada@example.com", flow, "00000000", "", nil)
		assert.Equal(t, "code_rejected", reasonOf(t, wrong))
		// More often than there are tries: a right code spends none.
		for i := range 2 * authn.MaxEmailCodeTries {
			nickname := []string{"", "Ada"}[i%2]
			rec := f.verify(t, "ada@example.com", flow, code, nickname, nil)
			erasing(t, rec)
		}
	})
	t.Run("a session there is", func(t *testing.T) {
		f, _ := newDeletionFixture(t)
		cookie := f.sessionCookieFor(t, "ada", "Ada")
		f.erase(t, userGRNOf("ada"))
		rec := f.do(t, "DELETE", "/me/deletion", "", cookie)
		erasing(t, rec)
	})
}

// TestAccountClosing_ReachesNoOtherRoute calls every operation of the
// specification with the session of an account being deleted: each that
// takes a session refuses it as closing, but the three on the deletion and
// the two of signing out. What a bot alone calls finds no credential of a bot, and
// a phone's notification extension no reader token. The
// two of userinfo are the issuer's, whose tests hold them.
func TestAccountClosing_ReachesNoOtherRoute(t *testing.T) {
	f, _, slug := newReadCheckFixture(t)
	f.withEveryStore()
	f.deletable()
	cookie := f.sessionCookieFor(t, "ada", "Ada")
	f.erase(t, userGRNOf("ada"))
	open := []string{"getMyDeletion", "requestMyDeletion", "cancelMyDeletion", "logout", "beginChatSignOut", "getUserInfo", "postUserInfo"}
	bodies := map[string]string{"setOperatorControlEndpoint": `{"url":"https://control.example"}`}
	unbuilt := unbuiltOperations(t)
	for _, op := range spectest.Operations(t, garamapi.OpenAPI, map[string]string{
		"org": f.slug, "bot": slug, "Garam-Contract-Version": operator.ContractVersion,
	}) {
		if op.Open || slices.Contains(open, op.ID) || slices.Contains(unbuilt, op.ID) {
			continue
		}
		req := httptest.NewRequestWithContext(testCtx(t), op.Method, op.Path, strings.NewReader(cmp.Or(bodies[op.ID], "{}")))
		req.Header = op.Header
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		ofBots := strings.Contains(op.Path, "/registered-bots/") || strings.Contains(op.Path, "/me/errands/")
		// A reader token is no session, and reads nothing of a closing
		// account.
		if (ofBots || op.ID == "listRemoteWaiting") && rec.Code == http.StatusUnauthorized {
			continue
		}
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"reason":"account_closing"`) {
			t.Errorf("%s %s %s: %d %s", op.ID, op.Method, op.Path, rec.Code, rec.Body.String())
		}
	}
	assert.Zero(t, f.sessions.closingReads)
}
