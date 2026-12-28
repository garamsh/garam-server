package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam/lib/grn"
)

// fakeEmailCodeStore is an in-memory authn.EmailCodeStore over the stores
// an account's parts are in. It counts nothing: the bounds, and what
// happens at once, are the Postgres store's, which the integration tests
// exercise.
type fakeEmailCodeStore struct {
	f    *fixture
	mu   sync.Mutex
	rows map[authn.EmailFlow]*fakeEmailCode
	// asked holds each request that was let through, and full refuses those
	// of no known browser.
	asked []authn.EmailCodeRequest
	full  bool
}

type fakeEmailCode struct {
	authn.EmailCodeRequest
	tries int
	spent bool
}

func (s *fakeEmailCodeStore) Issue(_ context.Context, r authn.EmailCodeRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.full && !r.Known {
		return authn.ErrEmailCodeRateLimited
	}
	s.asked = append(s.asked, r)
	s.rows[r.Flow] = &fakeEmailCode{EmailCodeRequest: r}
	return nil
}

func (s *fakeEmailCodeStore) Abandon(_ context.Context, flow authn.EmailFlow) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows[flow].spent = true
	return nil
}

func (s *fakeEmailCodeStore) Try(_ context.Context, flow authn.EmailFlow, address mail.Address, code authn.EmailCode) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.rows[flow]
	if !ok || row.spent || row.tries >= authn.MaxEmailCodeTries {
		return authn.ErrCodeRejected
	}
	row.tries++
	if row.Address != address || row.Code != code {
		return authn.ErrCodeRejected
	}
	return nil
}

func (s *fakeEmailCodeStore) GiveBack(_ context.Context, flow authn.EmailFlow) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows[flow].tries--
	return nil
}

func (s *fakeEmailCodeStore) SignUp(ctx context.Context, flow authn.EmailFlow, _ mail.Address, a authn.Account, open authn.Opening) error {
	if err := s.f.signIns.CreateAccount(ctx, a); err != nil {
		return err
	}
	return errors.Join(s.f.sessions.open(ctx, open), s.Abandon(ctx, flow))
}

func (s *fakeEmailCodeStore) Add(ctx context.Context, flow authn.EmailFlow, _ mail.Address, on *authn.Session, a authn.SignInAddition) error {
	if err := s.f.signIns.Add(ctx, on, a); err != nil {
		return err
	}
	return s.Abandon(ctx, flow)
}

func (s *fakeEmailCodeStore) Reset(ctx context.Context, flow authn.EmailFlow, _ mail.Address, fresh authn.Verifier, opening authn.Opening) error {
	held, err := s.f.credentials.Get(ctx, opening.User)
	if err != nil {
		return err
	}
	open, err := s.f.sessions.List(ctx, opening.User)
	if err != nil {
		return err
	}
	for _, other := range open {
		if err := s.f.sessions.Revoke(ctx, opening.User, other.ID); err != nil {
			return err
		}
	}
	return errors.Join(s.f.credentials.Replace(ctx, opening.User, held, fresh), s.f.sessions.open(ctx, opening), s.Abandon(ctx, flow))
}

// fakeKnownBrowserStore holds which way each token is known for.
type fakeKnownBrowserStore struct {
	mu   sync.Mutex
	kept map[string]authn.SignIn
}

func (s *fakeKnownBrowserStore) Known(_ context.Context, token string, signIn authn.SignIn) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	held, ok := s.kept[token]
	return ok && held.Kind == signIn.Kind && held.Hash == signIn.Hash, nil
}

func (s *fakeKnownBrowserStore) Keep(_ context.Context, token string, signIn authn.SignIn) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.kept[token] = signIn
	return nil
}

// emailFixture is a fixture whose server mails codes.
type emailFixture struct {
	*fixture
	codes      *fakeEmailCodeStore
	sender     *fakeSender
	suppressed fakeSuppressions
	results    []api.EmailCodeResult
}

func newEmailFixture(t *testing.T) *emailFixture {
	t.Helper()
	f := &emailFixture{fixture: newFixture(t), sender: &fakeSender{}, suppressed: fakeSuppressions{}}
	f.codes = &fakeEmailCodeStore{f: f.fixture, rows: map[authn.EmailFlow]*fakeEmailCode{}}
	f.server.WithEmailSignUp(api.EmailSignUp{Codes: f.codes, Sender: f.sender, Suppressions: f.suppressed,
		Asked: func(r api.EmailCodeResult) { f.results = append(f.results, r) }}).
		WithKnownBrowsers(&fakeKnownBrowserStore{kept: map[string]authn.SignIn{}})
	return f
}

var mailedDigits = regexp.MustCompile(`Your code: (\d{4} \d{4})\n`)

// code asks for a code to address and answers the flow, and the code as
// the mail writes it.
func (f *emailFixture) code(t *testing.T, address string, cookies ...*http.Cookie) (flow, code string) {
	t.Helper()
	rec := f.do(t, "POST", "/auth/email/code", jsonOf(t, map[string]any{"email": address}), cookies...)
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	sent := decodeBody[apigen.EmailCodeSent](t, rec)
	assert.WithinDuration(t, time.Now().Add(authn.EmailCodeTTL), sent.ExpiresAt, time.Minute)
	digits := mailedDigits.FindStringSubmatch(f.sender.sent[len(f.sender.sent)-1].Text)
	require.NotNil(t, digits, "the mail carries the code")
	return sent.Flow, digits[1]
}

// verify uses a code; with a name it signs up, and changed replaces parts
// of the request.
func (f *emailFixture) verify(t *testing.T, address, flow, code, nickname string, changed map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	body := map[string]any{"email": address, "flow": flow, "code": code, "password": registeredPassword}
	if nickname != "" {
		body["nickname"], body["ageConfirmed"] = nickname, true
	}
	for key, value := range changed {
		body[key] = value
	}
	return f.do(t, "POST", "/auth/email/verify", jsonOf(t, body))
}

// signUp makes an account of address and answers its session.
func (f *emailFixture) signUp(t *testing.T, address, nickname string) *httptest.ResponseRecorder {
	t.Helper()
	flow, code := f.code(t, address)
	rec := f.verify(t, address, flow, code, nickname, nil)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	return rec
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return string(raw)
}

// TestEmail_IsRefusedWhereNoCodeIsMailed: a server given no codes offers
// no address and takes a username; one given them is the control.
func TestEmail_IsRefusedWhereNoCodeIsMailed(t *testing.T) {
	without, with := newFixture(t), newEmailFixture(t)
	for path, body := range map[string]string{
		"/auth/email/code":   `{"email":"ada@example.com"}`,
		"/auth/email/verify": `{"email":"ada@example.com","flow":"f","code":"12345678","password":"` + registeredPassword + `"}`,
	} {
		rec := without.do(t, "POST", path, body)
		require.Equal(t, http.StatusConflict, rec.Code, path)
		assert.Equal(t, "mail_unconfigured", reasonOf(t, rec))
	}
	assert.Equal(t, []string{"google"}, decodeBody[[]string](t, without.do(t, "GET", "/auth/providers", "")))
	assert.Equal(t, http.StatusCreated,
		without.do(t, "POST", "/auth/password/register", openRegisterBody("alice", registeredPassword)).Code)

	assert.Equal(t, []string{"email", "google"}, decodeBody[[]string](t, with.do(t, "GET", "/auth/providers", "")))
	token := inviteTo(t, with.fixture, "acme", "invite-tok")
	for _, body := range []string{openRegisterBody("alice", registeredPassword), registerBody(token, "alice", registeredPassword)} {
		rec := with.do(t, "POST", "/auth/password/register", body)
		require.Equal(t, http.StatusConflict, rec.Code)
		assert.Equal(t, "email_required", reasonOf(t, rec))
	}
	assert.Empty(t, with.users.byID)
	assert.False(t, with.orgs.spent(token))
}

// TestEmail_SignsUpAndSignsIn: a code makes the account of the address
// whatever case it is typed in, the address is one an invitation mailed to
// it admits, and afterwards it signs in with its password.
func TestEmail_SignsUpAndSignsIn(t *testing.T) {
	f := newEmailFixture(t)

	flow, code := f.code(t, " Ada@Example.COM ")
	m := f.sender.sent[0]
	assert.Equal(t, "ada@example.com", m.To.Mailbox())
	assert.Equal(t, "[garam] 확인 코드 · Your confirmation code", m.Subject)
	for _, form := range []string{m.Text, m.HTML} {
		assert.Contains(t, form, code)
		assert.Contains(t, form, "아무에게도 알려 주지 마세요. garam은 코드를 묻지 않습니다.")
		assert.Regexp(t, `\d{4}-\d\d-\d\d \d\d:\d\d\(한국 시각\)에 요청했습니다\. 10분 안에`, form)
		assert.Regexp(t, `Asked for at \d{4}-\d\d-\d\d \d\d:\d\d UTC\.`, form)
		assert.NotContains(t, form, "http", "the mail holds no link")
	}

	rec := f.verify(t, "ada@example.com", flow, strings.ReplaceAll(code, " ", ""), "Ada", nil)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	made := decodeBody[apigen.User](t, rec)
	assert.Equal(t, "Ada", made.Nickname)
	assert.Regexp(t, `^grn:root/iam/user/usr-[0-9a-f]{32}$`, made.Grn)
	assert.Equal(t, made.Grn, decodeBody[apigen.User](t, f.do(t, "GET", "/me", "", sessionCookie(rec.Result()))).Grn)
	g, err := grn.Parse(made.Grn)
	require.NoError(t, err)
	kept, ok := f.orgs.signInAddress(g)
	require.True(t, ok)
	assert.Equal(t, addressHash(t, "ada@example.com"), kept)
	require.Len(t, f.sender.sent, 1, "nobody is told of an account they made")

	rec = f.do(t, "POST", "/auth/password/login", loginBody(" ADA@example.com", registeredPassword))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, made.Grn, decodeBody[apigen.User](t, rec).Grn)

	rec = f.verify(t, "ada@example.com", flow, code, "", nil)
	assert.Equal(t, http.StatusUnauthorized, rec.Code, "a code is good once")
	assert.Equal(t, "code_rejected", reasonOf(t, rec))
}

// TestEmail_ReplacesAForgottenPassword: every other sign-in ends, the old
// password no longer signs in, and the address is told.
func TestEmail_ReplacesAForgottenPassword(t *testing.T) {
	const next = "another fine passphrase"
	f := newEmailFixture(t)
	before := sessionCookie(f.signUp(t, "ada@example.com", "Ada").Result())

	flow, code := f.code(t, "ada@example.com")
	rec := f.verify(t, "ada@example.com", flow, code, "", map[string]any{"password": next})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, http.StatusOK, f.do(t, "GET", "/me", "", sessionCookie(rec.Result())).Code)
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "GET", "/me", "", before).Code)
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "POST", "/auth/password/login", loginBody("ada@example.com", registeredPassword)).Code)
	assert.Equal(t, http.StatusOK, f.do(t, "POST", "/auth/password/login", loginBody("ada@example.com", next)).Code)

	told := f.sender.sent[len(f.sender.sent)-1]
	assert.Equal(t, "ada@example.com", told.To.Mailbox())
	assert.Equal(t, "[garam] 비밀번호가 바뀌었습니다 · Your password was changed", told.Subject)
	assert.Contains(t, told.Text, "(한국 시각)에 비밀번호가 바뀌고 다른 기기는 모두 로그아웃되었습니다.")
	assert.Contains(t, told.Text, "Forgot your password?")
	assert.NotContains(t, told.Text, "http")

	// A mail that cannot be sent undoes nothing.
	flow, code = f.code(t, "ada@example.com")
	f.sender.fail = errors.New("the service is gone")
	assert.Equal(t, http.StatusOK, f.verify(t, "ada@example.com", flow, code, "", nil).Code)
}

// TestRequestEmailCode_SaysNothingOfAnAccount: an address with an account
// and one without are answered, mailed and counted alike.
func TestRequestEmailCode_SaysNothingOfAnAccount(t *testing.T) {
	f := newEmailFixture(t)
	f.signUp(t, "ada@example.com", "Ada")
	reads := f.signIns.finds
	var answers []*httptest.ResponseRecorder
	for _, address := range []string{"ada@example.com", "eve@example.com"} {
		answers = append(answers, f.do(t, "POST", "/auth/email/code", `{"email":"`+address+`"}`))
	}
	assert.Equal(t, reads, f.signIns.finds, "whether there is an account is not looked up")
	assert.Equal(t, answers[0].Code, answers[1].Code)
	assert.Equal(t, answers[0].Header(), answers[1].Header())
	hidden := regexp.MustCompile(`\d{4} \d{4}|"[A-Za-z0-9_-]{43}"|"expiresAt":"[^"]+"`)
	assert.Equal(t, hidden.ReplaceAllString(answers[0].Body.String(), ""), hidden.ReplaceAllString(answers[1].Body.String(), ""))
	last := f.sender.sent[len(f.sender.sent)-2:]
	assert.Equal(t, last[0].Subject, last[1].Subject)
	assert.Equal(t, hidden.ReplaceAllString(last[0].Text, ""), hidden.ReplaceAllString(last[1].Text, ""))
}

// TestVerifyEmailCode_TellsWhoHoldsTheMailboxAlone: a right code learns
// that there is an account, or none, changes nothing by it and goes on
// the other way; a wrong one learns neither.
func TestVerifyEmailCode_TellsWhoHoldsTheMailboxAlone(t *testing.T) {
	f := newEmailFixture(t)
	before := sessionCookie(f.signUp(t, "ada@example.com", "Ada").Result())

	flow, code := f.code(t, "ada@example.com")
	rec := f.verify(t, "ada@example.com", flow, "00000000", "Eve", nil)
	require.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Equal(t, "code_rejected", reasonOf(t, rec))
	// More answers than there are tries: one that changes nothing costs
	// none.
	for range authn.MaxEmailCodeTries {
		rec = f.verify(t, "ada@example.com", flow, code, "Eve", nil)
		require.Equal(t, http.StatusConflict, rec.Code)
		assert.Equal(t, "account_exists", reasonOf(t, rec))
		assert.Nil(t, sessionCookie(rec.Result()))
	}
	assert.Equal(t, http.StatusOK, f.do(t, "GET", "/me", "", before).Code)
	assert.Equal(t, http.StatusOK, f.verify(t, "ada@example.com", flow, code, "", nil).Code)

	flow, code = f.code(t, "eve@example.com")
	assert.Equal(t, "code_rejected", reasonOf(t, f.verify(t, "eve@example.com", flow, "00000000", "", nil)))
	rec = f.verify(t, "eve@example.com", flow, code, "", nil)
	require.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, "account_absent", reasonOf(t, rec))
	assert.Equal(t, http.StatusCreated, f.verify(t, "eve@example.com", flow, code, "Eve", nil).Code)
}

// TestVerifyEmailCode_RefusesTheRequestBeforeTheCode: what the request
// says by itself is refused at the cost of no try.
func TestVerifyEmailCode_RefusesTheRequestBeforeTheCode(t *testing.T) {
	f := newEmailFixture(t)
	flow, code := f.code(t, "ada@example.com")
	for name, tc := range map[string]struct {
		changed map[string]any
		reason  string
	}{
		"a short password":             {map[string]any{"password": "short"}, ""},
		"a long one":                   {map[string]any{"password": strings.Repeat("a", 129)}, ""},
		"an empty name":                {map[string]any{"nickname": ""}, ""},
		"no address":                   {map[string]any{"email": "ada"}, ""},
		"an address beyond ASCII":      {map[string]any{"email": "ad\u0430@example.com"}, ""},
		"an age that is not said":      {map[string]any{"ageConfirmed": nil}, "age_unconfirmed"},
		"an age that is not confirmed": {map[string]any{"ageConfirmed": false}, "age_unconfirmed"},
	} {
		rec := f.verify(t, "ada@example.com", flow, code, "Ada", tc.changed)
		require.Equal(t, http.StatusBadRequest, rec.Code, name)
		if tc.reason != "" {
			assert.Equal(t, tc.reason, reasonOf(t, rec), name)
		}
	}
	assert.Zero(t, f.codes.rows[authn.EmailFlow(flow)].tries)
	assert.Equal(t, http.StatusCreated, f.verify(t, "ada@example.com", flow, code, "Ada", nil).Code)

	flow, code = f.code(t, "ada@example.com")
	assert.Equal(t, http.StatusOK, f.verify(t, "ada@example.com", flow, code, "", nil).Code,
		"the age is not asked of an account that is there")
}

// TestRequestEmailCode_Refusals: an address that is not one mail goes to,
// a full bound, an address nothing is sent to and a mail service that is
// gone each have their answer, and a code nobody was sent is no longer
// good.
func TestRequestEmailCode_Refusals(t *testing.T) {
	f := newEmailFixture(t)
	ask := func(address string) *httptest.ResponseRecorder {
		return f.do(t, "POST", "/auth/email/code", jsonOf(t, map[string]any{"email": address}))
	}
	for _, address := range []string{"", "ada", "victim@gma\u0130l.com", "\u212aim@gmail.com", "victim\uff20gmail.com", "victim@gm\u0430il.com"} {
		assert.Equal(t, http.StatusBadRequest, ask(address).Code, address)
	}
	assert.Empty(t, f.codes.rows)

	f.suppressed[addressHash(t, "gone@example.com")] = true
	rec := ask("Gone@example.com")
	require.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, "mail_suppressed", reasonOf(t, rec))
	assert.NotContains(t, rec.Body.String(), "invitation")

	f.sender.fail = errors.New("the service is gone")
	rec = ask("ada@example.com")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Equal(t, "mail_failed", reasonOf(t, rec))
	assert.Empty(t, f.sender.sent)
	require.Len(t, f.codes.rows, 2)
	for _, row := range f.codes.rows {
		assert.True(t, row.spent)
	}

	f.sender.fail, f.codes.full = nil, true
	assert.Equal(t, http.StatusTooManyRequests, ask("ada@example.com").Code)
	assert.Equal(t, []api.EmailCodeResult{api.EmailCodeSuppressed, api.EmailCodeUnsent, api.EmailCodeLimited}, f.results)
	f.codes.full = false
	f.code(t, "ada@example.com")
	assert.Equal(t, api.EmailCodeSent, f.results[len(f.results)-1])
}

// TestKnownBrowser_IsCountedApart: a browser that signed in goes on when
// strangers hold the username's bound, is known for no other account, and
// is known after signing out. One nobody signed in on is refused.
func TestKnownBrowser_IsCountedApart(t *testing.T) {
	f := newEmailFixture(t)
	signedIn := f.signUp(t, "ada@example.com", "Ada")
	f.signUp(t, "eve@example.com", "Eve")
	known := cookieNamed(signedIn, "garam_known")
	require.NotNil(t, known)
	assert.True(t, known.HttpOnly)
	assert.Equal(t, http.SameSiteLaxMode, known.SameSite)
	assert.Equal(t, int(authn.KnownBrowserTTL.Seconds()), known.MaxAge)

	out := f.do(t, "POST", "/auth/logout", "", sessionCookie(signedIn.Result()), known)
	require.Equal(t, http.StatusNoContent, out.Code)
	assert.Nil(t, cookieNamed(out, "garam_known"), "signing out leaves the browser known")

	for _, name := range []string{"ada@example.com", "eve@example.com"} {
		for i := range authn.MaxPasswordAttemptsPerName {
			id := name + string(rune('a'+i%26)) + strings.Repeat("x", i/26)
			f.attempts.live[id] = authn.NewSignInAttempt(id, authn.Client{Address: id}, name)
		}
	}
	login := func(address string, cookies ...*http.Cookie) int {
		return f.do(t, "POST", "/auth/password/login", loginBody(address, registeredPassword), cookies...).Code
	}
	assert.Equal(t, http.StatusTooManyRequests, login("ada@example.com"))
	assert.Equal(t, http.StatusOK, login("ada@example.com", known))
	assert.Equal(t, http.StatusTooManyRequests, login("eve@example.com", known))

	f.code(t, "ada@example.com", known)
	assert.True(t, f.codes.asked[len(f.codes.asked)-1].Known)
	f.code(t, "eve@example.com", known)
	assert.False(t, f.codes.asked[len(f.codes.asked)-1].Known)

	// Its own bound holds it: a cookie skips no check.
	for range authn.MaxPasswordAttemptsPerHolder {
		require.Equal(t, http.StatusUnauthorized,
			f.do(t, "POST", "/auth/password/login", loginBody("ada@example.com", "not the passphrase"), known).Code)
	}
	assert.Equal(t, http.StatusTooManyRequests, login("ada@example.com", known))
}

// TestRequestEmailCode_CountsTheAppByTheKnownItSends: past the bound of an
// address, a request is mailed where the known it sends, or else its cookie,
// is one of that address.
func TestRequestEmailCode_CountsTheAppByTheKnownItSends(t *testing.T) {
	f := newEmailFixture(t)
	ada := cookieNamed(f.signUp(t, "ada@example.com", "Ada"), "garam_known")
	eve := cookieNamed(f.signUp(t, "eve@example.com", "Eve"), "garam_known")
	require.NotNil(t, ada)
	require.NotNil(t, eve)
	f.codes.full = true
	ask := func(body map[string]any, cookies ...*http.Cookie) int {
		body["email"] = "ada@example.com"
		return f.do(t, "POST", "/auth/email/code", jsonOf(t, body), cookies...).Code
	}

	assert.Equal(t, http.StatusAccepted, ask(map[string]any{"known": ada.Value}))
	assert.Equal(t, http.StatusAccepted, ask(map[string]any{}, ada))
	assert.Equal(t, http.StatusTooManyRequests, ask(map[string]any{}))
	assert.Equal(t, http.StatusTooManyRequests, ask(map[string]any{"known": eve.Value}))
	assert.Equal(t, http.StatusTooManyRequests, ask(map[string]any{"known": "no token of anyone"}))
	assert.Equal(t, http.StatusTooManyRequests, ask(map[string]any{"known": eve.Value}, ada), "the body is read before the cookie")
}

// TestEmail_TakesJSONFromNoOtherSite: neither route takes a body a form
// can send or a request of another site's page.
func TestEmail_TakesJSONFromNoOtherSite(t *testing.T) {
	f := newEmailFixture(t)
	for _, path := range []string{"/auth/email/code", "/auth/email/verify"} {
		for name, sent := range map[string]struct {
			header map[string]string
			want   int
		}{
			"text":                {map[string]string{"Content-Type": "text/plain"}, http.StatusUnsupportedMediaType},
			"a form":              {map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, http.StatusUnsupportedMediaType},
			"another site's page": {map[string]string{"Content-Type": "application/json", "Origin": "https://evil.example"}, http.StatusForbidden},
			"the site's own":      {map[string]string{"Content-Type": "application/json", "Origin": "https://garam.example"}, http.StatusBadRequest},
		} {
			req := httptest.NewRequest(http.MethodPost, "https://garam.example"+versioned(path), strings.NewReader(`{}`))
			for key, value := range sent.header {
				req.Header.Set(key, value)
			}
			rec := httptest.NewRecorder()
			f.handler.ServeHTTP(rec, req)
			assert.Equal(t, sent.want, rec.Code, "%s %s", path, name)
		}
	}
	assert.Empty(t, f.codes.rows)
}

// TestEmail_LogsNoSecret drives every path at the debug level: no
// password, code, flow, address or cookie is in what is logged, and
// something is.
func TestEmail_LogsNoSecret(t *testing.T) {
	const next = "another fine passphrase"
	var logged bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(was) })

	f := newEmailFixture(t)
	secrets := []string{registeredPassword, next, "ada@example.com", "ada"}
	keep := func(rec *httptest.ResponseRecorder) {
		for _, c := range rec.Result().Cookies() {
			secrets = append(secrets, c.Value)
		}
	}
	flow, code := f.code(t, "ada@example.com")
	secrets = append(secrets, flow, code, strings.ReplaceAll(code, " ", ""))
	f.verify(t, "ada@example.com", flow, "00000000", "Ada", nil)
	f.verify(t, "ada@example.com", flow, code, "", nil)
	keep(f.verify(t, "ada@example.com", flow, code, "Ada", nil))
	keep(f.do(t, "POST", "/auth/password/login", loginBody("ada@example.com", registeredPassword)))
	f.do(t, "POST", "/auth/password/login", loginBody("ada@example.com", next))
	f.do(t, "POST", "/auth/email/code", `{"email":["ada@example.com"]}`)

	flow, code = f.code(t, "ada@example.com")
	secrets = append(secrets, flow, code, strings.ReplaceAll(code, " ", ""))
	f.sender.fail = errors.New("the service is gone")
	keep(f.verify(t, "ada@example.com", flow, code, "", map[string]any{"password": next}))
	f.do(t, "POST", "/auth/email/code", `{"email":"ada@example.com"}`)
	f.suppressed[addressHash(t, "ada@example.com")] = true
	f.do(t, "POST", "/auth/email/code", `{"email":"ada@example.com"}`)
	slog.Info("a code asked for", "request", f.codes.asked[0], "flow", f.codes.asked[0].Flow)

	require.Contains(t, logged.String(), "mail not sent")
	require.Contains(t, logged.String(), "a code asked for")
	for _, secret := range secrets {
		assert.NotContains(t, logged.String(), secret)
	}
}

// TestRequestEmailCode_CountsAnIPv6CustomerAsOne: the client a code is
// counted by is the /64 behind the listed proxies.
func TestRequestEmailCode_CountsAnIPv6CustomerAsOne(t *testing.T) {
	f := &emailFixture{fixture: newFixtureConfigured(t, api.Config{SessionTTL: time.Hour,
		Proxies: api.Proxies{Own: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}}}), sender: &fakeSender{}}
	f.codes = &fakeEmailCodeStore{f: f.fixture, rows: map[authn.EmailFlow]*fakeEmailCode{}}
	f.server.WithEmailSignUp(api.EmailSignUp{Codes: f.codes, Sender: f.sender, Suppressions: fakeSuppressions{},
		Asked: func(api.EmailCodeResult) {}})
	for _, from := range []string{"2001:db8:1:2::1", "2001:db8:1:2:ffff::9"} {
		req := httptest.NewRequest(http.MethodPost, versioned("/auth/email/code"), strings.NewReader(`{"email":"ada@example.com"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", from)
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	}
	assert.Equal(t, authn.Client{Address: "2001:db8:1:2::/64", Network: "2001:db8:1::/48"}, f.codes.asked[0].Client)
	assert.Equal(t, f.codes.asked[0].Client, f.codes.asked[1].Client)
}
