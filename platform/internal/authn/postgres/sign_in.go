package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/authn/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// SignInStore implements authn.SignInStore against PostgreSQL.
type SignInStore struct {
	pool *pgxpool.Pool
}

// Compile-time check that SignInStore satisfies authn.SignInStore.
var _ authn.SignInStore = (*SignInStore)(nil)

// NewSignInStore constructs a Postgres-backed authn.SignInStore.
func NewSignInStore(pool *pgxpool.Pool) *SignInStore { return &SignInStore{pool: pool} }

// Find implements authn.SignInStore.
func (s *SignInStore) Find(ctx context.Context, signIn authn.SignIn) (grn.GRN, error) {
	found, err := db.New(s.pool).FindSignIn(ctx, db.FindSignInParams{
		Kind: string(signIn.Kind), ValueHash: signIn.Hash[:], Former: former(signIn)})
	if err != nil {
		return grn.GRN{}, pgxerr.Classify(err, "find sign-in", authn.ErrSignInNotFound, nil)
	}
	g, err := grn.Parse(found)
	return g, errorx.Wrap(err, "sign-in row user grn", errorx.KindInternal)
}

// CreateAccount implements authn.SignInStore.
func (s *SignInStore) CreateAccount(ctx context.Context, a authn.Account) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return pgxerr.Classify(err, "create account", nil, nil)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := InsertAccount(ctx, tx, a); err != nil {
		return err
	}
	return pgxerr.Classify(tx.Commit(ctx), "create account", nil, nil)
}

// InsertAccount writes a in tx, for a caller whose transaction writes
// more than the account.
func InsertAccount(ctx context.Context, tx pgx.Tx, a authn.Account) error {
	if err := userpg.Insert(ctx, tx, a.User); err != nil {
		return err
	}
	q, g := db.New(tx), a.User.GRN.String()
	made, err := q.CreateSignIn(ctx, db.CreateSignInParams{
		Kind: string(a.SignIn.Kind), ValueHash: a.SignIn.Hash[:], UserGrn: g, Former: former(a.SignIn)})
	if err != nil {
		return pgxerr.Classify(err, "create sign-in", nil, nil)
	}
	if made == 0 {
		return authn.ErrSignInTaken
	}
	if a.Verifier != "" {
		at := pgxtype.Timestamptz(a.User.CreatedAt)
		if err := q.CreatePasswordCredential(ctx, db.CreatePasswordCredentialParams{
			UserGrn: g, Verifier: string(a.Verifier), CreatedAt: at, UpdatedAt: at,
		}); err != nil {
			return pgxerr.Classify(err, "create password credential", nil, nil)
		}
	}
	if a.Address != nil {
		if err := q.KeepSignInAddress(ctx, db.KeepSignInAddressParams{UserGrn: g, AddressHash: a.Address[:]}); err != nil {
			return pgxerr.Classify(err, "keep sign-in address", nil, nil)
		}
	}
	return nil
}

func former(signIn authn.SignIn) pgtype.Text {
	return pgtype.Text{String: signIn.Former.String(), Valid: signIn.Former != grn.GRN{}}
}
