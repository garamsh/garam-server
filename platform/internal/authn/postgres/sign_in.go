package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/authn/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/mail"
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
	q, params := db.New(s.pool), db.FindSignInParams{
		Kind: string(signIn.Kind), ValueHash: signIn.Hash[:], Former: former(signIn)}
	found, err := q.FindSignIn(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) && params.Former.Valid {
		// Another may have given the account this way meanwhile.
		found, err = q.FindSignIn(ctx, params)
	}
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
	address, relayed := addressColumns(a.Address)
	made, err := q.CreateSignIn(ctx, db.CreateSignInParams{
		Kind: string(a.SignIn.Kind), ValueHash: a.SignIn.Hash[:], UserGrn: g, Former: former(a.SignIn),
		AddressHash: address, AddressRelayed: relayed})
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
	return nil
}

// RecordAddress implements authn.SignInStore.
func (s *SignInStore) RecordAddress(ctx context.Context, signIn authn.SignIn, address *authn.VerifiedAddress) error {
	hash, relayed := addressColumns(address)
	return pgxerr.Classify(db.New(s.pool).RecordSignInAddress(ctx, db.RecordSignInAddressParams{
		Kind: string(signIn.Kind), ValueHash: signIn.Hash[:], AddressHash: hash, AddressRelayed: relayed,
	}), "record sign-in address", nil, nil)
}

// KindsOf implements authn.SignInStore.
func (s *SignInStore) KindsOf(ctx context.Context, address mail.Hash) ([]authn.SignInKind, error) {
	rows, err := db.New(s.pool).KindsOfAddress(ctx, address[:])
	if err != nil {
		return nil, pgxerr.Classify(err, "find the accounts of an address", nil, nil)
	}
	kinds := make([]authn.SignInKind, len(rows))
	for i, row := range rows {
		kinds[i] = authn.SignInKind(row)
	}
	return kinds, nil
}

// HasAddress implements authn.SignInStore.
func (s *SignInStore) HasAddress(ctx context.Context, who grn.GRN, address mail.Hash) (bool, error) {
	has, err := db.New(s.pool).HasAddress(ctx, db.HasAddressParams{UserGrn: who.String(), AddressHash: address[:]})
	return has, pgxerr.Classify(err, "read an account's address", nil, nil)
}

func former(signIn authn.SignIn) pgtype.Text {
	return pgtype.Text{String: signIn.Former.String(), Valid: signIn.Former != grn.GRN{}}
}
