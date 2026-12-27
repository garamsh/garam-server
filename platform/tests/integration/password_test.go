package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The password these tests register with. It is a fixture of this file
// and no account outside it is created with one.
const integrationPassword = "correct-horse-battery-staple"

// TestPasswordCredentialStore_RoundTrip exercises the migration, the
// generated queries and the foreign key together: what the store
// writes is what it reads back, and replacing a verifier — the
// parameter upgrade's write — leaves one row rather than two.
func TestPasswordCredentialStore_RoundTrip(t *testing.T) {
	p := pool(t)
	truncate(t, p)
	ctx := context.Background()

	users := userpg.New(p)
	alice := grn.New(grn.RootOwner, user.ServiceType, "local-alice")
	require.NoError(t, users.Create(ctx, user.New(alice, "alice")))

	credentials := authnpg.NewPasswordCredentialStore(p)
	_, err := credentials.Get(ctx, alice)
	require.ErrorIs(t, err, authn.ErrPasswordCredentialNotFound, "absent before it is written")

	first, err := authn.NewVerifier(integrationPassword)
	require.NoError(t, err)
	require.NoError(t, credentials.Create(ctx, alice, first))

	held, err := credentials.Get(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, first, held)
	assert.NoError(t, held.Match(integrationPassword))

	second, err := authn.NewVerifier(integrationPassword)
	require.NoError(t, err)
	require.NoError(t, credentials.Replace(ctx, alice, first, second))
	held, err = credentials.Get(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, second, held)
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM password_credentials"),
		"replacing writes over the row rather than beside it")

	// The credential belongs to the user: deleting the user takes it.
	require.NoError(t, users.Delete(ctx, alice))
	assert.Equal(t, 0, countRows(t, p, "SELECT count(*) FROM password_credentials"))
}

// TestPasswordCredentialStore_ClassifiesWhatTheSchemaRefuses covers the
// two refusals the table carries (000016): one credential per user, and
// a credential only for a user that exists. Each reaches the caller as
// its own kind rather than as the chain's default, which is what the
// store reading its driver errors through pgxerr buys.
//
// The write that lands is the control: the same call, with the same
// verifier, succeeds for a user holding no credential — so what the two
// refusals name is the constraint rather than a store refusing
// everything.
func TestPasswordCredentialStore_ClassifiesWhatTheSchemaRefuses(t *testing.T) {
	p := pool(t)
	truncate(t, p)
	ctx := context.Background()

	users := userpg.New(p)
	alice := grn.New(grn.RootOwner, user.ServiceType, "local-alice")
	require.NoError(t, users.Create(ctx, user.New(alice, "alice")))

	verifier, err := authn.NewVerifier(integrationPassword)
	require.NoError(t, err)
	credentials := authnpg.NewPasswordCredentialStore(p)
	require.NoError(t, credentials.Create(ctx, alice, verifier), "a first credential for a real user lands")

	// 23505 on password_credentials' primary key: the user holds one.
	err = credentials.Create(ctx, alice, verifier)
	require.Error(t, err)
	assert.True(t, errorx.IsKind(err, errorx.KindAlreadyExists),
		"a second credential for one user is a conflict, not an outage")

	// 23503 on its reference to users: there is nobody to hold it.
	ghost := grn.New(grn.RootOwner, user.ServiceType, "local-ghost")
	err = credentials.Create(ctx, ghost, verifier)
	require.Error(t, err)
	assert.True(t, errorx.IsKind(err, errorx.KindNotFound),
		"a credential for a user that does not exist names the missing row")
}

// fillAttempts writes n live verifications of others, each of its own
// client and holder, in one statement.
func fillAttempts(t *testing.T, p *pgxpool.Pool, n int, lasts string) {
	t.Helper()
	execSQL(t, p, `INSERT INTO password_attempts (attempt_id, client, holder, name, expires_at)
		SELECT 'filled-' || i, 'client-' || i, 'holder-' || i, 'name-' || i, now() + $2::interval FROM generate_series(1, $1::int) i`, n, lasts)
}

// TestPasswordAttemptStore_BoundsWhatIsLive drives the statements that
// hold the bounds of ADR-0415, against the database that holds
// them. Releasing a slot and recording once more is the control: a
// refusal tracks the attempts still live and not the calls made.
func TestPasswordAttemptStore_BoundsWhatIsLive(t *testing.T) {
	p := pool(t)
	ctx := context.Background()
	attempts := authnpg.NewPasswordAttemptStore(p)
	rows := func() int { return countRows(t, p, "SELECT count(*) FROM password_attempts") }
	for _, tc := range []struct {
		name  string
		bound int
		// at is the i-th attempt under the bound, and beside are those the
		// bound does not hold.
		at     func(i int) authn.PasswordAttempt
		beside []authn.PasswordAttempt
	}{
		{"one username from one client", authn.MaxPasswordAttemptsPerHolder,
			func(i int) authn.PasswordAttempt {
				return authn.NewSignInAttempt(fmt.Sprint(i), near, "alice")
			},
			[]authn.PasswordAttempt{authn.NewSignInAttempt("beside", far, "alice")}},
		{"one sign-in's changes", authn.MaxPasswordAttemptsPerHolder,
			func(i int) authn.PasswordAttempt { return authn.NewChangeAttempt(fmt.Sprint(i), "sign-in", "alice") },
			[]authn.PasswordAttempt{authn.NewChangeAttempt("beside", "another", "alice")}},
		{"one account's changes", authn.MaxPasswordAttemptsPerAccount,
			func(i int) authn.PasswordAttempt {
				return authn.NewChangeAttempt(fmt.Sprint(i), fmt.Sprint("sign-in-", i), "alice")
			},
			[]authn.PasswordAttempt{
				authn.NewChangeAttempt("beside", "sign-in-0", "bob"),
				authn.NewSignInAttempt("beside-too", near, "alice"),
			}},
		{"one IPv6 network", authn.MaxPasswordAttemptsPerNetwork,
			func(i int) authn.PasswordAttempt {
				return authn.NewSignInAttempt(fmt.Sprint(i),
					authn.Client{Address: fmt.Sprint("network-client-", i), Network: "2001:db8:1::/48"}, fmt.Sprint("user-", i))
			},
			[]authn.PasswordAttempt{
				authn.NewSignInAttempt("beside", authn.Client{Address: "network-client-0", Network: "2001:db8:2::/48"}, "user-0"),
				authn.NewSignInAttempt("beside-too", near, "user-0"),
			}},
		// One network's many clients leave the username to everybody else.
		{"one username from one IPv6 network", authn.MaxPasswordAttemptsPerNameAndNetwork,
			func(i int) authn.PasswordAttempt {
				return authn.NewSignInAttempt(fmt.Sprint(i),
					authn.Client{Address: fmt.Sprint("network-client-", i), Network: "2001:db8:1::/48"}, "alice")
			},
			[]authn.PasswordAttempt{
				authn.NewSignInAttempt("beside", authn.Client{Address: "elsewhere", Network: "2001:db8:2::/48"}, "alice"),
				authn.NewSignInAttempt("beside-too", near, "alice"),
				authn.NewSignInAttempt("beside-it", authn.Client{Address: "network-client-0", Network: "2001:db8:1::/48"}, "bob"),
			}},
		{"one client", authn.MaxPasswordAttemptsPerClient,
			func(i int) authn.PasswordAttempt {
				return authn.NewSignInAttempt(fmt.Sprint(i), near, fmt.Sprint("user-", i))
			},
			[]authn.PasswordAttempt{authn.NewSignInAttempt("beside", far, "user-0")}},
		{"one username from everywhere", authn.MaxPasswordAttemptsPerName,
			func(i int) authn.PasswordAttempt {
				return authn.NewSignInAttempt(fmt.Sprint(i), authn.Client{Address: fmt.Sprint("client-", i)}, "alice")
			},
			[]authn.PasswordAttempt{
				authn.NewSignInAttempt("beside", authn.Client{Address: "client-0"}, "bob"),
				authn.NewChangeAttempt("beside-too", "alices-sign-in", "alice"),
			}},
		{"the deployment", authn.MaxLivePasswordAttempts,
			func(i int) authn.PasswordAttempt {
				return authn.NewSignInAttempt(fmt.Sprint(i), authn.Client{Address: fmt.Sprint("another-", i)}, fmt.Sprint("user-", i))
			},
			[]authn.PasswordAttempt{authn.NewChangeAttempt("beside", "sign-in", "alice")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			truncate(t, p)
			first := 0
			if tc.bound == authn.MaxLivePasswordAttempts {
				first = tc.bound - 3
				fillAttempts(t, p, first, "1 hour")
			}
			for i := first; i < tc.bound; i++ {
				require.NoError(t, attempts.Record(ctx, tc.at(i)))
			}
			err := attempts.Record(ctx, tc.at(tc.bound))
			assert.ErrorIs(t, err, authn.ErrPasswordAttemptRateLimited)
			assert.True(t, errorx.IsKind(err, errorx.KindResourceExhausted))
			assert.Equal(t, tc.bound, rows(), "the refused attempt wrote nothing")
			for _, beside := range tc.beside {
				require.NoError(t, attempts.Record(ctx, beside))
			}
			require.NoError(t, attempts.Release(ctx, tc.at(tc.bound-1).ID))
			assert.NoError(t, attempts.Record(ctx, tc.at(tc.bound+1)))
		})
	}
}

// near and far are two clients of different networks.
var near, far = authn.Client{Address: "203.0.113.7"}, authn.Client{Address: "198.51.100.4"}

// TestAttemptStores_WaitForOthersOnlySoLong holds the lock the attempts
// are recorded under for longer than one waits for it, and has a caller
// past a bound answered meanwhile.
func TestAttemptStores_WaitForOthersOnlySoLong(t *testing.T) {
	p := pool(t)
	truncate(t, p)
	ctx := context.Background()
	passwords, signUps := authnpg.NewPasswordAttemptStore(p), authnpg.NewSignUpAttemptStore(p)
	for i := range authn.MaxPasswordAttemptsPerHolder {
		require.NoError(t, passwords.Record(ctx, authn.NewSignInAttempt(fmt.Sprint(i), near, "alice")))
	}
	tx, err := p.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('attempts/' || k, 0)) FROM unnest('{password,sign-up}'::text[]) k`)
	require.NoError(t, err)

	assert.ErrorIs(t, passwords.Record(ctx, authn.NewSignInAttempt("refused", near, "alice")), authn.ErrPasswordAttemptRateLimited)
	busy := make(chan error, 2)
	go func() { busy <- passwords.Record(ctx, authn.NewSignInAttempt("waits", far, "alice")) }()
	go func() { busy <- signUps.Record(ctx, "waits", far) }()
	for range cap(busy) {
		err := <-busy
		assert.ErrorIs(t, err, authn.ErrAttemptsBusy)
		assert.True(t, errorx.IsKind(err, errorx.KindUnavailable))
	}
	// The control: a change of a password waits for no sign-in.
	assert.NoError(t, passwords.Record(ctx, authn.NewChangeAttempt("change", "sign-in", "alice")))

	require.NoError(t, tx.Rollback(ctx))
	assert.NoError(t, passwords.Record(ctx, authn.NewSignInAttempt("again", far, "alice")))
}

// TestAttemptStores_ThoseAtOncePassNoBoundTogether records three times
// what a bound has room for, all at the same time.
func TestAttemptStores_ThoseAtOncePassNoBoundTogether(t *testing.T) {
	p := pool(t)
	truncate(t, p)
	ctx := context.Background()
	passwords, signUps := authnpg.NewPasswordAttemptStore(p), authnpg.NewSignUpAttemptStore(p)
	for name, tc := range map[string]struct {
		bound  int
		record func(i int) error
	}{
		"sign-ins": {authn.MaxPasswordAttemptsPerHolder, func(i int) error {
			return passwords.Record(ctx, authn.NewSignInAttempt(fmt.Sprint(i), near, "alice"))
		}},
		"sign-ups": {authn.MaxSignUpsPerClient, func(i int) error { return signUps.Record(ctx, fmt.Sprint(i), near) }},
	} {
		t.Run(name, func(t *testing.T) {
			begin, answers := make(chan struct{}), make(chan error, 3*tc.bound)
			for i := range 3 * tc.bound {
				go func() { <-begin; answers <- tc.record(i) }()
			}
			close(begin)
			taken := 0
			for range 3 * tc.bound {
				if err := <-answers; err == nil {
					taken++
				} else {
					assert.True(t, errorx.IsKind(err, errorx.KindResourceExhausted), "%v", err)
				}
			}
			assert.Equal(t, tc.bound, taken)
		})
	}
}

// TestPasswordAttemptStore_PrunesWhatLapsed holds the property that
// keeps the table from wedging: an attempt past its lifetime frees its
// slot without anybody releasing it, and the next record deletes it.
func TestPasswordAttemptStore_PrunesWhatLapsed(t *testing.T) {
	p := pool(t)
	truncate(t, p)
	ctx := context.Background()

	attempts := authnpg.NewPasswordAttemptStore(p)
	fillAttempts(t, p, authn.MaxLivePasswordAttempts, "-1 second")
	// Every row is already past its lifetime, so none of them is live
	// and the next record both sweeps them and is accepted.
	require.NoError(t, attempts.Record(ctx, authn.NewChangeAttempt("after-the-sweep", "sign-in", "alice")))
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM password_attempts"),
		"the sweep left only the attempt that is live")
}

// TestAttemptStores_LeaveALapsedRowSomebodyHolds has another transaction
// hold a lapsed row: the next attempt is recorded and waits for nobody.
func TestAttemptStores_LeaveALapsedRowSomebodyHolds(t *testing.T) {
	p := pool(t)
	truncate(t, p)
	ctx := context.Background()
	fillAttempts(t, p, 2, "-1 second")
	execSQL(t, p, `INSERT INTO sign_up_attempts (attempt_id, client, network, expires_at)
		SELECT 'filled-' || i, 'client', '', now() - interval '1 second' FROM generate_series(1, 2) i`)
	tx, err := p.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	for _, table := range []string{"password_attempts", "sign_up_attempts"} {
		_, err = tx.Exec(ctx, `SELECT 1 FROM `+table+` WHERE attempt_id = 'filled-1' FOR UPDATE`)
		require.NoError(t, err)
	}

	require.NoError(t, authnpg.NewPasswordAttemptStore(p).Record(ctx, authn.NewSignInAttempt("new", near, "alice")))
	require.NoError(t, authnpg.NewSignUpAttemptStore(p).Record(ctx, "new", near))
	for _, table := range []string{"password_attempts", "sign_up_attempts"} {
		assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM `+table), "the row held and the new one")
	}
}

// TestRegisterPassword_ADuplicateCarriesNoneOfPostgresText is the
// disclosure regression against the real driver: registering one
// username twice reaches users.Create with the row present, and what
// Postgres says about its own primary key must not reach a caller who
// holds no credential at all — this route is unauthenticated.
//
// The first registration is the control: same route, same body shape,
// 201, so the refusal is the second row rather than the route. What
// the assertions turn on is what the body does not carry; a 409 with
// the right kind and a valid body is what the defect already produced.
func TestRegisterPassword_ADuplicateCarriesNoneOfPostgresText(t *testing.T) {
	p := pool(t)
	truncate(t, p)
	ctx := context.Background()

	users := userpg.New(p)
	orgs := orgpg.New(p)
	owner := grn.New(grn.RootOwner, user.ServiceType, "owner")
	require.NoError(t, users.Create(ctx, user.New(owner, "Owner")))
	acme := grn.Org("acme")
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(acme, "acme")))
	// Two live invitations, because one is spent by the registration
	// that lands and the second call has to reach the user row.
	tokens := make([]string, 2)
	for i := range tokens {
		token, err := org.NewInvitationToken()
		require.NoError(t, err)
		require.NoError(t, orgs.CreateInvitation(ctx,
			org.NewInvitation(token, acme, org.RoleMember, owner, time.Now().UTC().Add(time.Hour))))
		tokens[i] = token
	}

	srv := api.NewServer(users, orgs, nil, nil, nil,
		authnpg.NewSessionStore(p), nil,
		authnpg.NewPasswordCredentialStore(p),
		authnpg.NewPasswordAttemptStore(p),
		nil, nil, nil, api.Config{SessionTTL: time.Hour}).
		WithSignIns(authnpg.NewSignInStore(p))
	handler := apigen.Handler(srv)
	register := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/auth/password/register", strings.NewReader(
			fmt.Sprintf(`{"invitationToken":%q,"username":"alice","password":%q,"ageConfirmed":true}`, token, integrationPassword)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	require.Equal(t, http.StatusCreated, register(tokens[0]).Code, "the control: the first registration lands")

	rec := register(tokens[1])
	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	// The control for the search: the refusal carries a detail, so
	// what is absent below is the schema and not the whole body.
	require.Contains(t, rec.Body.String(), `"detail"`)
	for _, leaked := range []string{"users_pkey", "SQLSTATE", "23505", "duplicate key", "constraint"} {
		assert.NotContains(t, rec.Body.String(), leaked,
			"the response names something only Postgres and the schema know")
	}
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM users WHERE nickname = $1",
		"alice"), "the refused registration wrote no second row")
}

// TestPasswordSignIn_RoundTripAgainstPostgres walks the whole route
// against the real database: an invitation becomes an account, a
// credential, a membership and a session, and the password signs in
// again afterwards. A wrong password and an unknown username are
// refused identically here as they are in the handler's own tests —
// asserted again because this is the path with the real store behind
// it (ADR-0041).
func TestPasswordSignIn_RoundTripAgainstPostgres(t *testing.T) {
	p := pool(t)
	truncate(t, p)
	ctx := context.Background()

	users := userpg.New(p)
	orgs := orgpg.New(p)
	owner := grn.New(grn.RootOwner, user.ServiceType, "owner")
	require.NoError(t, users.Create(ctx, user.New(owner, "Owner")))
	acme := grn.Org("acme")
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(acme, "acme")))
	token, err := org.NewInvitationToken()
	require.NoError(t, err)
	require.NoError(t, orgs.CreateInvitation(ctx,
		org.NewInvitation(token, acme, org.RoleMember, owner, time.Now().UTC().Add(time.Hour))))

	srv := api.NewServer(users, orgs, nil, nil, nil,
		authnpg.NewSessionStore(p), nil,
		authnpg.NewPasswordCredentialStore(p),
		authnpg.NewPasswordAttemptStore(p),
		nil, nil, nil, api.Config{SessionTTL: time.Hour}).
		WithSignIns(authnpg.NewSignInStore(p))
	handler := apigen.Handler(srv)

	post := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	rec := post("/v1/auth/password/register",
		fmt.Sprintf(`{"invitationToken":%q,"username":"alice","password":%q,"ageConfirmed":true}`, token, integrationPassword))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM password_credentials"))
	assert.Equal(t, 1, countRows(t, p,
		"SELECT count(*) FROM org_members WHERE user_grn = $1", accountOf(t, p, "alice")))
	assert.Equal(t, 1, countRows(t, p,
		"SELECT count(*) FROM invitations WHERE token_hash = encode(sha256(convert_to($1, 'UTF8')), 'hex') AND accepted_at IS NOT NULL", token))

	accepted := post("/v1/auth/password/login", fmt.Sprintf(`{"username":"alice","password":%q}`, integrationPassword))
	require.Equal(t, http.StatusOK, accepted.Code, accepted.Body.String())
	assert.Equal(t, 0, countRows(t, p, "SELECT count(*) FROM password_attempts"),
		"a verification that succeeded holds no slot")

	// The two refusals, against the real store: one status, one body.
	wrongPassword := post("/v1/auth/password/login", `{"username":"alice","password":"wrong-password-entirely"}`)
	unknownUser := post("/v1/auth/password/login", `{"username":"mallory","password":"wrong-password-entirely"}`)
	assert.Equal(t, http.StatusUnauthorized, wrongPassword.Code)
	assert.Equal(t, unknownUser.Code, wrongPassword.Code)
	assert.Equal(t, unknownUser.Body.String(), wrongPassword.Body.String())
	// The control for the search below: the refusal carries a detail,
	// so what is absent is the password and not the whole body.
	require.Contains(t, wrongPassword.Body.String(), `"detail"`)
	assert.NotContains(t, wrongPassword.Body.String(), "wrong-password-entirely")
	assert.Equal(t, 2, countRows(t, p, "SELECT count(*) FROM password_attempts"),
		"and each failure keeps its slot")
}

// TestPasswordRegistration_WithoutAnInvitationAgainstPostgres holds
// the open registration of ADR-0353 against the real stores: it writes
// the user and the credential and no membership, it keeps a slot in the
// sign-ups' own table and none in password_attempts, and the statement
// refuses an address past MaxSignUpsPerClient while another address
// still signs up.
func TestPasswordRegistration_WithoutAnInvitationAgainstPostgres(t *testing.T) {
	p := pool(t)
	truncate(t, p)

	srv := api.NewServer(userpg.New(p), orgpg.New(p), nil, nil, nil,
		authnpg.NewSessionStore(p), nil,
		authnpg.NewPasswordCredentialStore(p),
		authnpg.NewPasswordAttemptStore(p),
		nil, nil, nil, api.Config{SessionTTL: time.Hour}).
		WithSignIns(authnpg.NewSignInStore(p)).
		WithSignUps(authnpg.NewSignUpAttemptStore(p))
	handler := apigen.Handler(srv)
	signUp := func(username, remote string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/auth/password/register", strings.NewReader(
			fmt.Sprintf(`{"username":%q,"password":%q,"ageConfirmed":true}`, username, integrationPassword)))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = remote
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	rec := signUp("alice", "203.0.113.7:4000")
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, 1, countRows(t, p,
		"SELECT count(*) FROM users WHERE nickname = $1", "alice"))
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM password_credentials"))
	assert.Equal(t, 0, countRows(t, p, "SELECT count(*) FROM org_members"),
		"no invitation, no membership")
	assert.Equal(t, 1, countRows(t, p,
		"SELECT count(*) FROM sign_up_attempts WHERE client = $1", "203.0.113.7"),
		"the sign-up keeps its slot, under its address")
	assert.Equal(t, 0, countRows(t, p, "SELECT count(*) FROM password_attempts"),
		"and takes none of the password sign-ins'")

	for i := 1; i < authn.MaxSignUpsPerClient; i++ {
		require.Equal(t, http.StatusCreated, signUp(fmt.Sprintf("user-%d", i), "203.0.113.7:4000").Code)
	}
	assert.Equal(t, http.StatusTooManyRequests, signUp("one-too-many", "203.0.113.7:4000").Code,
		"the statement refuses the address past its bound")
	assert.Equal(t, 0, countRows(t, p,
		"SELECT count(*) FROM users WHERE nickname = $1", "one-too-many"))
	// The control: another address signs up in the same window.
	assert.Equal(t, http.StatusCreated, signUp("elsewhere", "198.51.100.4:4000").Code)
}
