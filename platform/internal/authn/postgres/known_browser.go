package postgres

import (
	"context"
	"crypto/sha256"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/authn/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
)

// KnownBrowserStore implements authn.KnownBrowserStore against
// PostgreSQL.
type KnownBrowserStore struct {
	q *db.Queries
}

// Compile-time check that KnownBrowserStore satisfies
// authn.KnownBrowserStore.
var _ authn.KnownBrowserStore = (*KnownBrowserStore)(nil)

// NewKnownBrowserStore constructs a Postgres-backed
// authn.KnownBrowserStore.
func NewKnownBrowserStore(pool *pgxpool.Pool) *KnownBrowserStore {
	return &KnownBrowserStore{q: db.New(pool)}
}

// Known implements authn.KnownBrowserStore.
func (s *KnownBrowserStore) Known(ctx context.Context, token string, signIn authn.SignIn) (bool, error) {
	hash := sha256.Sum256([]byte(token))
	known, err := s.q.IsKnownBrowser(ctx, db.IsKnownBrowserParams{
		TokenHash: hash[:], Kind: string(signIn.Kind), ValueHash: signIn.Hash[:],
		Since: pgxtype.Timestamptz(time.Now().Add(-authn.KnownBrowserTTL)),
	})
	return known, pgxerr.Classify(err, "read known browser", nil, nil)
}

// Keep implements authn.KnownBrowserStore.
func (s *KnownBrowserStore) Keep(ctx context.Context, token string, signIn authn.SignIn) error {
	if err := s.q.PruneKnownBrowsers(ctx, pgxtype.Timestamptz(time.Now().Add(-authn.KnownBrowserTTL))); err != nil {
		return pgxerr.Classify(err, "prune known browsers", nil, nil)
	}
	hash := sha256.Sum256([]byte(token))
	return pgxerr.Classify(s.q.KeepKnownBrowser(ctx, db.KeepKnownBrowserParams{
		TokenHash: hash[:], Kind: string(signIn.Kind), ValueHash: signIn.Hash[:],
	}), "keep known browser", nil, nil)
}
