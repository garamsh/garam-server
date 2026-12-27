package integration_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/mail"
	mailpg "github.com/garamsh/garam-server/platform/internal/mail/postgres"
	"github.com/garamsh/garam/lib/grn"
)

func mailbox(t *testing.T, s string) mail.Address {
	t.Helper()
	a, err := mail.ParseAddress(s)
	require.NoError(t, err)
	return a
}

func codeFor(t *testing.T, address string, client authn.Client, known bool) authn.EmailCodeRequest {
	t.Helper()
	r, err := authn.NewEmailCodeRequest(mailbox(t, address), client, known)
	require.NoError(t, err)
	return r
}

// emailAccount makes the account of address through a code of its own,
// with a session, and answers its user.
func emailAccount(t *testing.T, p *pgxpool.Pool, address, session string) grn.GRN {
	t.Helper()
	ctx := context.Background()
	codes := authnpg.NewEmailCodeStore(p)
	asked := codeFor(t, address, far, false)
	require.NoError(t, codes.Issue(ctx, asked))
	a := accountToMake(t, authn.EmailSignIn(asked.Address))
	verifier, err := authn.NewVerifier(integrationPassword)
	require.NoError(t, err)
	hash := mail.HashOf(asked.Address)
	a.Verifier, a.Address = verifier, &authn.VerifiedAddress{Hash: hash}
	require.NoError(t, codes.SignUp(ctx, asked.Flow, asked.Address, a, authn.OpenBrowser(session, authn.NewSession(a.User.GRN, time.Hour))))
	return a.User.GRN
}

// TestEmailCodeStore_BoundsWhatIsAskedFor fills each bound of garam
// ADR-0421 decision 10 with rows, asks once more, and asks beside it what
// the bound does not hold. A row past the hour frees the hour's, and one
// past the day the day's.
func TestEmailCodeStore_BoundsWhatIsAskedFor(t *testing.T) {
	p := pool(t)
	ctx := context.Background()
	codes := authnpg.NewEmailCodeStore(p)
	v6 := func(client int) authn.Client {
		return authn.Client{Address: fmt.Sprintf("2001:db8:1:%x::/64", client), Network: "2001:db8:1::/48"}
	}
	type ask struct {
		address string
		client  authn.Client
		known   bool
	}
	for name, tc := range map[string]struct {
		bound  authn.CodeBound
		at     func(i int) ask
		beside []ask
	}{
		"an address, its tags left out": {authn.CodesPerAddress,
			func(i int) ask { return ask{fmt.Sprintf("ada+%d@example.com", i), v6(i), false} },
			[]ask{{"eve@example.com", near, false}, {"ada@example.com", near, true}}},
		"a known browser's address": {authn.CodesPerAddress,
			func(int) ask { return ask{"ada@example.com", near, true} },
			[]ask{{"ada@example.com", near, false}, {"eve@example.com", near, true}}},
		"a client": {authn.CodesPerClient,
			func(i int) ask { return ask{fmt.Sprintf("p%d@example.com", i), near, false} },
			[]ask{{"p0@example.com", far, false}, {"p0@example.com", near, true}}},
		"an IPv6 network": {authn.CodesPerNetwork,
			func(i int) ask { return ask{fmt.Sprintf("p%d@example.com", i), v6(i), false} },
			[]ask{{"p0@example.com", far, false}, {"p0@example.com", v6(0), true}}},
		"the deployment": {authn.CodesPerStrangers,
			func(i int) ask {
				return ask{fmt.Sprintf("p%d@example.com", i), authn.Client{Address: fmt.Sprint("client-", i)}, false}
			}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			record := func(a ask) error { return codes.Issue(ctx, codeFor(t, a.address, a.client, a.known)) }
			fill := func(n int64, ago string) {
				execSQL(t, p, `TRUNCATE email_codes`)
				batch := make([][]any, 0, n)
				for i := range int(n) {
					a := tc.at(i)
					counted, client := mail.CountedAs(mailbox(t, a.address)), a.client
					if a.known {
						client = authn.Client{}
					}
					batch = append(batch, []any{fmt.Sprint(name, i), counted[:], client.Address, client.Network, a.known, ago})
				}
				for _, row := range batch {
					execSQL(t, p, `INSERT INTO email_codes (flow_hash, code_hash, address_hash, count_hash, client, network, known, created_at, expires_at)
						VALUES (sha256($1::text::bytea), sha256('c'), $2, $2, $3, $4, $5, now() - $6::text::interval, now())`, row...)
				}
			}
			// Past what strangers fill a known browser is mailed, until all is.
			lastAreForKnown := func(filled, all int64, ago string) {
				assert.NoError(t, record(ask{"ada@example.com", near, true}))
				execSQL(t, p, `INSERT INTO email_codes (flow_hash, code_hash, address_hash, count_hash, client, network, known, created_at, expires_at)
					SELECT sha256(('more' || i)::bytea), sha256('c'), sha256('a'), sha256('a'), '', '', false, now() - $2::text::interval, now()
					FROM generate_series(1, $1::int) i`, all-filled-1, ago)
				assert.ErrorIs(t, record(ask{"eve@example.com", near, true}), authn.ErrEmailCodeRateLimited)
			}
			next := tc.at(int(tc.bound.Day) + 1)

			fill(tc.bound.Hour, "59 minutes")
			assert.ErrorIs(t, record(next), authn.ErrEmailCodeRateLimited)
			for _, beside := range tc.beside {
				assert.NoError(t, record(beside), "%v", beside)
			}
			if name == "the deployment" {
				lastAreForKnown(tc.bound.Hour, authn.CodesPerDeployment.Hour, "59 minutes")
			}
			fill(tc.bound.Hour, "61 minutes")
			assert.NoError(t, record(next), "the hour is over")

			fill(tc.bound.Day, "23 hours")
			assert.ErrorIs(t, record(next), authn.ErrEmailCodeRateLimited)
			for _, beside := range tc.beside {
				assert.NoError(t, record(beside), "%v", beside)
			}
			if name == "the deployment" {
				lastAreForKnown(tc.bound.Day, authn.CodesPerDeployment.Day, "2 hours")
			}
			fill(tc.bound.Day, "25 hours")
			assert.NoError(t, record(next), "the day is over")
			assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM email_codes`), "what is past the day is gone")
		})
	}
}

// TestEmailCodeStore_HoldsAtOnce: codes asked for at once do not pass a
// bound together, nor do tries, and of several that use one code one does.
func TestEmailCodeStore_HoldsAtOnce(t *testing.T) {
	p := pool(t)
	ctx := context.Background()
	codes := authnpg.NewEmailCodeStore(p)
	together := func(n int, do func(i int) error) (done int, refused error) {
		answers, begin := make([]error, n), make(chan struct{})
		var all sync.WaitGroup
		for i := range n {
			all.Go(func() { <-begin; answers[i] = do(i) })
		}
		close(begin)
		all.Wait()
		for _, err := range answers {
			if err == nil {
				done++
			} else {
				refused = err
			}
		}
		return done, refused
	}

	requests := make([]authn.EmailCodeRequest, 20)
	for i := range requests {
		requests[i] = codeFor(t, "ada@example.com", authn.Client{Address: fmt.Sprint("client-", i)}, false)
	}
	done, refused := together(len(requests), func(i int) error { return codes.Issue(ctx, requests[i]) })
	assert.EqualValues(t, authn.CodesPerAddress.Hour, done)
	assert.ErrorIs(t, refused, authn.ErrEmailCodeRateLimited)

	asked := codeFor(t, "eve@example.com", near, false)
	require.NoError(t, codes.Issue(ctx, asked))
	done, refused = together(4*authn.MaxEmailCodeTries, func(int) error { return codes.Try(ctx, asked.Flow, asked.Address, asked.Code) })
	assert.Equal(t, authn.MaxEmailCodeTries, done)
	assert.ErrorIs(t, refused, authn.ErrCodeRejected)

	accounts := make([]authn.Account, 6)
	for i := range accounts {
		accounts[i] = accountToMake(t, authn.EmailSignIn(asked.Address))
	}
	done, refused = together(len(accounts), func(i int) error {
		return codes.SignUp(ctx, asked.Flow, asked.Address, accounts[i], authn.OpenBrowser(fmt.Sprint("eve-", i), authn.NewSession(accounts[i].User.GRN, time.Hour)))
	})
	assert.Equal(t, 1, done)
	assert.ErrorIs(t, refused, authn.ErrCodeRejected)
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM user_sign_ins WHERE kind = 'email'`))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM sessions`))
}

// TestEmailCodeStore_RefusesAlike: a wrong code, one tried too often, one
// that lapsed or was not mailed, another address and an unknown flow are
// one refusal, and what is stored holds none of them.
func TestEmailCodeStore_RefusesAlike(t *testing.T) {
	p := pool(t)
	ctx := context.Background()
	codes := authnpg.NewEmailCodeStore(p)
	issue := func() authn.EmailCodeRequest {
		execSQL(t, p, `TRUNCATE email_codes`)
		r := codeFor(t, "ada@example.com", near, false)
		require.NoError(t, codes.Issue(ctx, r))
		return r
	}
	refused := func(r authn.EmailCodeRequest) {
		t.Helper()
		assert.ErrorIs(t, codes.Try(ctx, r.Flow, r.Address, r.Code), authn.ErrCodeRejected)
	}

	r := issue()
	wrong := r
	wrong.Code = "1234567"
	for range authn.MaxEmailCodeTries - 1 {
		refused(wrong)
	}
	require.NoError(t, codes.Try(ctx, r.Flow, r.Address, r.Code), "the last try is good")
	refused(r)
	require.NoError(t, codes.GiveBack(ctx, r.Flow))
	require.NoError(t, codes.Try(ctx, r.Flow, r.Address, r.Code), "a try that was given back is good again")

	r = issue()
	elsewhere := r
	elsewhere.Address = mailbox(t, "eve@example.com")
	refused(elsewhere)
	unknown := r
	unknown.Flow = "another"
	refused(unknown)
	require.NoError(t, codes.Try(ctx, r.Flow, r.Address, r.Code))
	execSQL(t, p, `UPDATE email_codes SET expires_at = now()`)
	refused(r)

	r = issue()
	require.NoError(t, codes.Abandon(ctx, r.Flow))
	refused(r)

	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM email_codes c WHERE c::text LIKE ANY ($1)`,
		[]string{"%" + string(r.Flow) + "%", "%" + string(r.Code) + "%", "%ada@%"}))
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM email_codes WHERE code_hash = sha256($1::text::bytea)`, string(r.Code)),
		"the code alone is not what is hashed")
}

// TestEmailCodeStore_ResetEndsWhatWas: a replaced password ends every
// sign-in and every other code of the address, no browser stays known for
// it, and it is recorded. Another
// account's are the control.
func TestEmailCodeStore_ResetEndsWhatWas(t *testing.T) {
	p := pool(t)
	ctx := context.Background()
	codes, sessions, credentials := authnpg.NewEmailCodeStore(p), authnpg.NewSessionStore(p), authnpg.NewPasswordCredentialStore(p)
	ada, eve := emailAccount(t, p, "ada@example.com", "adas"), emailAccount(t, p, "eve@example.com", "eves")
	hash := mail.HashOf(mailbox(t, "ada@example.com"))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM user_sign_ins WHERE user_grn = $1 AND address_hash = $2`, ada.String(), hash[:]))

	asked, other, eves := codeFor(t, "ada@example.com", near, false), codeFor(t, "ada@example.com", near, false), codeFor(t, "eve@example.com", near, false)
	for _, r := range []authn.EmailCodeRequest{asked, other, eves} {
		require.NoError(t, codes.Issue(ctx, r))
	}
	fresh, err := authn.NewVerifier("another fine passphrase")
	require.NoError(t, err)
	browsers := authnpg.NewKnownBrowserStore(p)
	for _, address := range []string{"ada@example.com", "eve@example.com"} {
		require.NoError(t, browsers.Keep(ctx, address, authn.EmailSignIn(mailbox(t, address))))
	}
	require.NoError(t, codes.Reset(ctx, asked.Flow, asked.Address, fresh, authn.OpenBrowser("new", authn.NewSession(ada, time.Hour))))

	held, err := credentials.Get(ctx, ada)
	require.NoError(t, err)
	assert.Equal(t, fresh, held)
	_, err = sessions.Get(ctx, "adas")
	assert.ErrorIs(t, err, authn.ErrSessionNotFound)
	for _, token := range []string{"new", "eves"} {
		_, err = sessions.Get(ctx, token)
		assert.NoError(t, err, token)
	}
	for address, want := range map[string]bool{"ada@example.com": false, "eve@example.com": true} {
		known, err := browsers.Known(ctx, address, authn.EmailSignIn(mailbox(t, address)))
		require.NoError(t, err)
		assert.Equal(t, want, known, address)
	}
	assert.ErrorIs(t, codes.Try(ctx, other.Flow, other.Address, other.Code), authn.ErrCodeRejected)
	assert.NoError(t, codes.Try(ctx, eves.Flow, eves.Address, eves.Code))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM audit_account_events WHERE subject_grn = $1 AND change = 'password_reset'`, ada.String()))
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM audit_account_events WHERE subject_grn = $1`, eve.String()))

	// A refusal undoes the spending of the code.
	assert.ErrorIs(t, codes.SignUp(ctx, eves.Flow, eves.Address, accountToMake(t, authn.EmailSignIn(eves.Address)), authn.OpenBrowser("x", authn.NewSession(eve, time.Hour))), authn.ErrSignInTaken)
	assert.NoError(t, codes.Try(ctx, eves.Flow, eves.Address, eves.Code))
	assert.ErrorIs(t, codes.Reset(ctx, eves.Flow, eves.Address, fresh, authn.OpenBrowser("x", authn.NewSession(grnOf("user", "nobody"), time.Hour))), authn.ErrAccountAbsent)
	assert.NoError(t, codes.Try(ctx, eves.Flow, eves.Address, eves.Code))
}

// TestEmailCodeStore_AnAddressJustAddedResetsNoOlderUsernamesPassword: for
// seven days it changes no password and ends no sign-in, and the code stays
// good. After them it does.
func TestEmailCodeStore_AnAddressJustAddedResetsNoOlderUsernamesPassword(t *testing.T) {
	w := newWays(t)
	ctx := t.Context()
	username, err := authn.UsernameSignIn("ada-l")
	require.NoError(t, err)
	require.NoError(t, addWay(ctx, w.pool, w.ada, username, nil))
	credentials, codes := authnpg.NewPasswordCredentialStore(w.pool), authnpg.NewEmailCodeStore(w.pool)
	require.NoError(t, credentials.Create(ctx, w.ada, w.verifier))
	byGoogle := w.signInAs(t, w.ada, authn.SignInGoogle, "google")
	w.signInAs(t, w.ada, authn.SignInUsername, "username")
	require.NoError(t, w.store.Add(ctx, byGoogle, authn.SignInAddition{SignIn: w.mail, Address: &w.adasAddress}))

	asked := codeFor(t, "ada@example.com", near, false)
	require.NoError(t, codes.Issue(ctx, asked))
	fresh, err := authn.NewVerifier("another fine passphrase")
	require.NoError(t, err)
	reset := func() error {
		s := authn.NewSession(w.ada, time.Hour)
		s.SignedInBy = authn.SignInEmail
		return codes.Reset(ctx, asked.Flow, asked.Address, fresh, authn.OpenBrowser("reset", s))
	}
	password := func() authn.Verifier {
		held, err := credentials.Get(ctx, w.ada)
		require.NoError(t, err)
		return held
	}
	require.ErrorIs(t, reset(), authn.ErrAddressAddedRecently)
	assert.Equal(t, w.verifier, password())
	assert.True(t, w.live(t, "google") && w.live(t, "username"))
	assert.False(t, w.live(t, "reset"))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM audit_account_events WHERE change = 'password_reset'`))

	execSQL(t, w.pool, `UPDATE user_sign_ins SET created_at = now() - interval '7 days' WHERE kind = 'email'`)
	require.NoError(t, reset())
	assert.Equal(t, fresh, password())
	assert.True(t, w.live(t, "reset"))
	assert.False(t, w.live(t, "google") || w.live(t, "username"))
}

// TestSessionByPassword_NeverOutlivesThePassword has sign-ins by the old
// password come while it is replaced, by either way to: whichever is
// first, no session made under the old one is left.
func TestSessionByPassword_NeverOutlivesThePassword(t *testing.T) {
	p := pool(t)
	ctx := context.Background()
	codes, sessions, credentials := authnpg.NewEmailCodeStore(p), authnpg.NewSessionStore(p), authnpg.NewPasswordCredentialStore(p)
	old, err := authn.NewVerifier(integrationPassword)
	require.NoError(t, err)
	fresh, err := authn.NewVerifier("another fine passphrase")
	require.NoError(t, err)
	for round := range 20 {
		execSQL(t, p, `TRUNCATE email_codes`)
		address := fmt.Sprintf("ada%d@example.com", round)
		ada := emailAccount(t, p, address, fmt.Sprint("kept-", round))
		execSQL(t, p, `UPDATE password_credentials SET verifier = $2 WHERE user_grn = $1`, ada.String(), string(old))
		kept, err := sessions.Get(ctx, fmt.Sprint("kept-", round))
		require.NoError(t, err)
		asked := codeFor(t, address, near, false)
		require.NoError(t, codes.Issue(ctx, asked))

		var all sync.WaitGroup
		for i := range 6 {
			all.Go(func() {
				err := sessions.CreateByPassword(ctx, fmt.Sprintf("old-%d-%d", round, i), authn.NewSession(ada, time.Hour), old)
				if err != nil {
					assert.ErrorIs(t, err, authn.ErrPasswordRejected)
				}
			})
		}
		all.Go(func() {
			if round%2 == 0 {
				assert.NoError(t, codes.Reset(ctx, asked.Flow, asked.Address, fresh, authn.OpenBrowser(fmt.Sprint("new-", round), authn.NewSession(ada, time.Hour))))
				return
			}
			assert.NoError(t, credentials.Change(ctx, ada, old, fresh, kept.ID))
		})
		all.Wait()
		assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM sessions WHERE user_grn = $1`, ada.String()), "round %d", round)
	}
}

// TestKnownBrowserStore: a browser is known for the way it signed in, by
// nothing but its token, until 180 days without a sign-in, and is
// forgotten with the account.
func TestKnownBrowserStore(t *testing.T) {
	p := pool(t)
	ctx := context.Background()
	browsers := authnpg.NewKnownBrowserStore(p)
	ada := emailAccount(t, p, "ada@example.com", "adas")
	emailAccount(t, p, "eve@example.com", "eves")
	adas, eves := authn.EmailSignIn(mailbox(t, "ada@example.com")), authn.EmailSignIn(mailbox(t, "eve@example.com"))
	known := func(token string, signIn authn.SignIn) bool {
		t.Helper()
		ok, err := browsers.Known(ctx, token, signIn)
		require.NoError(t, err)
		return ok
	}
	require.NoError(t, browsers.Keep(ctx, "token", adas))
	require.NoError(t, browsers.Keep(ctx, "old", eves))
	assert.True(t, known("token", adas))
	assert.False(t, known("token", eves))
	assert.False(t, known("another", adas))
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM known_browsers WHERE token_hash = 'token'::bytea`))

	execSQL(t, p, `UPDATE known_browsers SET last_used_at = now() - interval '181 days' WHERE value_hash = $1`, eves.Hash[:])
	assert.False(t, known("old", eves))
	require.NoError(t, browsers.Keep(ctx, "token", adas))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM known_browsers`), "what lapsed is forgotten")

	execSQL(t, p, `DELETE FROM users WHERE grn = $1`, ada.String())
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM known_browsers`))
}

// TestSuppressions_AreLiftedForOneAddress: allowing an address that is
// suppressed says it was, and leaves the others.
func TestSuppressions_AreLiftedForOneAddress(t *testing.T) {
	p := pool(t)
	ctx := context.Background()
	s := mailpg.New(p)
	gone, other := mail.HashOf(mailbox(t, "gone@example.com")), mail.HashOf(mailbox(t, "other@example.com"))
	require.NoError(t, s.Suppress(ctx, gone, mail.CauseBounce))
	require.NoError(t, s.Suppress(ctx, other, mail.CauseComplaint))
	for _, want := range []bool{true, false} {
		lifted, err := s.Allow(ctx, gone)
		require.NoError(t, err)
		assert.Equal(t, want, lifted)
	}
	for h, want := range map[mail.Hash]bool{gone: false, other: true} {
		held, err := s.Suppressed(ctx, h)
		require.NoError(t, err)
		assert.Equal(t, want, held)
	}
}

// TestMigration000219_GoesDownWithWhatWasRecorded: a password replaced by
// a code stays recorded, and nothing records another.
func TestMigration000219_GoesDownWithWhatWasRecorded(t *testing.T) {
	databaseURL := isolatedSchema(t, pool(t), "migrate_000219")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(219))
	p, err := pgxpool.New(t.Context(), databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	const record = `INSERT INTO audit_account_events (subject_grn, change) VALUES ('ada', $1)`
	execSQL(t, p, record, "password_reset")
	require.NoError(t, m.Migrate(218))
	_, err = p.Exec(t.Context(), record, "password_reset")
	require.Error(t, err)
	execSQL(t, p, record, "password_changed")
	require.NoError(t, m.Migrate(219))
	assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM audit_account_events`))
}

// TestPruneLapsed_KeepsWhatStillBounds: with nobody asking again, the rows
// past their time go and the others stay.
func TestPruneLapsed_KeepsWhatStillBounds(t *testing.T) {
	p := pool(t)
	for _, ago := range []string{"23 hours", "25 hours"} {
		execSQL(t, p, `INSERT INTO email_codes (flow_hash, code_hash, address_hash, count_hash, client, network, known, created_at, expires_at)
			VALUES (sha256($1::text::bytea), sha256('c'), sha256('a'), sha256('a'), '192.0.2.1', '', false, now() - $1::text::interval, now())`, ago)
	}
	for _, left := range []string{"-1 minute", "1 minute"} {
		execSQL(t, p, `INSERT INTO sign_up_attempts (attempt_id, client, expires_at) VALUES (gen_random_uuid(), '192.0.2.1', now() + $1::text::interval)`, left)
		execSQL(t, p, `INSERT INTO password_attempts (attempt_id, client, expires_at) VALUES (gen_random_uuid(), '192.0.2.1', now() + $1::text::interval)`, left)
	}

	require.NoError(t, authnpg.PruneLapsed(t.Context(), p))

	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM email_codes WHERE created_at > now() - interval '1 day'`))
	for _, table := range []string{"email_codes", "sign_up_attempts", "password_attempts"} {
		assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM `+table), table)
	}
}
