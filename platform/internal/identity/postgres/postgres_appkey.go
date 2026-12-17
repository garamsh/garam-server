package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/identity/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/grn"
)

// RegisteredApp reads whether an organization owns the app of slug.
func (s *Store) RegisteredApp(ctx context.Context, slug string) (bool, error) {
	registered, err := s.q.RegisteredApp(ctx, slug)
	if err != nil {
		return false, storageError(err, "read registered app")
	}
	return registered, nil
}

// AppKey reads the key of the installation's app that kid names.
func (s *Store) AppKey(ctx context.Context, installation grn.GRN, kid string) (operator.Key, bool, error) {
	row, err := s.q.InstallationAppKey(ctx, db.InstallationAppKeyParams{Grn: installation.String(), Kid: kid})
	if errors.Is(err, pgx.ErrNoRows) {
		return operator.Key{}, false, nil
	}
	if err != nil {
		return operator.Key{}, false, storageError(err, "read app key")
	}
	public, err := app.ParsePublicJWK([]byte(row.PublicJwk))
	if err != nil {
		return operator.Key{}, false, storageError(err, "parse stored app key")
	}
	return operator.Key{ID: row.ID, KID: kid, Algorithm: operator.KeyAlgorithm, Public: public.Public()}, true, nil
}

// AdmitAppKey spends the assertion and records the token in the one
// transaction that holds the installation and the key.
func (s *Store) AdmitAppKey(ctx context.Context, installation grn.GRN, a operator.VerifiedAssertion,
	tokenHash string, ttl time.Duration,
) (time.Time, error) {
	var expires time.Time
	err := s.admit(ctx, installation, a, func(q *db.Queries) (time.Time, error) {
		held, err := q.HoldInstallationKey(ctx, db.HoldInstallationKeyParams{Grn: installation.String(), KeyID: a.KeyID})
		if errors.Is(err, pgx.ErrNoRows) {
			return time.Time{}, operator.ErrClientInvalid
		}
		if err != nil {
			return time.Time{}, storageError(err, "hold installation key")
		}
		now := held.Time.UTC()
		if err := q.SweepInstallationTokens(ctx, installation.String()); err != nil {
			return time.Time{}, storageError(err, "sweep installation tokens")
		}
		// Rolled back with the transaction where the assertion is
		// refused after this.
		if _, err := q.CreateInstallationToken(ctx, db.CreateInstallationTokenParams{
			TokenHash: tokenHash, InstallationGrn: installation.String(), KeyID: a.KeyID,
			IssuedAt: pgtype.Timestamptz{Time: now, Valid: true}, ExpiresAt: pgtype.Timestamptz{Time: now.Add(ttl), Valid: true},
		}); err != nil {
			return time.Time{}, storageError(err, "record installation token")
		}
		expires = now.Add(ttl)
		return now, nil
	})
	if err != nil {
		return time.Time{}, err
	}
	return expires, nil
}

// TokenInstallation resolves a live token's hash.
func (s *Store) TokenInstallation(ctx context.Context, tokenHash string) (grn.GRN, error) {
	raw, err := s.q.TokenInstallation(ctx, tokenHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return grn.GRN{}, app.ErrTokenInvalid
	}
	if err != nil {
		return grn.GRN{}, storageError(err, "resolve installation token")
	}
	g, err := grn.Parse(raw)
	if err != nil {
		return grn.GRN{}, storageError(err, "parse stored installation grn")
	}
	return g, nil
}
