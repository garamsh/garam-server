// Package postgres implements the sign-in domain's stores against
// PostgreSQL via jackc/pgx (ADR-0069): sessions, login states,
// password credentials and attempts, and device authorizations. The
// package holds more than one store, so each is named for what it
// stores.
package postgres

import (
	"context"
	"math/rand/v2"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/authn/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// SessionStore implements SessionStore against PostgreSQL.
// Only token hashes are persisted; the raw bearer token never touches
// the database.
type SessionStore struct {
	pool *pgxpool.Pool
	q    *db.Queries
	// native is the registered native clients' ids, the names a
	// session refreshed without a key never carries (ADR-0370).
	native []string
}

// WithNativeClients answers the store that refuses, on the key-less
// refresh, a session named for one of the native client ids: a native
// client's session made before it was bound to a key is signed out,
// not refreshed as the CLI's.
func (s *SessionStore) WithNativeClients(ids []string) *SessionStore {
	return &SessionStore{pool: s.pool, q: s.q, native: append([]string{}, ids...)}
}

// Compile-time check that SessionStore satisfies SessionStore.
var _ authn.SessionStore = (*SessionStore)(nil)

// NewSessionStore constructs a Postgres-backed SessionStore.
func NewSessionStore(pool *pgxpool.Pool) *SessionStore {
	return &SessionStore{pool: pool, q: db.New(pool), native: []string{}}
}

// Create persists a new session for the raw token, and deletes the
// sessions that have expired.
func (s *SessionStore) Create(ctx context.Context, token string, sess *authn.Session) error {
	return createSession(ctx, s.q, token, sess)
}

func createSession(ctx context.Context, q *db.Queries, token string, sess *authn.Session) error {
	made, err := q.CreateSession(ctx, db.CreateSessionParams{
		TokenHash:  authn.HashToken(token),
		UserGrn:    sess.User.String(),
		CreatedAt:  pgxtype.Timestamptz(sess.CreatedAt),
		ExpiresAt:  pgxtype.Timestamptz(sess.ExpiresAt),
		SignedInBy: signedInBy(sess.SignedInBy),
	})
	return ofWay(made, err, "create session")
}

// signedInBy is the way a session came by as its row keeps it.
func signedInBy(kind authn.SignInKind) pgtype.Text {
	return pgtype.Text{String: string(kind), Valid: kind != ""}
}

// ofWay answers what storing a session of a way did: nothing was stored
// where the way was taken off the account since it was proven.
func ofWay(made int64, err error, op string) error {
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	if made == 0 {
		return authn.ErrSignInNotFound
	}
	return nil
}

// CreateByPassword implements authn.SessionStore.
func (s *SessionStore) CreateByPassword(ctx context.Context, token string, sess *authn.Session, held authn.Verifier) error {
	made, err := s.q.CreateSessionByPassword(ctx, db.CreateSessionByPasswordParams{
		TokenHash:  authn.HashToken(token),
		UserGrn:    sess.User.String(),
		Held:       string(held),
		CreatedAt:  pgxtype.Timestamptz(sess.CreatedAt),
		ExpiresAt:  pgxtype.Timestamptz(sess.ExpiresAt),
		SignedInBy: string(sess.SignedInBy),
	})
	if err != nil {
		return pgxerr.Classify(err, "create session by password", nil, nil)
	}
	if made == 0 {
		return authn.ErrPasswordRejected
	}
	return nil
}

// CreateDevice implements authn.SessionStore.
func (s *SessionStore) CreateDevice(ctx context.Context, user grn.GRN, d authn.DeviceOpening) error {
	return createOpening(ctx, s.q, authn.Opening{User: user, Device: &d})
}

// CreateDeviceByPassword implements authn.SessionStore.
func (s *SessionStore) CreateDeviceByPassword(ctx context.Context, user grn.GRN, d authn.DeviceOpening,
	held authn.Verifier) error {
	made, err := s.q.CreateDeviceSessionByPassword(ctx, db.CreateDeviceSessionByPasswordParams{
		TokenHash:        authn.HashToken(d.Tokens.Access),
		UserGrn:          user.String(),
		Held:             string(held),
		CreatedAt:        pgxtype.Timestamptz(time.Now().UTC()),
		ExpiresAt:        pgxtype.Timestamptz(d.Tokens.AccessExpiresAt),
		RefreshHash:      pgtype.Text{String: authn.HashToken(d.Tokens.Refresh), Valid: true},
		RefreshExpiresAt: pgxtype.Timestamptz(d.Tokens.RefreshExpiresAt),
		Name:             pgtype.Text{String: d.Client, Valid: true},
		CnfJkt:           pgtype.Text{String: d.Key, Valid: true},
		DeviceName:       pgtype.Text{String: d.Name, Valid: d.Name != ""},
		SignedInBy:       string(d.SignedInBy),
	})
	if err != nil {
		return pgxerr.Classify(err, "create device session by password", nil, nil)
	}
	if made == 0 {
		return authn.ErrPasswordRejected
	}
	return nil
}

// createOpening stores the session of open with q.
func createOpening(ctx context.Context, q *db.Queries, open authn.Opening) error {
	if d := open.Device; d != nil {
		return createDeviceSession(ctx, q, open.User, *d, time.Now().UTC())
	}
	return createSession(ctx, q, open.Browser.Token, open.Browser.Session)
}

func createDeviceSession(ctx context.Context, q *db.Queries, user grn.GRN, d authn.DeviceOpening,
	signedIn time.Time) error {
	made, err := q.CreateDeviceSession(ctx, db.CreateDeviceSessionParams{
		TokenHash:        authn.HashToken(d.Tokens.Access),
		UserGrn:          user.String(),
		CreatedAt:        pgxtype.Timestamptz(time.Now().UTC()),
		ExpiresAt:        pgxtype.Timestamptz(d.Tokens.AccessExpiresAt),
		RefreshHash:      pgtype.Text{String: authn.HashToken(d.Tokens.Refresh), Valid: true},
		RefreshExpiresAt: pgxtype.Timestamptz(d.Tokens.RefreshExpiresAt),
		Name:             pgtype.Text{String: d.Client, Valid: true},
		CnfJkt:           pgtype.Text{String: d.Key, Valid: true},
		DeviceName:       pgtype.Text{String: d.Name, Valid: d.Name != ""},
		AuthenticatedAt:  pgxtype.Timestamptz(signedIn),
		SignedInBy:       signedInBy(d.SignedInBy),
	})
	return ofWay(made, err, "open device session")
}

// Get returns the live session for the raw token, or
// ErrSessionNotFound.
func (s *SessionStore) Get(ctx context.Context, token string) (*authn.Session, error) {
	return s.getOpen(ctx, token, false)
}

// GetWithChat implements authn.SessionStore.
func (s *SessionStore) GetWithChat(ctx context.Context, token string) (*authn.Session, error) {
	return s.getOpen(ctx, token, true)
}

func (s *SessionStore) getOpen(ctx context.Context, token string, chat bool) (*authn.Session, error) {
	sess, closing, err := s.get(ctx, token, chat)
	if err == nil && closing {
		return nil, user.ErrAccountClosing
	}
	return sess, err
}

// GetClosing implements authn.SessionStore.
func (s *SessionStore) GetClosing(ctx context.Context, token string) (*authn.Session, error) {
	sess, _, err := s.get(ctx, token, false)
	return sess, err
}

// get answers the live session of token and whether its account is being
// deleted.
func (s *SessionStore) get(ctx context.Context, token string, chat bool) (*authn.Session, bool, error) {
	row, err := s.q.GetSession(ctx, db.GetSessionParams{TokenHash: authn.HashToken(token), Chat: chat})
	if err != nil {
		return nil, false, pgxerr.Classify(err, "get session", authn.ErrSessionNotFound, nil)
	}
	sess, err := rowToSession(row.Session)
	if err != nil {
		return nil, false, err
	}
	sess.SignedInAt, sess.SignedInBy = row.SignedInAt.Time, authn.SignInKind(row.CameBy)
	return sess, row.Closing, nil
}

// GetByID answers the live session whose row id is id, or
// ErrSessionNotFound where there is none: an id that does not parse,
// a row revoked, a row expired. The issuer's introspection reads
// whether a token's session still lives by it (ADR-0141).
func (s *SessionStore) GetByID(ctx context.Context, id string) (*authn.Session, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return nil, authn.ErrSessionNotFound
	}
	row, err := s.q.GetSessionByID(ctx, pgtype.UUID{Bytes: parsed, Valid: true})
	if err != nil {
		return nil, pgxerr.Classify(err, "get session by id", authn.ErrSessionNotFound, nil)
	}
	if row.Closing {
		return nil, user.ErrAccountClosing
	}
	sess, err := rowToSession(row.Session)
	if err != nil {
		return nil, err
	}
	sess.SignedInAt, sess.SignedInBy = row.SignedInAt.Time, authn.SignInKind(row.CameBy)
	return sess, nil
}

// rowToSession converts a stored session. A user GRN that no longer
// parses is the database's fault, hence internal.
func rowToSession(row db.Session) (*authn.Session, error) {
	g, err := grn.Parse(row.UserGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "session row user grn", errorx.KindInternal)
	}
	signIn := row.ID
	if row.SignedInFrom.Valid {
		signIn = row.SignedInFrom
	}
	return &authn.Session{User: g, CreatedAt: row.CreatedAt.Time, ExpiresAt: row.ExpiresAt.Time,
		ID: uuid.UUID(row.ID.Bytes).String(), SignIn: uuid.UUID(signIn.Bytes).String(), Kind: authn.SessionKind(row.Kind), Name: row.Name.String,
		RefreshExpiresAt: row.RefreshExpiresAt.Time, Key: row.CnfJkt.String, DeviceName: row.DeviceName.String,
		LastUsedAt: row.LastUsedAt.Time}, nil
}

// RefreshDevice spends a device session's refresh token for next, for
// the key the session is bound to. As Refresh, the update is the whole
// decision, and it names the key, so a refresh token presented with
// another key's proof updates no row.
func (s *SessionStore) RefreshDevice(ctx context.Context, refresh, client, key string, next authn.CLITokens) (*authn.Session, error) {
	row, err := s.q.RefreshDeviceSession(ctx, db.RefreshDeviceSessionParams{
		TokenHash:        authn.HashToken(next.Access),
		ExpiresAt:        pgxtype.Timestamptz(next.AccessExpiresAt),
		NextRefreshHash:  pgtype.Text{String: authn.HashToken(next.Refresh), Valid: true},
		RefreshExpiresAt: pgxtype.Timestamptz(next.RefreshExpiresAt),
		RefreshHash:      pgtype.Text{String: authn.HashToken(refresh), Valid: true},
		CnfJkt:           pgtype.Text{String: key, Valid: true},
		Name:             pgtype.Text{String: client, Valid: true},
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "refresh device session", authn.ErrRefreshTokenNotLive, nil)
	}
	return rowToSession(row)
}

// Refresh spends a live CLI session's refresh token for next. The
// update is the whole decision: two refreshes racing on one token, one
// row updated, so only one of them is answered the session.
func (s *SessionStore) Refresh(ctx context.Context, refresh string, next authn.CLITokens) (*authn.Session, error) {
	row, err := s.q.RefreshCLISession(ctx, db.RefreshCLISessionParams{
		TokenHash:        authn.HashToken(next.Access),
		ExpiresAt:        pgxtype.Timestamptz(next.AccessExpiresAt),
		NextRefreshHash:  pgtype.Text{String: authn.HashToken(next.Refresh), Valid: true},
		RefreshExpiresAt: pgxtype.Timestamptz(next.RefreshExpiresAt),
		RefreshHash:      pgtype.Text{String: authn.HashToken(refresh), Valid: true},
		NativeClients:    s.native,
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "refresh cli session", authn.ErrRefreshTokenNotLive, nil)
	}
	return rowToSession(row)
}

// List answers the user's sessions anything is still live in.
func (s *SessionStore) List(ctx context.Context, user grn.GRN) ([]*authn.Session, error) {
	rows, err := s.q.ListUserSessions(ctx, user.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "list sessions", nil, nil)
	}
	out := make([]*authn.Session, 0, len(rows))
	for _, row := range rows {
		sess, err := rowToSession(row)
		if err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, nil
}

// Revoke deletes the user's session id. An id that does not parse is
// one the user holds no session by.
func (s *SessionStore) Revoke(ctx context.Context, user grn.GRN, id string) error {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return authn.ErrSessionNotFound
	}
	var deleted int64
	err = again(ctx, func() (err error) {
		deleted, err = s.q.RevokeUserSession(ctx, db.RevokeUserSessionParams{
			UserGrn: user.String(), ID: pgtype.UUID{Bytes: parsed, Valid: true},
		})
		return err
	})
	if err != nil {
		return pgxerr.Classify(err, "revoke session", nil, nil)
	}
	if deleted == 0 {
		return authn.ErrSessionNotFound
	}
	return nil
}

// Delete ends the sign-in the raw token's session belongs to. Deleting
// an unknown token is not an error so logout is idempotent.
func (s *SessionStore) Delete(ctx context.Context, token string) error {
	err := again(ctx, func() error { return s.q.DeleteSession(ctx, authn.HashToken(token)) })
	return pgxerr.Classify(err, "delete session", nil, nil)
}

// MakeChatSignOut implements authn.SessionStore.
func (s *SessionStore) MakeChatSignOut(ctx context.Context, token, value string) (bool, error) {
	if err := s.q.PruneChatSignOuts(ctx); err != nil {
		return false, pgxerr.Classify(err, "prune chat sign-outs", nil, nil)
	}
	var made int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockChatSessionsOfSignIn(ctx, authn.HashToken(token)); err != nil {
			return err
		}
		var err error
		made, err = q.MakeChatSignOut(ctx, db.MakeChatSignOutParams{
			ValueHash:  authn.HashToken(value),
			TtlSeconds: authn.ChatSignOutTTL.Seconds(),
			TokenHash:  authn.HashToken(token),
			Most:       authn.ChatSignOutsPerSession,
		})
		return err
	})
	if err != nil {
		return false, pgxerr.Classify(err, "make chat sign-out", nil, nil)
	}
	return made > 0, nil
}

// SpendChatSignOut implements authn.SessionStore.
func (s *SessionStore) SpendChatSignOut(ctx context.Context, token, value string) error {
	spent, err := s.q.SpendChatSignOut(ctx, db.SpendChatSignOutParams{
		ValueHash:   authn.HashToken(value),
		SessionHash: authn.HashToken(token),
	})
	if err != nil {
		return pgxerr.Classify(err, "spend chat sign-out", nil, nil)
	}
	if spent == 0 {
		return authn.ErrChatSignOutNotLive
	}
	return nil
}

// deadlockTries is how often what ends sessions is run before a deadlock
// is answered. Ending a session takes the rows of what its device had,
// which another write of the person's can hold.
const deadlockTries = 3

// A run waits at least retryAfter and less than retryBy before the next,
// so that the write it deadlocked with takes its rows first. Run at once,
// it takes the session's row again before that write is awake.
const (
	retryAfter = 20 * time.Millisecond
	retryBy    = 50 * time.Millisecond
)

// again runs fn, one statement or one transaction, until it is not the
// one postgres ended to break a deadlock, or ctx ends.
func again(ctx context.Context, fn func() error) error {
	err := fn()
	for try := 1; try < deadlockTries && pgxerr.IsDeadlock(err); try++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(retryAfter + rand.N(retryBy-retryAfter)):
		}
		err = fn()
	}
	return err
}

// OAuthStateStore implements OAuthStateStore against
// PostgreSQL. Only state hashes are persisted; the state the browser
// carries never touches the database.
type OAuthStateStore struct {
	q *db.Queries
}

// Compile-time check that OAuthStateStore satisfies
// OAuthStateStore.
var _ authn.OAuthStateStore = (*OAuthStateStore)(nil)

// NewOAuthStateStore constructs a Postgres-backed
// OAuthStateStore.
func NewOAuthStateStore(pool *pgxpool.Pool) *OAuthStateStore {
	return &OAuthStateStore{q: db.New(pool)}
}

// Issue records state as live for ttl, or returns
// ErrOAuthStateRateLimited when MaxLiveOAuthStates are already live.
// The statement decides: it inserts nothing past the bound, so the
// rows it reports are the whole answer.
func (s *OAuthStateStore) Issue(ctx context.Context, state string, ttl time.Duration, asked authn.LoginAsked) error {
	var addFor pgtype.UUID
	if asked.AddFor != "" {
		var err error
		if addFor, err = signInID(asked.AddFor); err != nil {
			return err
		}
	}
	issued, err := s.q.IssueOAuthState(ctx, db.IssueOAuthStateParams{
		StateHash:    authn.HashToken(state),
		ExpiresAt:    pgxtype.Timestamptz(time.Now().UTC().Add(ttl)),
		ReturnPath:   pgtype.Text{String: asked.ReturnPath, Valid: asked.ReturnPath != ""},
		AgeConfirmed: asked.AgeConfirmed,
		AddFor:       addFor,
		MaxLive:      authn.MaxLiveOAuthStates,
	})
	if err != nil {
		return pgxerr.Classify(err, "issue oauth state", nil, nil)
	}
	if issued == 0 {
		return authn.ErrOAuthStateRateLimited
	}
	return nil
}

// Asked answers what a live state was issued with, or returns
// ErrOAuthStateNotLive.
func (s *OAuthStateStore) Asked(ctx context.Context, state string) (authn.LoginAsked, error) {
	row, err := s.q.ReadOAuthState(ctx, authn.HashToken(state))
	if err != nil {
		return authn.LoginAsked{}, pgxerr.Classify(err, "read oauth state", authn.ErrOAuthStateNotLive, nil)
	}
	return loginAsked(row.ReturnPath, row.AgeConfirmed, row.AddFor), nil
}

// Consume spends a live state and answers what it was issued with, or
// returns ErrOAuthStateNotLive. The delete is the whole decision: two
// callbacks racing on one state, one row deleted, so only one of them
// is told it spent it.
func (s *OAuthStateStore) Consume(ctx context.Context, state string) (authn.LoginAsked, error) {
	row, err := s.q.ConsumeOAuthState(ctx, authn.HashToken(state))
	if err != nil {
		return authn.LoginAsked{}, pgxerr.Classify(err, "consume oauth state", authn.ErrOAuthStateNotLive, nil)
	}
	return loginAsked(row.ReturnPath, row.AgeConfirmed, row.AddFor), nil
}

func loginAsked(returnPath pgtype.Text, ageConfirmed bool, addFor pgtype.UUID) authn.LoginAsked {
	asked := authn.LoginAsked{ReturnPath: returnPath.String, AgeConfirmed: ageConfirmed}
	if addFor.Valid {
		asked.AddFor = uuid.UUID(addFor.Bytes).String()
	}
	return asked
}

// PasswordCredentialStore implements PasswordCredentialStore
// against PostgreSQL. Only the Argon2id verifier is persisted; the
// password never reaches the database (ADR-0041).
type PasswordCredentialStore struct {
	pool *pgxpool.Pool
	q    *db.Queries
}

// Compile-time check that PasswordCredentialStore satisfies
// PasswordCredentialStore.
var _ authn.PasswordCredentialStore = (*PasswordCredentialStore)(nil)

// NewPasswordCredentialStore constructs a Postgres-backed
// PasswordCredentialStore.
func NewPasswordCredentialStore(pool *pgxpool.Pool) *PasswordCredentialStore {
	return &PasswordCredentialStore{pool: pool, q: db.New(pool)}
}

// Create records the first verifier for a user.
func (s *PasswordCredentialStore) Create(ctx context.Context, userGRN grn.GRN, v authn.Verifier) error {
	now := pgxtype.Timestamptz(time.Now().UTC())
	err := s.q.CreatePasswordCredential(ctx, db.CreatePasswordCredentialParams{
		UserGrn:   userGRN.String(),
		Verifier:  string(v),
		CreatedAt: now,
		UpdatedAt: now,
	})
	return pgxerr.Classify(err, "create password credential", nil, nil)
}

// Get returns the user's verifier, or ErrPasswordCredentialNotFound.
func (s *PasswordCredentialStore) Get(ctx context.Context, userGRN grn.GRN) (authn.Verifier, error) {
	v, err := s.q.GetPasswordCredential(ctx, userGRN.String())
	if err != nil {
		return "", pgxerr.Classify(err, "get password credential", authn.ErrPasswordCredentialNotFound, nil)
	}
	return authn.Verifier(v), nil
}

// Replace writes fresh over held, which is how a sign-in under
// parameters other than the current policy re-hashes.
func (s *PasswordCredentialStore) Replace(ctx context.Context, userGRN grn.GRN, held, fresh authn.Verifier) error {
	replaced, err := s.q.ReplacePasswordVerifier(ctx, db.ReplacePasswordVerifierParams{
		UserGrn:   userGRN.String(),
		Held:      string(held),
		Verifier:  string(fresh),
		UpdatedAt: pgxtype.Timestamptz(time.Now().UTC()),
	})
	if err == nil && replaced == 0 {
		return authn.ErrPasswordRejected
	}
	return pgxerr.Classify(err, "replace password verifier", nil, nil)
}

// Change writes fresh over held, ends the user's other sign-ins and
// records the change in one statement, once it holds the password, so
// that a sign-in by the old one that was being made is among those ended.
func (s *PasswordCredentialStore) Change(ctx context.Context, userGRN grn.GRN, held, fresh authn.Verifier, keep string) error {
	id, err := uuid.Parse(keep)
	if err != nil {
		return authn.ErrSessionNotFound
	}
	err = again(ctx, func() error { return s.change(ctx, userGRN, id, held, fresh) })
	return pgxerr.Classify(err, "change password", nil, nil)
}

// change is one try of a password change. A postgres error is answered
// as it is, so that a deadlock is told from the rest.
func (s *PasswordCredentialStore) change(ctx context.Context, userGRN grn.GRN, id uuid.UUID, held, fresh authn.Verifier) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	q := s.q.WithTx(tx)
	if err := q.LockPassword(ctx, userGRN.String()); err != nil {
		return err
	}
	changed, err := q.ChangePassword(ctx, db.ChangePasswordParams{
		UserGrn:  userGRN.String(),
		Held:     string(held),
		Verifier: string(fresh),
		Keep:     pgtype.UUID{Bytes: id, Valid: true},
	})
	if err != nil {
		return err
	}
	if changed == 0 {
		return authn.ErrPasswordRejected
	}
	return tx.Commit(ctx)
}

// attemptLockWait is how long an attempt waits for those recorded at the
// same time, holding a connection, before it is answered
// authn.ErrAttemptsBusy.
const attemptLockWait = "2s"

// attemptKind is how one kind of attempt is recorded. name is what those
// counted together are locked by.
type attemptKind struct {
	name    string
	hasRoom func(*db.Queries) (bool, error)
	prune   func(*db.Queries) error
	insert  func(*db.Queries) error
}

// recordAttempt records an attempt where its bounds have room, and
// answers whether they had. They are asked twice: first without the
// lock and writing nothing, so that a caller past a bound is refused
// without waiting for anybody, and then under it, one attempt after
// another, so that those recorded at once do not pass a bound together.
// The bounds hold across every replica.
func recordAttempt(ctx context.Context, pool *pgxpool.Pool, k attemptKind) (bool, error) {
	action := "record " + k.name + " attempt"
	if room, err := k.hasRoom(db.New(pool)); err != nil || !room {
		return false, pgxerr.Classify(err, action, nil, nil)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, errorx.Wrap(err, "begin", errorx.KindUnavailable)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)
	if err := q.BoundLockWait(ctx, attemptLockWait); err != nil {
		return false, pgxerr.Classify(err, action, nil, nil)
	}
	if err := q.LockAttempts(ctx, k.name); err != nil {
		if pgxerr.IsLockTimeout(err) {
			return false, authn.ErrAttemptsBusy
		}
		return false, pgxerr.Classify(err, action, nil, nil)
	}
	if err := k.prune(q); err != nil {
		return false, pgxerr.Classify(err, action, nil, nil)
	}
	if room, err := k.hasRoom(q); err != nil || !room {
		return false, pgxerr.Classify(err, action, nil, nil)
	}
	if err := k.insert(q); err != nil {
		return false, pgxerr.Classify(err, action, nil, nil)
	}
	return true, pgxerr.Classify(tx.Commit(ctx), action, nil, nil)
}

// PasswordAttemptStore implements PasswordAttemptStore against
// PostgreSQL.
type PasswordAttemptStore struct {
	pool *pgxpool.Pool
}

// Compile-time check that PasswordAttemptStore satisfies
// PasswordAttemptStore.
var _ authn.PasswordAttemptStore = (*PasswordAttemptStore)(nil)

// NewPasswordAttemptStore constructs a Postgres-backed
// PasswordAttemptStore.
func NewPasswordAttemptStore(pool *pgxpool.Pool) *PasswordAttemptStore {
	return &PasswordAttemptStore{pool: pool}
}

// Record implements authn.PasswordAttemptStore.
func (s *PasswordAttemptStore) Record(ctx context.Context, a authn.PasswordAttempt) error {
	name := "password"
	if a.Apart() {
		name = "password apart"
	}
	recorded, err := recordAttempt(ctx, s.pool, attemptKind{
		name: name,
		hasRoom: func(q *db.Queries) (bool, error) {
			return q.PasswordAttemptHasRoom(ctx, db.PasswordAttemptHasRoomParams{
				Holder: a.Holder, Name: a.Name, Client: a.Client.Address, Network: a.Client.Network,
				MaxPerHolder:  authn.MaxPasswordAttemptsPerHolder,
				MaxPerName:    a.MaxPerName(),
				MaxPerClient:  authn.MaxPasswordAttemptsPerClient,
				MaxPerNetwork: authn.MaxPasswordAttemptsPerNetwork,
				MaxLive:       authn.MaxLivePasswordAttempts,

				MaxPerNameAndNetwork: authn.MaxPasswordAttemptsPerNameAndNetwork,
			})
		},
		prune: func(q *db.Queries) error { return q.PrunePasswordAttempts(ctx) },
		insert: func(q *db.Queries) error {
			return q.InsertPasswordAttempt(ctx, db.InsertPasswordAttemptParams{
				AttemptID: a.ID, Client: a.Client.Address, Network: a.Client.Network, Holder: a.Holder, Name: a.Name,
				ExpiresAt: pgxtype.Timestamptz(time.Now().UTC().Add(authn.PasswordAttemptWindow)),
			})
		},
	})
	if err != nil {
		return err
	}
	if !recorded {
		return authn.ErrPasswordAttemptRateLimited
	}
	return nil
}

// Release frees a recorded attempt's slot. Releasing an unknown attempt
// is not an error: the slot is gone either way.
func (s *PasswordAttemptStore) Release(ctx context.Context, attempt string) error {
	return pgxerr.Classify(db.New(s.pool).ReleasePasswordAttempt(ctx, attempt), "release password attempt", nil, nil)
}

// SignUpAttemptStore implements SignUpAttemptStore against PostgreSQL.
type SignUpAttemptStore struct {
	pool *pgxpool.Pool
}

// Compile-time check that SignUpAttemptStore satisfies
// SignUpAttemptStore.
var _ authn.SignUpAttemptStore = (*SignUpAttemptStore)(nil)

// NewSignUpAttemptStore constructs a Postgres-backed
// SignUpAttemptStore.
func NewSignUpAttemptStore(pool *pgxpool.Pool) *SignUpAttemptStore {
	return &SignUpAttemptStore{pool: pool}
}

// Record implements authn.SignUpAttemptStore.
func (s *SignUpAttemptStore) Record(ctx context.Context, attempt string, client authn.Client) error {
	recorded, err := recordAttempt(ctx, s.pool, attemptKind{
		name: "sign-up",
		hasRoom: func(q *db.Queries) (bool, error) {
			return q.SignUpHasRoom(ctx, db.SignUpHasRoomParams{
				Client: client.Address, Network: client.Network,
				MaxPerClient: authn.MaxSignUpsPerClient, MaxPerNetwork: authn.MaxSignUpsPerNetwork,
				MaxLive: authn.MaxLiveSignUps,
			})
		},
		prune: func(q *db.Queries) error { return q.PruneSignUpAttempts(ctx) },
		insert: func(q *db.Queries) error {
			return q.InsertSignUpAttempt(ctx, db.InsertSignUpAttemptParams{
				AttemptID: attempt, Client: client.Address, Network: client.Network,
				ExpiresAt: pgxtype.Timestamptz(time.Now().UTC().Add(authn.SignUpWindow)),
			})
		},
	})
	if err != nil {
		return err
	}
	if !recorded {
		return authn.ErrSignUpRateLimited
	}
	return nil
}

// DeviceStore implements DeviceStore against PostgreSQL. Only
// the codes' hashes are persisted.
type DeviceStore struct {
	pool *pgxpool.Pool
	q    *db.Queries
}

// Compile-time check that DeviceStore satisfies DeviceStore.
var _ authn.DeviceStore = (*DeviceStore)(nil)

// NewDeviceStore constructs a Postgres-backed DeviceStore.
func NewDeviceStore(pool *pgxpool.Pool) *DeviceStore {
	return &DeviceStore{pool: pool, q: db.New(pool)}
}

// Issue records grant, or returns ErrDeviceRateLimited past the bound.
// The statement decides, so the rows it reports are the whole answer.
func (s *DeviceStore) Issue(ctx context.Context, grant authn.DeviceGrant, clientName string) error {
	code, ok := authn.NormalizeUserCode(grant.UserCode)
	if !ok {
		return errorx.New(errorx.KindInternal, "a drawn user code does not normalize")
	}
	issued, err := s.q.IssueDeviceAuthorization(ctx, db.IssueDeviceAuthorizationParams{
		DeviceCodeHash:  authn.HashToken(grant.DeviceCode),
		UserCodeHash:    authn.HashToken(code),
		IntervalSeconds: int32(authn.DevicePollInterval / time.Second),
		ClientName:      pgtype.Text{String: clientName, Valid: clientName != ""},
		TtlSeconds:      authn.DeviceCodeTTL.Seconds(),
		MaxLive:         authn.MaxLiveDeviceAuthorizations,
	})
	if err != nil {
		return pgxerr.Classify(err, "issue device authorization", nil, nil)
	}
	if issued == 0 {
		return authn.ErrDeviceRateLimited
	}
	return nil
}

// Decide records user's decision on the live, undecided authorization
// userCode names.
func (s *DeviceStore) Decide(ctx context.Context, userCode string, on *authn.Session, approve bool) error {
	code, ok := authn.NormalizeUserCode(userCode)
	if !ok {
		return authn.ErrDeviceCodeNotPending
	}
	decision := "denied"
	if approve {
		decision = "approved"
	}
	decided, err := s.q.DecideDeviceAuthorization(ctx, db.DecideDeviceAuthorizationParams{
		UserCodeHash: authn.HashToken(code),
		Decision:     pgtype.Text{String: decision, Valid: true},
		UserGrn:      pgtype.Text{String: on.User.String(), Valid: true},
		SignedInBy:   signedInBy(on.SignedInBy),
	})
	if err != nil {
		return pgxerr.Classify(err, "decide device authorization", nil, nil)
	}
	if decided == 0 {
		return authn.ErrDeviceCodeNotPending
	}
	return nil
}

// Poll reads the authorization deviceCode names under its row lock, so
// two polls of one code are answered one after the other: only the
// first to find it approved opens a session, and the second finds it
// gone.
func (s *DeviceStore) Poll(ctx context.Context, deviceCode string, tokens authn.CLITokens) (authn.PollResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return authn.PollResult{}, pgxerr.Classify(err, "poll device authorization", nil, nil)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	hash := authn.HashToken(deviceCode)
	row, err := q.LockDeviceAuthorization(ctx, hash)
	if err != nil {
		return authn.PollResult{}, pgxerr.Classify(err, "poll device authorization", authn.ErrDeviceCodeUnknown, nil)
	}
	interval := time.Duration(row.IntervalSeconds) * time.Second
	result := authn.PollResult{Interval: interval}
	switch {
	case row.Expired:
		result.Outcome = authn.PollExpired
	case row.Decision.String == "denied":
		result.Outcome = authn.PollDenied
	case row.Decision.String == "approved":
		sess, err := s.redeem(ctx, q, row, tokens)
		if err != nil {
			return authn.PollResult{}, err
		}
		result.Outcome, result.Session = authn.PollIssued, sess
	case row.TooEarly.Bool:
		result.Outcome, result.Interval = authn.PollSlowDown, interval+authn.DeviceSlowDownStep
	default:
		result.Outcome = authn.PollPending
	}
	if result.Outcome == authn.PollPending || result.Outcome == authn.PollSlowDown {
		if err := q.TouchDeviceAuthorization(ctx, db.TouchDeviceAuthorizationParams{
			DeviceCodeHash: hash, IntervalSeconds: int32(result.Interval / time.Second),
		}); err != nil {
			return authn.PollResult{}, pgxerr.Classify(err, "poll device authorization", nil, nil)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return authn.PollResult{}, pgxerr.Classify(err, "poll device authorization", nil, nil)
	}
	return result, nil
}

// redeem opens the CLI session an approved authorization grants and
// spends the authorization, inside the poll's transaction.
func (s *DeviceStore) redeem(ctx context.Context, q *db.Queries, row db.LockDeviceAuthorizationRow, tokens authn.CLITokens) (*authn.Session, error) {
	user, err := grn.Parse(row.UserGrn.String)
	if err != nil {
		return nil, errorx.Wrap(err, "device authorization user grn", errorx.KindInternal)
	}
	now := time.Now().UTC()
	if err := q.CreateCLISession(ctx, db.CreateCLISessionParams{
		TokenHash:        authn.HashToken(tokens.Access),
		UserGrn:          user.String(),
		CreatedAt:        pgxtype.Timestamptz(now),
		ExpiresAt:        pgxtype.Timestamptz(tokens.AccessExpiresAt),
		RefreshHash:      pgtype.Text{String: authn.HashToken(tokens.Refresh), Valid: true},
		RefreshExpiresAt: pgxtype.Timestamptz(tokens.RefreshExpiresAt),
		Name:             row.ClientName,
		SignedInBy:       row.SignedInBy,
	}); err != nil {
		return nil, pgxerr.Classify(err, "open cli session", nil, nil)
	}
	if err := q.DeleteDeviceAuthorization(ctx, row.DeviceCodeHash); err != nil {
		return nil, pgxerr.Classify(err, "spend device authorization", nil, nil)
	}
	return &authn.Session{User: user, CreatedAt: now, ExpiresAt: tokens.AccessExpiresAt, Kind: authn.SessionCLI,
		Name: row.ClientName.String, RefreshExpiresAt: tokens.RefreshExpiresAt}, nil
}

// AuthorizationCodeStore implements AuthorizationCodeStore against
// PostgreSQL. Only a code's hash is persisted.
type AuthorizationCodeStore struct {
	q *db.Queries
}

// Compile-time check that AuthorizationCodeStore satisfies
// AuthorizationCodeStore.
var _ authn.AuthorizationCodeStore = (*AuthorizationCodeStore)(nil)

// NewAuthorizationCodeStore constructs a Postgres-backed
// AuthorizationCodeStore.
func NewAuthorizationCodeStore(pool *pgxpool.Pool) *AuthorizationCodeStore {
	return &AuthorizationCodeStore{q: db.New(pool)}
}

// Issue records code for the sign-in the raw token's live browser
// session belongs to.
func (s *AuthorizationCodeStore) Issue(ctx context.Context, token, code string, grant authn.AuthorizationCode,
	ttl time.Duration) error {
	issued, err := s.q.IssueAuthorizationCode(ctx, db.IssueAuthorizationCodeParams{
		CodeHash:      authn.HashToken(code),
		ClientID:      grant.ClientID,
		RedirectUri:   grant.RedirectURI,
		CodeChallenge: grant.CodeChallenge,
		Nonce:         grant.Nonce,
		Scope:         grant.Scope,
		ExpiresAt:     pgxtype.Timestamptz(time.Now().Add(ttl)),
		TokenHash:     authn.HashToken(token),
	})
	if err != nil {
		return pgxerr.Classify(err, "issue authorization code", nil, nil)
	}
	if issued == 0 {
		return authn.ErrSessionNotFound
	}
	return nil
}

// Spend deletes a live code and answers it. The statement is the whole
// decision: two token requests racing on one code, one row deleted, so
// only one of them is answered.
func (s *AuthorizationCodeStore) Spend(ctx context.Context, code string) (*authn.SpentCode, error) {
	row, err := s.q.SpendAuthorizationCode(ctx, authn.HashToken(code))
	if err != nil {
		return nil, pgxerr.Classify(err, "spend authorization code", authn.ErrAuthorizationCodeNotLive, nil)
	}
	user, err := grn.Parse(row.UserGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "authorization code user grn", errorx.KindInternal)
	}
	return &authn.SpentCode{
		AuthorizationCode: authn.AuthorizationCode{ClientID: row.ClientID, RedirectURI: row.RedirectUri,
			CodeChallenge: row.CodeChallenge, Nonce: row.Nonce, Scope: row.Scope},
		SignIn:     uuid.UUID(row.SessionID.Bytes).String(),
		User:       user,
		SignedInAt: row.SignedInAt.Time,
		SignedInBy: authn.SignInKind(row.SignedInBy.String),
	}, nil
}

// OpenOfSignIn stores a session of that kind ending with the sign-in.
func (s *AuthorizationCodeStore) OpenOfSignIn(
	ctx context.Context, signIn, token string, kind authn.SessionKind,
) (*authn.Session, error) {
	parsed, err := uuid.Parse(signIn)
	if err != nil {
		return nil, authn.ErrSessionNotFound
	}
	row, err := s.q.OpenSessionOfSignIn(ctx, db.OpenSessionOfSignInParams{
		TokenHash: authn.HashToken(token),
		CreatedAt: pgxtype.Timestamptz(time.Now()),
		SignIn:    pgtype.UUID{Bytes: parsed, Valid: true},
		Kind:      string(kind),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "open session of sign-in", authn.ErrSessionNotFound, nil)
	}
	return rowToSession(row)
}

// OpenDevice stores a device's session of user, bound to key, and
// reads it back for its id.
func (s *AuthorizationCodeStore) OpenDevice(ctx context.Context, user grn.GRN, client, key, deviceName string,
	signedIn time.Time, by authn.SignInKind, tokens authn.CLITokens) (*authn.Session, error) {
	d := authn.DeviceOpening{Client: client, Key: key, Name: deviceName, SignedInBy: by, Tokens: tokens}
	if err := createDeviceSession(ctx, s.q, user, d, signedIn); err != nil {
		return nil, err
	}
	row, err := s.q.GetSession(ctx, db.GetSessionParams{TokenHash: authn.HashToken(tokens.Access)})
	if err != nil {
		return nil, pgxerr.Classify(err, "read device session", authn.ErrSessionNotFound, nil)
	}
	return rowToSession(row.Session)
}
