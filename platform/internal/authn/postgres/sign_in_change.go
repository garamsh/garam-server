package postgres

import (
	"context"
	"errors"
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

// The changes audit_account_events records of a way to sign in.
const (
	signInAdded   = "sign_in_added"
	signInRemoved = "sign_in_removed"
)

// List implements authn.SignInStore.
func (s *SignInStore) List(ctx context.Context, who grn.GRN) ([]authn.AccountSignIn, error) {
	rows, err := db.New(s.pool).ListSignIns(ctx, who.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "list sign-ins", nil, nil)
	}
	return accountSignIns(rows), nil
}

func accountSignIns(rows []db.ListSignInsRow) []authn.AccountSignIn {
	out := make([]authn.AccountSignIn, len(rows))
	for i, row := range rows {
		out[i] = authn.AccountSignIn{Kind: authn.SignInKind(row.Kind), AddedAt: row.CreatedAt.Time}
	}
	return out
}

// Add implements authn.SignInStore.
func (s *SignInStore) Add(ctx context.Context, on *authn.Session, a authn.SignInAddition) error {
	return inTx(ctx, s.pool, "add sign-in", func(_ pgx.Tx, q *db.Queries) error {
		if err := lockForChange(ctx, q, on); err != nil {
			return err
		}
		return addSignIn(ctx, q, on.User, a)
	})
}

// Remove implements authn.SignInStore.
func (s *SignInStore) Remove(ctx context.Context, on *authn.Session, kind authn.SignInKind) error {
	// Ending sessions takes what their devices had, as again says.
	return again(ctx, func() error {
		return inTx(ctx, s.pool, "remove sign-in", func(_ pgx.Tx, q *db.Queries) error {
			return removeSignIn(ctx, q, on, kind)
		})
	})
}

func removeSignIn(ctx context.Context, q *db.Queries, on *authn.Session, off authn.SignInKind) error {
	who, kind := on.User.String(), string(off)
	if err := lockForChange(ctx, q, on); err != nil {
		return err
	}
	rows, err := q.ListSignIns(ctx, who)
	if err != nil {
		return err
	}
	if err := authn.CheckRemoval(accountSignIns(rows), on.SignedInBy, off, time.Now()); err != nil {
		return err
	}
	if err := q.DeleteSignIn(ctx, db.DeleteSignInParams{UserGrn: who, Kind: kind}); err != nil {
		return err
	}
	if err := q.DeleteUnusedPassword(ctx, who); err != nil {
		return err
	}
	if err := endOfWay(ctx, q, who, off, pgtype.Timestamptz{}); err != nil {
		return err
	}
	return q.RecordSignInChange(ctx, db.RecordSignInChangeParams{
		SubjectGrn: who, Change: signInRemoved, Kind: kind})
}

// endOfWay ends what who opened by way, or by one that is not known, up to
// until, and all of it where until is not set.
func endOfWay(ctx context.Context, q *db.Queries, who string, way authn.SignInKind, until pgtype.Timestamptz) error {
	if err := q.EndApprovalsOfWay(ctx, db.EndApprovalsOfWayParams{
		UserGrn: pgtype.Text{String: who, Valid: true}, Kind: string(way), Until: until}); err != nil {
		return err
	}
	if err := q.EndSessionsOfWay(ctx, db.EndSessionsOfWayParams{UserGrn: who, Kind: string(way), Until: until}); err != nil {
		return err
	}
	return q.EndPreviews(ctx, db.EndPreviewsParams{UserGrn: who, Until: until})
}

// EndSignIns implements authn.SignInStore.
func (s *SignInStore) EndSignIns(ctx context.Context, signIn authn.SignIn, until time.Time) error {
	return again(ctx, func() error {
		return inTx(ctx, s.pool, "end sign-ins", func(_ pgx.Tx, q *db.Queries) error {
			before, kind := pgxtype.Timestamptz(until), string(signIn.Kind)
			who, err := q.SignInOwner(ctx, db.SignInOwnerParams{Kind: kind, ValueHash: signIn.Hash[:]})
			if err == nil {
				err = endOfWay(ctx, q, who, signIn.Kind, before)
			}
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			// After the sessions, as signing out and an addition take them.
			return q.DropHeldOfWay(ctx, db.DropHeldOfWayParams{Kind: kind, ValueHash: signIn.Hash[:],
				Until: before, TtlSeconds: authn.HeldSignInTTL.Seconds()})
		})
	})
}

// addSignIn is SignInStore.Add in a transaction that holds account by
// lockForChange, and may spend what proved a.
func addSignIn(ctx context.Context, q *db.Queries, account grn.GRN, a authn.SignInAddition) error {
	who, kind := account.String(), string(a.SignIn.Kind)
	address, relayed := addressColumns(a.Address)
	added, err := q.CreateSignIn(ctx, db.CreateSignInParams{Kind: kind, ValueHash: a.SignIn.Hash[:], UserGrn: who,
		Former: former(a.SignIn), AddressHash: address, AddressRelayed: relayed})
	if err != nil {
		return err
	}
	if added == 0 {
		return whyNotAdded(ctx, q, who, a.SignIn)
	}
	if err := settlePassword(ctx, q, who, a); err != nil {
		return err
	}
	return q.RecordSignInChange(ctx, db.RecordSignInChangeParams{
		SubjectGrn: who, Change: signInAdded, Kind: kind})
}

// whyNotAdded tells a way the account has, or has another of the kind of,
// from one that leads to another account.
func whyNotAdded(ctx context.Context, q *db.Queries, who string, signIn authn.SignIn) error {
	owner, err := q.SignInOwner(ctx, db.SignInOwnerParams{Kind: string(signIn.Kind), ValueHash: signIn.Hash[:]})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		ways, err := q.ListSignIns(ctx, who)
		if err != nil {
			return err
		}
		for _, w := range ways {
			if w.Kind == string(signIn.Kind) {
				return authn.ErrWayExists
			}
		}
		// It leads to an account by that account's identifier.
		return authn.ErrWayElsewhere
	case err != nil:
		return err
	case owner == who:
		return authn.ErrWayExists
	default:
		return authn.ErrWayElsewhere
	}
}

// settlePassword gives an account its password with an email way where it
// has none, and refuses one where it has.
func settlePassword(ctx context.Context, q *db.Queries, who string, a authn.SignInAddition) error {
	if a.SignIn.Kind != authn.SignInEmail {
		return nil
	}
	if a.Verifier == "" {
		_, err := q.GetPasswordCredential(ctx, who)
		if errors.Is(err, pgx.ErrNoRows) {
			return authn.ErrPasswordNeeded
		}
		return err
	}
	set, err := q.AddPasswordCredential(ctx, db.AddPasswordCredentialParams{UserGrn: who, Verifier: string(a.Verifier)})
	if err == nil && set == 0 {
		err = authn.ErrPasswordKept
	}
	return err
}

// lockForChange holds the account of on while its ways change, and the
// sign-in on belongs to, so that one signed out meanwhile changes nothing.
// An account that is being deleted is refused.
func lockForChange(ctx context.Context, q *db.Queries, on *authn.Session) error {
	signIn, err := signInID(on.SignIn)
	if err != nil {
		return err
	}
	closing, err := q.LockAccount(ctx, on.User.String())
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return user.ErrUserNotFound
	case err != nil:
		return err
	case closing:
		return user.ErrAccountClosing
	}
	_, err = q.LockSignIn(ctx, signIn)
	if errors.Is(err, pgx.ErrNoRows) {
		return authn.ErrSessionNotFound
	}
	return err
}

// Changes implements authn.SignInStore.
func (s *SignInStore) Changes(ctx context.Context, who grn.GRN) ([]authn.SignInChange, error) {
	rows, err := db.New(s.pool).SignInChanges(ctx, db.SignInChangesParams{
		SubjectGrn: who.String(), WithinSeconds: authn.SignInChangeTold.Seconds()})
	if err != nil {
		return nil, pgxerr.Classify(err, "read sign-in changes", nil, nil)
	}
	out := make([]authn.SignInChange, len(rows))
	for i, row := range rows {
		out[i] = authn.SignInChange{Kind: authn.SignInKind(row.Kind),
			Added: row.Change == signInAdded, At: row.RecordedAt.Time}
	}
	return out, nil
}

// signInID reads the id of a sign-in, which a session that was read from
// its row has.
func signInID(id string) (pgtype.UUID, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return pgtype.UUID{}, authn.ErrSessionNotFound
	}
	return pgtype.UUID{Bytes: parsed, Valid: true}, nil
}

func addressColumns(a *authn.VerifiedAddress) (hash []byte, relayed bool) {
	if a == nil {
		return nil, false
	}
	return a.Hash[:], a.Relayed
}

// inTx runs do in a transaction. What do answers of a domain passes as it
// is, and any other error is classified.
func inTx(ctx context.Context, pool *pgxpool.Pool, op string, do func(pgx.Tx, *db.Queries) error) error {
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return do(tx, db.New(tx)) })
	if errorx.KindOf(err) != errorx.KindUnknown {
		return err
	}
	return pgxerr.Classify(err, op, nil, nil)
}
