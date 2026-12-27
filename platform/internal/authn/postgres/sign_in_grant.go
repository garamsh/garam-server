package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/authn/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
)

// Sealer seals a value under a key the process holds, bound to where it
// belongs; a ca.Sealer is one.
type Sealer interface {
	Seal(ctx context.Context, binding, plaintext []byte) ([]byte, error)
	Open(ctx context.Context, binding, sealed []byte) ([]byte, error)
}

// SignInGrantStore implements authn.SignInGrantStore against PostgreSQL.
type SignInGrantStore struct {
	pool   *pgxpool.Pool
	sealer Sealer
}

var _ authn.SignInGrantStore = (*SignInGrantStore)(nil)

// NewSignInGrantStore constructs a Postgres-backed authn.SignInGrantStore
// that seals what it keeps with sealer.
func NewSignInGrantStore(pool *pgxpool.Pool, sealer Sealer) *SignInGrantStore {
	return &SignInGrantStore{pool: pool, sealer: sealer}
}

// grantBinding names the session a grant belongs to by the hash of its
// token, so one moved to another sign-in's row does not open there.
func grantBinding(tokenHash string) []byte { return []byte("sign-in-grant\x00" + tokenHash) }

// Keep implements authn.SignInGrantStore.
func (s *SignInGrantStore) Keep(ctx context.Context, token, grant string) error {
	of := authn.HashToken(token)
	sealed, err := s.sealer.Seal(ctx, grantBinding(of), []byte(grant))
	if err != nil {
		return errorx.Wrap(err, "seal sign-in grant")
	}
	return inTx(ctx, s.pool, "keep sign-in grant", func(_ pgx.Tx, q *db.Queries) error {
		if err := q.PruneSignInGrants(ctx); err != nil {
			return err
		}
		return q.KeepSignInGrant(ctx, db.KeepSignInGrantParams{
			SealedToken: sealed, TtlSeconds: authn.HeldSignInTTL.Seconds(), TokenHash: of})
	})
}

// Grant implements authn.SignInGrantStore.
func (s *SignInGrantStore) Grant(ctx context.Context, signIn string) (string, error) {
	id, err := signInID(signIn)
	if err != nil {
		return "", err
	}
	row, err := db.New(s.pool).GetSignInGrant(ctx, id)
	if err != nil {
		return "", pgxerr.Classify(err, "read sign-in grant", authn.ErrSignInGrantNotFound, nil)
	}
	grant, err := s.sealer.Open(ctx, grantBinding(row.TokenHash), row.SealedToken)
	return string(grant), errorx.Wrap(err, "open sign-in grant")
}
