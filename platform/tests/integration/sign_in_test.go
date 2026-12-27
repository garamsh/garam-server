package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// accountOf is the GRN of the one user nickname names.
func accountOf(t *testing.T, p *pgxpool.Pool, nickname string) string {
	t.Helper()
	var g string
	require.NoError(t, p.QueryRow(context.Background(), `SELECT grn FROM users WHERE nickname = $1`, nickname).Scan(&g))
	return g
}

// accountToMake is a new account signIn is to lead to.
func accountToMake(t *testing.T, signIn authn.SignIn) authn.Account {
	t.Helper()
	g, err := user.NewGRN()
	require.NoError(t, err)
	return authn.Account{User: user.New(g, "Ada"), SignIn: signIn}
}

func googleSignIn(t *testing.T, subject string) authn.SignIn {
	t.Helper()
	signIn, err := authn.ProviderSignIn("google", subject)
	require.NoError(t, err)
	return signIn
}

// TestSignInStore_WritesAnAccountWholeOrNotAtAll: the user, the way to
// sign in, the password and the address are one transaction, and all go
// with the user, after which the same way leads to another account.
func TestSignInStore_WritesAnAccountWholeOrNotAtAll(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := authnpg.NewSignInStore(p)
	signIn := googleSignIn(t, "117421510527410544321")
	_, err := s.Find(ctx, signIn)
	require.ErrorIs(t, err, authn.ErrSignInNotFound)

	a := accountToMake(t, signIn)
	a.Verifier, err = authn.NewVerifier("correct horse battery")
	require.NoError(t, err)
	a.Address = &authn.VerifiedAddress{Hash: addressHash(t, "ada@example.com")}
	require.NoError(t, s.CreateAccount(ctx, a))
	found, err := s.Find(ctx, signIn)
	require.NoError(t, err)
	assert.Equal(t, a.User.GRN, found)
	for _, table := range []string{"password_credentials", "user_sign_ins"} {
		assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM `+table+` WHERE user_grn = $1`, found.String()), table)
	}

	second := accountToMake(t, signIn)
	second.Verifier = a.Verifier
	assert.ErrorIs(t, s.CreateAccount(ctx, second), authn.ErrSignInTaken)
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM users WHERE grn = $1`, second.User.GRN.String()))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM password_credentials`))

	require.NoError(t, userpg.New(p).Delete(ctx, found))
	for _, table := range []string{"password_credentials", "user_sign_ins"} {
		assert.Zero(t, countRows(t, p, `SELECT count(*) FROM `+table), table)
	}
	_, err = s.Find(ctx, signIn)
	require.ErrorIs(t, err, authn.ErrSignInNotFound)
	require.NoError(t, s.CreateAccount(ctx, second))
	found, err = s.Find(ctx, signIn)
	require.NoError(t, err)
	assert.Equal(t, second.User.GRN, found)
}

// TestSignInStore_TakesInAnAccountFromBefore: a user whose identifier is
// the way's former one is what it leads to, once, and one who signs in
// another way already is not.
func TestSignInStore_TakesInAnAccountFromBefore(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := authnpg.NewSignInStore(p)
	username, err := authn.UsernameSignIn("ada")
	require.NoError(t, err)
	apple, err := authn.ProviderSignIn("apple", authn.AppleSubject("001234.abc.0042"))
	require.NoError(t, err)
	for _, signIn := range []authn.SignIn{username, googleSignIn(t, "117421510527410544321"), apple} {
		require.NoError(t, userpg.New(p).Create(ctx, user.New(signIn.Former, "Ada")))
		assert.ErrorIs(t, s.CreateAccount(ctx, accountToMake(t, signIn)), authn.ErrSignInTaken)

		var together sync.WaitGroup
		for range 4 {
			together.Go(func() {
				found, err := s.Find(ctx, signIn)
				assert.NoError(t, err)
				assert.Equal(t, signIn.Former, found)
			})
		}
		together.Wait()
		assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM user_sign_ins WHERE user_grn = $1`, signIn.Former.String()))
	}

	held := googleSignIn(t, "42")
	require.NoError(t, userpg.New(p).Create(ctx, user.New(held.Former, "Grace")))
	execSQL(t, p, `INSERT INTO user_sign_ins (kind, value_hash, user_grn, created_at) VALUES ('email', $1, $2, now())`,
		make([]byte, 32), held.Former.String())
	_, err = s.Find(ctx, held)
	assert.ErrorIs(t, err, authn.ErrSignInNotFound)
}

// googleStub asserts the subject the code names.
type googleStub struct{ stubProvider }

func (googleStub) Name() string { return "google" }

func (googleStub) Exchange(_ context.Context, code, _ string) (*authn.Identity, error) {
	return &authn.Identity{Subject: code, VerifiedEmail: "ada@example.com", EmailVouched: true}, nil
}

// TestOauthCallback_AgainstPostgres: a first sign-in without the age
// confirmed holds it and writes nothing else; of several at once with it, one account is
// made and all sign in to it; and once its user is deleted the same
// person gets another identifier.
func TestOauthCallback_AgainstPostgres(t *testing.T) {
	const subject = "117421510527410544321"
	p := pool(t)
	handler := apigen.Handler(api.NewServer(userpg.New(p), orgpg.New(p), nil, nil, nil,
		authnpg.NewSessionStore(p), authnpg.NewOAuthStateStore(p), authnpg.NewPasswordCredentialStore(p),
		authnpg.NewPasswordAttemptStore(p), []authn.Provider{googleStub{}}, nil, nil, api.Config{SessionTTL: time.Hour}).
		WithSignIns(authnpg.NewSignInStore(p)).
		WithHeldSignIns(authnpg.NewHeldSignInStore(p)))
	callback := func(form string) *http.Request {
		login := httptest.NewRequest(http.MethodPost, "/v1/auth/login/google", strings.NewReader(form))
		login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, login)
		require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
		to, err := url.Parse(rec.Header().Get("Location"))
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/v1/auth/callback/google?code=%s&state=%s", subject, to.Query().Get("state")), nil)
		for _, c := range rec.Result().Cookies() {
			req.AddCookie(c)
		}
		return req
	}
	answer := func(req *http.Request) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	rec := answer(callback("next=%2Fconsole%2Finvitations%2Ftok-1"))
	require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
	assert.Equal(t, "/register/finish", rec.Header().Get("Location"))
	for _, table := range []string{"users", "user_sign_ins", "sessions", "oauth_states"} {
		assert.Zero(t, countRows(t, p, `SELECT count(*) FROM `+table), table)
	}

	const together = 6
	requests := make([]*http.Request, together)
	for i := range requests {
		requests[i] = callback("ageConfirmed=true")
	}
	var all sync.WaitGroup
	for _, req := range requests {
		all.Go(func() {
			rec := answer(req)
			assert.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
			assert.Equal(t, "/console", rec.Header().Get("Location"))
		})
	}
	all.Wait()
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM users`))
	assert.Equal(t, together, countRows(t, p, `SELECT count(*) FROM sessions s JOIN user_sign_ins w USING (user_grn)`))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM user_sign_ins WHERE address_hash IS NOT NULL`))
	first := accountOf(t, p, "User")
	assert.NotContains(t, first, subject)

	g, err := grn.Parse(first)
	require.NoError(t, err)
	require.NoError(t, userpg.New(p).Delete(context.Background(), g))
	require.Equal(t, http.StatusFound, answer(callback("ageConfirmed=true")).Code)
	assert.NotEqual(t, first, accountOf(t, p, "User"))
}

// TestMigration000218_KeepsWhoSignsInHow: an account keeps its identifier
// and gets its way to sign in, found by the store as by the way itself;
// an identifier of another shape stops the way up, and an account made
// since stops the way down.
func TestMigration000218_KeepsWhoSignsInHow(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000218")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(217))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)

	apple := authn.AppleSubject("001234.abc.0042")
	add := func(id, nickname string) {
		execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, $2, now(), now())`, grn.New(grn.RootOwner, user.ServiceType, id).String(), nickname)
	}
	add("local-ada", "local-ada")
	add("117421510527410544321", "117421510527410544321")
	add("42", "Grace")
	add(apple, apple)

	for _, unknown := range []string{"ada", "usr-0123456789abcdef0123456789abcdef", "apple-short", "local-"} {
		add(unknown, "x")
		require.ErrorContains(t, m.Migrate(218), "nothing was changed", unknown)
		require.NoError(t, m.Force(217))
		assert.Zero(t, countRows(t, p, `SELECT count(*) FROM pg_tables WHERE tablename = 'user_sign_ins' AND schemaname = 'migrate_000218'`))
		execSQL(t, p, `DELETE FROM users WHERE grn = $1`, grn.New(grn.RootOwner, user.ServiceType, unknown).String())
	}

	require.NoError(t, m.Migrate(218))
	username, err := authn.UsernameSignIn("ada")
	require.NoError(t, err)
	appleSignIn, err := authn.ProviderSignIn("apple", apple)
	require.NoError(t, err)
	ways := []authn.SignIn{username, googleSignIn(t, "117421510527410544321"), googleSignIn(t, "42"), appleSignIn}
	check := func() {
		assert.Equal(t, len(ways), countRows(t, p, `SELECT count(*) FROM user_sign_ins`))
		for _, w := range ways {
			assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM user_sign_ins WHERE kind = $1 AND value_hash = $2 AND user_grn = $3`,
				string(w.Kind), w.Hash[:], w.Former.String()), w.Former.String())
		}
	}
	check()
	for id, want := range map[string]string{"local-ada": "local-ada", "117421510527410544321": "User", "42": "Grace", apple: "User"} {
		assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM users WHERE grn = $1 AND nickname = $2`, grn.New(grn.RootOwner, user.ServiceType, id).String(), want), id)
	}

	require.NoError(t, m.Migrate(217))
	require.NoError(t, m.Migrate(218), "and up again")
	check()

	since := accountToMake(t, googleSignIn(t, "7"))
	execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, 'Ada', now(), now())`, since.User.GRN.String())
	execSQL(t, p, `INSERT INTO user_sign_ins (kind, value_hash, user_grn, created_at) VALUES ('google', $1, $2, now())`, since.SignIn.Hash[:], since.User.GRN.String())
	require.ErrorContains(t, m.Migrate(217), "000218 cannot be undone")
	assert.Equal(t, len(ways)+1, countRows(t, p, `SELECT count(*) FROM user_sign_ins`))
}
