package integration_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// addWay gives who's account signIn as if it was there from the start,
// with address.
func addWay(ctx context.Context, p *pgxpool.Pool, who grn.GRN, signIn authn.SignIn, address *authn.VerifiedAddress) error {
	_, err := p.Exec(ctx, `INSERT INTO user_sign_ins (kind, value_hash, user_grn, created_at) VALUES ($1, $2, $3, now() - interval '30 days')`,
		string(signIn.Kind), signIn.Hash[:], who.String())
	if err != nil {
		return err
	}
	return authnpg.NewSignInStore(p).RecordAddress(ctx, signIn, address)
}

// ways is an account and what its ways to sign in are changed by.
type ways struct {
	pool                *pgxpool.Pool
	store               *authnpg.SignInStore
	held                *authnpg.HeldSignInStore
	sessions            *authnpg.SessionStore
	ada                 grn.GRN
	google, apple, mail authn.SignIn
	verifier            authn.Verifier
	adasAddress         authn.VerifiedAddress
}

// newWays makes Ada's account, signed in to with Google and Apple.
func newWays(t *testing.T) *ways {
	t.Helper()
	p := pool(t)
	w := &ways{pool: p, store: authnpg.NewSignInStore(p), held: authnpg.NewHeldSignInStore(p), sessions: authnpg.NewSessionStore(p),
		ada: grnOf("user", "ada"), google: googleSignIn(t, "1"), mail: authn.EmailSignIn(mailbox(t, "ada@example.com")),
		adasAddress: authn.VerifiedAddress{Hash: addressHash(t, "ada@example.com"), Vouched: true}}
	var err error
	w.apple, err = authn.ProviderSignIn("apple", authn.AppleSubject("001234.abc.0042"))
	require.NoError(t, err)
	w.verifier, err = authn.NewVerifier(integrationPassword)
	require.NoError(t, err)
	require.NoError(t, userpg.New(p).Create(t.Context(), user.New(w.ada, "Ada")))
	require.NoError(t, addWay(t.Context(), p, w.ada, w.google, &w.adasAddress))
	require.NoError(t, addWay(t.Context(), p, w.ada, w.apple, nil))
	return w
}

// signInAs opens a session of who's by way, named token.
func (w *ways) signInAs(t *testing.T, who grn.GRN, way authn.SignInKind, token string) *authn.Session {
	t.Helper()
	s := authn.NewSession(who, time.Hour)
	s.SignedInBy = way
	require.NoError(t, w.sessions.Create(t.Context(), token, s))
	read, err := w.sessions.Get(t.Context(), token)
	require.NoError(t, err)
	return read
}

func (w *ways) kinds(t *testing.T) []authn.SignInKind {
	t.Helper()
	list, err := w.store.List(t.Context(), w.ada)
	require.NoError(t, err)
	out := make([]authn.SignInKind, len(list))
	for i, way := range list {
		out[i] = way.Kind
	}
	return out
}

func (w *ways) live(t *testing.T, token string) bool {
	t.Helper()
	_, err := w.sessions.Get(t.Context(), token)
	if err != nil {
		require.ErrorIs(t, err, authn.ErrSessionNotFound)
	}
	return err == nil
}

// sideBySide runs each of do together and answers their errors.
func sideBySide(do ...func() error) []error {
	errs, start := make([]error, len(do)), make(chan struct{})
	var all sync.WaitGroup
	for i, one := range do {
		all.Go(func() {
			<-start
			errs[i] = one()
		})
	}
	close(start)
	all.Wait()
	return errs
}

// TestSignInStore_AddsAWayAndEndsNoSignIn: a way that is added leads to the
// account, is recorded and told on the account's sign-ins, and ends none. An address brings the password an account has none of.
func TestSignInStore_AddsAWayAndEndsNoSignIn(t *testing.T) {
	w := newWays(t)
	on := w.signInAs(t, w.ada, authn.SignInGoogle, "here")
	w.signInAs(t, w.ada, authn.SignInApple, "there")
	email := authn.SignInAddition{SignIn: w.mail, Address: &w.adasAddress}
	require.ErrorIs(t, w.store.Add(t.Context(), on, email), authn.ErrPasswordNeeded)
	assert.Equal(t, []authn.SignInKind{"google", "apple"}, w.kinds(t), "a refusal leaves nothing")

	email.Verifier = w.verifier
	require.NoError(t, w.store.Add(t.Context(), on, email))
	assert.Equal(t, []authn.SignInKind{"google", "apple", "email"}, w.kinds(t))
	found, err := w.store.Find(t.Context(), w.mail)
	require.NoError(t, err)
	assert.Equal(t, w.ada, found)
	assert.True(t, w.live(t, "here") && w.live(t, "there"))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM password_credentials WHERE user_grn = $1 AND verifier = $2`, w.ada.String(), string(w.verifier)))

	told, err := w.store.Changes(t.Context(), w.ada)
	require.NoError(t, err)
	require.Len(t, told, 1)
	assert.Equal(t, authn.SignInEmail, told[0].Kind)
	assert.True(t, told[0].Added)
	execSQL(t, w.pool, `UPDATE audit_account_events SET recorded_at = now() - interval '31 days'`)
	told, err = w.store.Changes(t.Context(), w.ada)
	require.NoError(t, err)
	assert.Empty(t, told)
}

// TestSignInStore_AddRefusesAWayThatIsThere: a way of the account's, one of
// a kind it has and one of another account's are refused and change nothing,
// and so is another password for an account that has one.
func TestSignInStore_AddRefusesAWayThatIsThere(t *testing.T) {
	w := newWays(t)
	on := w.signInAs(t, w.ada, authn.SignInGoogle, "here")
	eve, evesGoogle := grnOf("user", "eve"), googleSignIn(t, "2")
	require.NoError(t, userpg.New(w.pool).Create(t.Context(), user.New(eve, "Eve")))
	require.NoError(t, addWay(t.Context(), w.pool, eve, evesGoogle, nil))
	// An account from before that has no way yet is led to by its identifier.
	former, err := authn.UsernameSignIn("grace")
	require.NoError(t, err)
	require.NoError(t, userpg.New(w.pool).Create(t.Context(), user.New(former.Former, "Grace")))

	add := func(signIn authn.SignIn, v authn.Verifier) error {
		return w.store.Add(t.Context(), on, authn.SignInAddition{SignIn: signIn, Verifier: v})
	}
	require.ErrorIs(t, add(w.apple, ""), authn.ErrWayExists)
	require.ErrorIs(t, add(googleSignIn(t, "3"), ""), authn.ErrWayExists)
	require.ErrorIs(t, add(evesGoogle, ""), authn.ErrWayElsewhere)
	require.ErrorIs(t, add(former, ""), authn.ErrWayElsewhere)
	assert.Equal(t, []authn.SignInKind{"google", "apple"}, w.kinds(t))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM audit_account_events`))

	username, err := authn.UsernameSignIn("ada-l")
	require.NoError(t, err)
	require.NoError(t, addWay(t.Context(), w.pool, w.ada, username, nil))
	execSQL(t, w.pool, `INSERT INTO password_credentials (user_grn, verifier, created_at, updated_at) VALUES ($1, 'kept', now(), now())`, w.ada.String())
	require.ErrorIs(t, add(w.mail, w.verifier), authn.ErrPasswordKept)
	require.NoError(t, add(w.mail, ""), "control: with its own password")
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM password_credentials WHERE verifier = 'kept'`))
}

// TestSignInStore_RemoveEndsWhatCameByTheWay: sign-ins by the way that is
// taken off end, with what a web client opened from them, a device approved
// on one and the previews, and so do those whose way is not known. The one
// that takes it off, its own web client's and the account's others stay, and
// so do another account's.
func TestSignInStore_RemoveEndsWhatCameByTheWay(t *testing.T) {
	w := newWays(t)
	ctx := t.Context()
	eve, evesApple := grnOf("user", "eve"), authn.SignIn{Kind: authn.SignInApple, Hash: sha256.Sum256([]byte("eve"))}
	require.NoError(t, userpg.New(w.pool).Create(ctx, user.New(eve, "Eve")))
	require.NoError(t, addWay(ctx, w.pool, eve, evesApple, nil))
	on := w.signInAs(t, w.ada, authn.SignInGoogle, "here")
	w.signInAs(t, w.ada, authn.SignInGoogle, "google-too")
	byApple := w.signInAs(t, w.ada, authn.SignInApple, "apple")
	w.signInAs(t, eve, authn.SignInApple, "eves")
	require.NoError(t, w.sessions.Create(ctx, "unknown", authn.NewSession(w.ada, time.Hour)))
	codes := authnpg.NewAuthorizationCodeStore(w.pool)
	for token, from := range map[string]*authn.Session{"client-here": on, "client-apple": byApple} {
		_, err := codes.OpenOfSignIn(ctx, from.SignIn, token, authn.SessionBrowser)
		require.NoError(t, err)
	}
	for token, from := range map[string]*authn.Session{"chat-here": on, "chat-apple": byApple} {
		_, err := codes.OpenOfSignIn(ctx, from.SignIn, token, authn.SessionChat)
		require.NoError(t, err)
	}
	approve := func(code, way string) {
		execSQL(t, w.pool, `INSERT INTO device_authorizations (device_code_hash, user_code_hash, client_name, interval_seconds, created_at, expires_at, decision, decided_at, user_grn, signed_in_by)
			VALUES ($1, $1, 'garam', 5, now(), now() + interval '1 hour', 'approved', now(), $2, nullif($3, ''))`, authn.HashToken(code), w.ada.String(), way)
	}
	approve("by-google", "google")
	approve("by-apple", "apple")
	approve("by-unknown", "")
	execSQL(t, w.pool, `INSERT INTO device_authorizations (device_code_hash, user_code_hash, interval_seconds, created_at, expires_at)
		VALUES ('asked', $1, 5, now(), now() + interval '1 hour')`, authn.HashToken("BCDFGHJK"))
	require.NoError(t, orgpg.New(w.pool).CreateOrg(ctx, org.NewOrganization(grn.Org("acme"), "Acme")))
	execSQL(t, w.pool, `INSERT INTO preview_sessions (token_hash, user_grn, org_grn, bot_id, workspace, sandbox, port, expires_at)
		VALUES ('p', $1, $2, 'bot', 'w', repeat('0', 32), 80, now() + interval '1 hour')`, w.ada.String(), grn.Org("acme").String())

	require.NoError(t, w.store.Remove(ctx, on, authn.SignInApple))
	assert.Equal(t, []authn.SignInKind{"google"}, w.kinds(t))
	for token, stays := range map[string]bool{"here": true, "client-here": true, "google-too": true, "eves": true,
		"apple": false, "client-apple": false, "unknown": false} {
		assert.Equal(t, stays, w.live(t, token), token)
	}
	_, err := w.sessions.GetWithChat(ctx, "chat-here")
	assert.NoError(t, err)
	_, err = w.sessions.GetWithChat(ctx, "chat-apple")
	assert.ErrorIs(t, err, authn.ErrSessionNotFound)
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM preview_sessions`))
	require.Error(t, authnpg.NewDeviceStore(w.pool).Decide(ctx, "BCDFGHJK", byApple, true), "nor does it approve a device")
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM device_authorizations WHERE decision IS NOT NULL`))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM device_authorizations WHERE signed_in_by = 'google'`))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM audit_account_events
		WHERE subject_grn = $1 AND change = 'sign_in_removed' AND sign_in_kind = 'apple'`, w.ada.String()))
	_, err = w.store.Find(ctx, w.apple)
	require.ErrorIs(t, err, authn.ErrSignInNotFound)

	s := authn.NewSession(w.ada, time.Hour)
	s.SignedInBy = authn.SignInApple
	require.Error(t, w.sessions.Create(ctx, "late", s), "a sign-in that was under way as its way went opens nothing")
	assert.False(t, w.live(t, "late"))
}

// TestSignInStore_RemoveErasesAPasswordNothingAsksFor: it goes with the
// last way that asks for one.
func TestSignInStore_RemoveErasesAPasswordNothingAsksFor(t *testing.T) {
	w := newWays(t)
	username, err := authn.UsernameSignIn("ada-l")
	require.NoError(t, err)
	require.NoError(t, addWay(t.Context(), w.pool, w.ada, username, nil))
	require.NoError(t, addWay(t.Context(), w.pool, w.ada, w.mail, &w.adasAddress))
	execSQL(t, w.pool, `INSERT INTO password_credentials (user_grn, verifier, created_at, updated_at) VALUES ($1, 'v', now(), now())`, w.ada.String())
	on := w.signInAs(t, w.ada, authn.SignInGoogle, "here")
	require.NoError(t, w.store.Remove(t.Context(), on, authn.SignInEmail))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM password_credentials`), "the username asks for it")
	require.NoError(t, w.store.Remove(t.Context(), on, authn.SignInUsername))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM password_credentials`))
}

// TestSignInStore_ARemovedWayStaysOff: an account whose identifier is a
// way's former one is not led to by it again once it was taken off, and its
// person makes another account with it.
func TestSignInStore_ARemovedWayStaysOff(t *testing.T) {
	w := newWays(t)
	who := googleSignIn(t, "117421510527410544321")
	require.NoError(t, userpg.New(w.pool).Create(t.Context(), user.New(who.Former, "Grace")))
	_, err := w.store.Find(t.Context(), who)
	require.NoError(t, err)
	require.NoError(t, addWay(t.Context(), w.pool, who.Former, w.mail, nil))
	require.NoError(t, w.store.Remove(t.Context(), w.signInAs(t, who.Former, authn.SignInEmail, "mail"), authn.SignInGoogle))
	_, err = w.store.Find(t.Context(), who)
	require.ErrorIs(t, err, authn.ErrSignInNotFound)
	require.NoError(t, w.store.CreateAccount(t.Context(), accountToMake(t, who)))
}

// TestSignInStore_AnAccountBeingDeletedKeepsItsWays: nothing is added to one
// and nothing taken off, and both are once the request is taken back.
func TestSignInStore_AnAccountBeingDeletedKeepsItsWays(t *testing.T) {
	w := newWays(t)
	on := w.signInAs(t, w.ada, authn.SignInGoogle, "here")
	email := authn.SignInAddition{SignIn: w.mail, Verifier: w.verifier}
	execSQL(t, w.pool, `UPDATE users SET deletion_requested_at = now(), deletion_due_at = now() + interval '30 days'`)
	require.ErrorIs(t, w.store.Add(t.Context(), on, email), user.ErrAccountClosing)
	require.ErrorIs(t, w.store.Remove(t.Context(), on, authn.SignInApple), user.ErrAccountClosing)
	assert.Equal(t, []authn.SignInKind{"google", "apple"}, w.kinds(t))
	execSQL(t, w.pool, `UPDATE users SET deletion_requested_at = NULL, deletion_due_at = NULL`)
	require.NoError(t, w.store.Add(t.Context(), on, email))
	require.NoError(t, w.store.Remove(t.Context(), on, authn.SignInApple))
}

// roundsAtOnce is how often a test has two changes meet.
const roundsAtOnce = 20

// TestSignInStore_TwoRemovalsAtOnceLeaveAWay: of two that each take the
// other's way off, one does, and the account is never left without any.
func TestSignInStore_TwoRemovalsAtOnceLeaveAWay(t *testing.T) {
	w := newWays(t)
	for range roundsAtOnce {
		execSQL(t, w.pool, `DELETE FROM user_sign_ins`)
		execSQL(t, w.pool, `DELETE FROM sessions`)
		require.NoError(t, addWay(t.Context(), w.pool, w.ada, w.google, nil))
		require.NoError(t, addWay(t.Context(), w.pool, w.ada, w.apple, nil))
		byGoogle, byApple := w.signInAs(t, w.ada, authn.SignInGoogle, "google"), w.signInAs(t, w.ada, authn.SignInApple, "apple")
		errs := sideBySide(
			func() error { return w.store.Remove(t.Context(), byGoogle, authn.SignInApple) },
			func() error { return w.store.Remove(t.Context(), byApple, authn.SignInGoogle) })
		done, refused := errs[0], errs[1]
		if done != nil {
			done, refused = refused, done
		}
		require.NoError(t, done)
		require.ErrorIs(t, refused, authn.ErrSessionNotFound, "the other came by the way that went")
		require.Len(t, w.kinds(t), 1)
	}
}

// TestSignInStore_ARemovalAndAnAdditionAtOnce: they are one after the other,
// so the account keeps its password with the email way that needs it.
func TestSignInStore_ARemovalAndAnAdditionAtOnce(t *testing.T) {
	w := newWays(t)
	username, err := authn.UsernameSignIn("ada-l")
	require.NoError(t, err)
	for range roundsAtOnce {
		for _, table := range []string{"user_sign_ins", "sessions", "password_credentials"} {
			execSQL(t, w.pool, `DELETE FROM `+table)
		}
		require.NoError(t, addWay(t.Context(), w.pool, w.ada, w.google, nil))
		require.NoError(t, addWay(t.Context(), w.pool, w.ada, username, nil))
		execSQL(t, w.pool, `INSERT INTO password_credentials (user_grn, verifier, created_at, updated_at) VALUES ($1, 'v', now(), now())`, w.ada.String())
		on := w.signInAs(t, w.ada, authn.SignInGoogle, "here")
		errs := sideBySide(
			func() error { return w.store.Remove(t.Context(), on, authn.SignInUsername) },
			func() error { return w.store.Add(t.Context(), on, authn.SignInAddition{SignIn: w.mail}) })
		require.NoError(t, errs[0])
		want, password := []authn.SignInKind{"google", "email"}, 1
		if errs[1] != nil {
			require.ErrorIs(t, errs[1], authn.ErrPasswordNeeded, "the password went with the username")
			want, password = want[:1], 0
		}
		require.Equal(t, want, w.kinds(t))
		require.Equal(t, password, countRows(t, w.pool, `SELECT count(*) FROM password_credentials`))
	}
}

// TestSignInStore_ASignInAsItsWayGoesOpensNothing: whether the session or
// the removal comes first, no session by the way is left.
func TestSignInStore_ASignInAsItsWayGoesOpensNothing(t *testing.T) {
	w := newWays(t)
	on := w.signInAs(t, w.ada, authn.SignInGoogle, "here")
	for range roundsAtOnce {
		s := authn.NewSession(w.ada, time.Hour)
		s.SignedInBy = authn.SignInApple
		errs := sideBySide(
			func() error { return w.store.Remove(t.Context(), on, authn.SignInApple) },
			func() error { return w.sessions.Create(t.Context(), "late", s) })
		require.NoError(t, errs[0])
		require.False(t, w.live(t, "late"), errs[1])
		require.NoError(t, addWay(t.Context(), w.pool, w.ada, w.apple, nil))
	}
}

// TestSignInStore_EndsTheSignInsOfAWayUpToATime: what came by it before
// ends, with what was held of it and the previews, and so does what names
// no way. The way,
// a later sign-in by it and another way's stay, and it does the same again.
func TestSignInStore_EndsTheSignInsOfAWayUpToATime(t *testing.T) {
	w := newWays(t)
	ctx, until := t.Context(), time.Now().Add(-time.Hour)
	for token, way := range map[string]authn.SignInKind{"google": "google", "apple": "apple", "later": "apple"} {
		w.signInAs(t, w.ada, way, token)
	}
	require.NoError(t, w.sessions.Create(ctx, "unknown", authn.NewSession(w.ada, time.Hour)))
	execSQL(t, w.pool, `UPDATE sessions SET created_at = now() - interval '2 hours' WHERE token_hash <> $1`, authn.HashToken("later"))
	device := deviceOpening(t, strings.Repeat("k", 43))
	device.SignedInBy = authn.SignInApple
	_, err := authnpg.NewAuthorizationCodeStore(w.pool).OpenDevice(ctx, w.ada, "mobile", device.Key, "", until.Add(-time.Minute), authn.SignInApple, device.Tokens)
	require.NoError(t, err)
	require.NoError(t, orgpg.New(w.pool).CreateOrg(ctx, org.NewOrganization(grn.Org("acme"), "Acme")))
	for code, ago := range map[string]string{"before": "2 hours", "after": "1 minute"} {
		execSQL(t, w.pool, `INSERT INTO preview_sessions (token_hash, user_grn, org_grn, bot_id, workspace, sandbox, port, created_at, expires_at)
			VALUES ($1, $2, $3, 'bot', 'w', repeat('0', 32), 80, now() - $4::text::interval, now() + interval '1 hour')`, code, w.ada.String(), grn.Org("acme").String(), ago)
		execSQL(t, w.pool, `INSERT INTO device_authorizations (device_code_hash, user_code_hash, interval_seconds, created_at, expires_at, decision, decided_at, user_grn, signed_in_by)
			VALUES ($1, $1, 5, now(), now() + interval '1 hour', 'approved', now() - $2::text::interval, $3, 'apple')`, code, ago, w.ada.String())
		require.NoError(t, w.held.Hold(ctx, code, authn.HeldSignIn{SignIn: w.apple, ReturnPath: "/console"}))
	}
	execSQL(t, w.pool, `UPDATE held_sign_ins SET expires_at = now() - interval '110 minutes' WHERE token_hash = sha256('before')`)

	for range 2 {
		require.NoError(t, w.store.EndSignIns(ctx, w.apple, until))
		for token, stays := range map[string]bool{"google": true, "later": true, "apple": false, "unknown": false, device.Tokens.Access: false} {
			assert.Equal(t, stays, w.live(t, token), token)
		}
		assert.Equal(t, []authn.SignInKind{"google", "apple"}, w.kinds(t))
		assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM device_authorizations`))
		assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM device_authorizations WHERE device_code_hash = 'after'`))
		assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM preview_sessions`))
		assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM preview_sessions WHERE token_hash = 'after'`))
		assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM held_sign_ins`))
		_, err = w.held.Held(ctx, "after")
		require.NoError(t, err)
	}
	nobody := googleSignIn(t, "404")
	require.NoError(t, w.store.EndSignIns(ctx, nobody, time.Now()))
	assert.True(t, w.live(t, "google"))
}

// TestSignInStore_ASignInThatEndedChangesNothing: a change under way as the
// sign-in it is made on is signed out is refused, by whatever proof, and
// spends none.
func TestSignInStore_ASignInThatEndedChangesNothing(t *testing.T) {
	w := newWays(t)
	ctx := t.Context()
	on := w.signInAs(t, w.ada, authn.SignInGoogle, "here")
	client, err := authnpg.NewAuthorizationCodeStore(w.pool).OpenOfSignIn(ctx, on.SignIn, "client", authn.SessionBrowser)
	require.NoError(t, err)
	asked, codes := codeFor(t, "ada@example.com", near, false), authnpg.NewEmailCodeStore(w.pool)
	require.NoError(t, codes.Issue(ctx, asked))
	email := authn.SignInAddition{SignIn: w.mail, Address: &w.adasAddress, Verifier: w.verifier}
	require.NoError(t, w.held.Hold(ctx, "held", authn.HeldSignIn{SignIn: w.apple, Nickname: "Ada", ReturnPath: "/console"}))

	require.NoError(t, w.sessions.Delete(ctx, "here"))
	client.SignIn = on.SignIn
	for name, change := range map[string]func(*authn.Session) error{
		"a proof of the app's": func(s *authn.Session) error { return w.store.Add(ctx, s, email) },
		"a code":               func(s *authn.Session) error { return codes.Add(ctx, asked.Flow, asked.Address, s, email) },
		"a held sign-in":       func(s *authn.Session) error { return w.held.Add(ctx, "held", s, authn.SignInAddition{SignIn: w.apple}) },
		"a removal":            func(s *authn.Session) error { return w.store.Remove(ctx, s, authn.SignInApple) },
	} {
		require.ErrorIs(t, change(on), authn.ErrSessionNotFound, name)
		require.ErrorIs(t, change(client), authn.ErrSessionNotFound, name+" on a web client's session")
	}
	assert.Equal(t, []authn.SignInKind{"google", "apple"}, w.kinds(t))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM password_credentials`)+
		countRows(t, w.pool, `SELECT count(*) FROM audit_account_events`))

	again := w.signInAs(t, w.ada, authn.SignInGoogle, "again")
	require.NoError(t, codes.Add(ctx, asked.Flow, asked.Address, again, email), "control: the code was not spent")
	require.NoError(t, w.store.Remove(ctx, again, authn.SignInApple))
	require.NoError(t, w.held.Add(ctx, "held", again, authn.SignInAddition{SignIn: w.apple}), "nor what was held")
}

// TestHeldSignInStore_IsAddedAsItsSignInIsSignedOut: one comes before the
// other, and neither waits for what the other holds.
func TestHeldSignInStore_IsAddedAsItsSignInIsSignedOut(t *testing.T) {
	w := newWays(t)
	ctx := t.Context()
	execSQL(t, w.pool, `DELETE FROM user_sign_ins WHERE kind = 'apple'`)
	for range roundsAtOnce {
		on := w.signInAs(t, w.ada, authn.SignInGoogle, "here")
		require.NoError(t, w.held.Hold(ctx, "held", authn.HeldSignIn{SignIn: w.apple, Nickname: "Ada", ReturnPath: "/console", AddFor: on.SignIn}))
		errs := sideBySide(
			func() error { return w.held.Add(ctx, "held", on, authn.SignInAddition{SignIn: w.apple}) },
			func() error { return w.sessions.Delete(ctx, "here") })
		require.NoError(t, errs[1])
		want := []authn.SignInKind{"google", "apple"}
		if errs[0] != nil {
			require.ErrorIs(t, errs[0], authn.ErrSessionNotFound)
			want = want[:1]
		}
		require.Equal(t, want, w.kinds(t))
		execSQL(t, w.pool, `DELETE FROM user_sign_ins WHERE kind = 'apple'`)
	}
}

// TestSignInStore_FindsTheWaysOfAnAddress: a way is of the address its
// provider verified, and an email way of its own, whatever wrote it. The
// account's other ways and other accounts' addresses are not.
func TestSignInStore_FindsTheWaysOfAnAddress(t *testing.T) {
	w := newWays(t)
	ctx := t.Context()
	eve := grnOf("user", "eve")
	evesAddress := authn.VerifiedAddress{Hash: addressHash(t, "eve@example.com")}
	require.NoError(t, userpg.New(w.pool).Create(ctx, user.New(eve, "Eve")))
	require.NoError(t, addWay(ctx, w.pool, eve, googleSignIn(t, "2"), &evesAddress))
	kindsOf := func(a authn.VerifiedAddress) []authn.SignInKind {
		kinds, err := w.store.KindsOf(ctx, a.Hash)
		require.NoError(t, err)
		return kinds
	}
	has := func(who grn.GRN, a authn.VerifiedAddress) bool {
		has, err := w.store.HasAddress(ctx, who, a.Hash)
		require.NoError(t, err)
		return has
	}
	assert.Equal(t, []authn.SignInKind{"google"}, kindsOf(w.adasAddress), "her Apple way verified none")
	assert.Empty(t, kindsOf(authn.VerifiedAddress{Hash: addressHash(t, "nobody@example.com")}))
	assert.True(t, has(w.ada, w.adasAddress))
	assert.False(t, has(w.ada, evesAddress))
	assert.False(t, has(eve, w.adasAddress))

	// The release before writes an email way without its address.
	require.NoError(t, addWay(ctx, w.pool, eve, w.mail, nil))
	assert.Equal(t, []authn.SignInKind{"email", "google"}, kindsOf(w.adasAddress))
	assert.True(t, has(eve, w.adasAddress))
}

// TestSignedInBy_IsCarriedToWhatASignInOpens: a device that is approved on
// a sign-in, an app that exchanges its code and a web client name the way
// it came by.
func TestSignedInBy_IsCarriedToWhatASignInOpens(t *testing.T) {
	w := newWays(t)
	ctx := t.Context()
	w.signInAs(t, w.ada, authn.SignInGoogle, "google")
	on := w.signInAs(t, w.ada, authn.SignInApple, "here")
	cameBy := func(token string) authn.SignInKind {
		s, err := w.sessions.Get(ctx, token)
		require.NoError(t, err)
		return s.SignedInBy
	}

	devices := authnpg.NewDeviceStore(w.pool)
	grant, err := authn.NewDeviceGrant()
	require.NoError(t, err)
	require.NoError(t, devices.Issue(ctx, grant, "garam"))
	require.NoError(t, devices.Decide(ctx, grant.UserCode, on, true))
	tokens, err := authn.NewCLITokens(time.Now())
	require.NoError(t, err)
	_, err = devices.Poll(ctx, grant.DeviceCode, tokens)
	require.NoError(t, err)
	assert.Equal(t, authn.SignInApple, cameBy(tokens.Access))

	codes := authnpg.NewAuthorizationCodeStore(w.pool)
	require.NoError(t, codes.Issue(ctx, "here", "code", authn.AuthorizationCode{ClientID: "desktop", RedirectURI: "http://127.0.0.1/", CodeChallenge: "c", Scope: "openid"}, time.Minute))
	spent, err := codes.Spend(ctx, "code")
	require.NoError(t, err)
	d := deviceOpening(t, strings.Repeat("a", 43))
	_, err = codes.OpenDevice(ctx, spent.User, d.Client, d.Key, d.Name, spent.SignedInAt, spent.SignedInBy, d.Tokens)
	require.NoError(t, err)
	assert.Equal(t, authn.SignInApple, cameBy(d.Tokens.Access))
	_, err = codes.OpenOfSignIn(ctx, on.SignIn, "client", authn.SessionBrowser)
	require.NoError(t, err)
	assert.Equal(t, authn.SignInApple, cameBy("client"))
}

// TestHeldSignInStore_IsSpentOnce: what is held is used by one of several at
// once, stays where its use is refused, and goes with the time it has and
// with the sign-in it is to be added on.
func TestHeldSignInStore_IsSpentOnce(t *testing.T) {
	w := newWays(t)
	ctx := t.Context()
	held := authn.HeldSignIn{SignIn: googleSignIn(t, "9"), Nickname: "Grace", ReturnPath: "/console",
		Address: &authn.VerifiedAddress{Hash: addressHash(t, "grace@example.com"), Relayed: true, Vouched: true}}
	require.NoError(t, w.held.Hold(ctx, "one", held))
	read, err := w.held.Held(ctx, "one")
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now().Add(authn.HeldSignInTTL), read.ExpiresAt, time.Minute)
	read.ExpiresAt = time.Time{}
	assert.Equal(t, held, read)
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM held_sign_ins h WHERE h::text LIKE '%one%'`), "what the browser holds is not kept")

	signUp := func(session string) error {
		a := accountToMake(t, held.SignIn)
		s := authn.NewSession(a.User.GRN, time.Hour)
		s.SignedInBy = held.SignIn.Kind
		return w.held.SignUp(ctx, "one", a, authn.OpenBrowser(session, s))
	}
	made := 0
	for _, err := range sideBySide(func() error { return signUp("a") }, func() error { return signUp("b") }, func() error { return signUp("c") }) {
		if err == nil {
			made++
			continue
		}
		assert.ErrorIs(t, err, authn.ErrHeldSignInNotFound)
	}
	assert.Equal(t, 1, made)
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM sessions`))
	assert.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM users`))

	require.NoError(t, w.held.Hold(ctx, "two", held))
	a := accountToMake(t, held.SignIn)
	require.ErrorIs(t, w.held.SignUp(ctx, "two", a, authn.OpenBrowser("d", authn.NewSession(a.User.GRN, time.Hour))), authn.ErrSignInTaken)
	_, err = w.held.Held(ctx, "two")
	require.NoError(t, err, "a refusal spends nothing")
	execSQL(t, w.pool, `UPDATE held_sign_ins SET expires_at = now()`)
	_, err = w.held.Held(ctx, "two")
	require.ErrorIs(t, err, authn.ErrHeldSignInNotFound)
	require.ErrorIs(t, w.held.SignIn(ctx, "two", authn.OpenBrowser("e", authn.NewSession(w.ada, time.Hour))), authn.ErrHeldSignInNotFound)
	require.NoError(t, authnpg.PruneLapsed(ctx, w.pool))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM held_sign_ins`))

	on := w.signInAs(t, w.ada, authn.SignInGoogle, "here")
	held.AddFor = on.SignIn
	require.NoError(t, w.held.Hold(ctx, "three", held))
	read, err = w.held.Held(ctx, "three")
	require.NoError(t, err)
	assert.Equal(t, on.SignIn, read.AddFor)
	require.NoError(t, w.sessions.Delete(ctx, "here"))
	_, err = w.held.Held(ctx, "three")
	require.ErrorIs(t, err, authn.ErrHeldSignInNotFound)
}

// TestSignInGrantStore_KeepsWhatRevokesSealed: it is read on the sign-in it
// came with alone, opens in no other's row, and goes with its time.
func TestSignInGrantStore_KeepsWhatRevokesSealed(t *testing.T) {
	w := newWays(t)
	ctx := t.Context()
	_, sealer := keyEncryptionKey(t)
	grants := authnpg.NewSignInGrantStore(w.pool, sealer)
	on, other := w.signInAs(t, w.ada, authn.SignInApple, "here"), w.signInAs(t, w.ada, authn.SignInApple, "there")
	require.NoError(t, grants.Keep(ctx, "here", "apples-token"))
	got, err := grants.Grant(ctx, on.SignIn)
	require.NoError(t, err)
	assert.Equal(t, "apples-token", got)
	_, err = grants.Grant(ctx, other.SignIn)
	require.ErrorIs(t, err, authn.ErrSignInGrantNotFound)
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM sign_in_grants WHERE position('apples-token'::bytea IN sealed_token) > 0`))

	execSQL(t, w.pool, `UPDATE sign_in_grants SET session_id = $1`, other.SignIn)
	_, err = grants.Grant(ctx, other.SignIn)
	require.Error(t, err)
	assert.False(t, errors.Is(err, authn.ErrSignInGrantNotFound))

	execSQL(t, w.pool, `UPDATE sign_in_grants SET expires_at = now()`)
	_, err = grants.Grant(ctx, other.SignIn)
	require.ErrorIs(t, err, authn.ErrSignInGrantNotFound)
	require.NoError(t, authnpg.PruneLapsed(ctx, w.pool))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM sign_in_grants`))
}

// TestMigration000247_KeepsTheAddressOfAnAccount: the address an account
// kept is its way's after, and the account's again on the way down, where
// one more way is kept.
func TestMigration000247_KeepsTheAddressOfAnAccount(t *testing.T) {
	databaseURL := isolatedSchema(t, pool(t), "migrate_000247")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(247))
	require.NoError(t, m.Steps(-1))
	p, err := pgxpool.New(t.Context(), databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	hash := addressHash(t, "ada@example.com")
	way := `INSERT INTO user_sign_ins (kind, value_hash, user_grn, created_at) VALUES ($1, sha256($1::text::bytea), 'ada', now())`
	execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ('ada', 'Ada', now(), now())`)
	execSQL(t, p, way, "google")
	execSQL(t, p, `INSERT INTO sign_in_addresses (user_grn, address_hash, recorded_at) VALUES ('ada', $1, now())`, hash[:])

	require.NoError(t, m.Migrate(247))
	const kept = `SELECT count(*) FROM user_sign_ins WHERE kind = 'google' AND address_hash = $1`
	assert.Equal(t, 1, countRows(t, p, kept, hash[:]))
	execSQL(t, p, way, "apple")
	later := addressHash(t, "ada@later.example")
	execSQL(t, p, `UPDATE user_sign_ins SET address_hash = $1 WHERE kind = 'google'`, later[:])
	const change = `INSERT INTO audit_account_events (subject_grn, change, sign_in_kind) VALUES ($1, 'sign_in_added', $2)`
	ada := grnOf("user", "ada")
	execSQL(t, p, change, ada.String(), "apple")

	require.NoError(t, m.Steps(-1))
	assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM user_sign_ins`))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM sign_in_addresses WHERE address_hash = $1`, later[:]))
	require.NoError(t, m.Migrate(247))
	assert.Equal(t, 1, countRows(t, p, kept, later[:]))
	// The way down left the change without its kind, so it tells nothing.
	execSQL(t, p, change, ada.String(), "google")
	told, err := authnpg.NewSignInStore(p).Changes(t.Context(), ada)
	require.NoError(t, err)
	require.Len(t, told, 1)
	assert.Equal(t, authn.SignInGoogle, told[0].Kind)
}
