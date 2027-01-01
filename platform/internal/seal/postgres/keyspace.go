// Package postgres keeps the space keys, runs transactions that use
// them, and makes the passes over the rows sealed under them: sealing,
// rotating, checking and unsealing. It is the base's, so every package
// that seals a row imports it, and it imports no service: each gives
// the passes the description of its own tables (NewPasses).
package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/outside"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/seal/postgres/db"
)

// KeySpace runs transactions with the space keys.
type KeySpace struct {
	pool *pgxpool.Pool
	keys *seal.Keyring
}

// NewKeySpace constructs a KeySpace over the keys of keyring.
func NewKeySpace(pool *pgxpool.Pool, keyring *seal.Keyring) *KeySpace {
	return &KeySpace{pool: pool, keys: keyring}
}

// Reads answers the keys of one operation that runs outside a
// transaction, which asks the root key as it goes.
func (s *KeySpace) Reads() *Keys { return newKeys(db.New(s.pool), s.keys) }

// Transact runs fn in one transaction. Nothing calls the root key while
// the transaction holds its connection and its locks: where fn needs a
// space key this process has not opened, or one its owner does not have
// yet, the transaction is given up, the key is fetched, and fn runs
// again from the start. What fn leaves outside it is therefore what its
// last run set.
func (s *KeySpace) Transact(ctx context.Context, what string, fn func(t pgx.Tx, keys *Keys) error) error {
	got := map[keyNeed]fetchedKey{}
	for {
		keys := newKeys(nil, s.keys)
		keys.fetched = got
		err := s.attempt(ctx, what, keys, fn)
		if len(keys.missing) == 0 {
			return err
		}
		for _, need := range keys.missing {
			if _, ok := got[need]; !ok {
				got[need] = s.Reads().fetch(ctx, need)
			}
		}
		if err := ctx.Err(); err != nil {
			return pgxerr.Classify(err, what, nil, nil)
		}
	}
}

// attempt is one run of fn, which is committed where it needs no key it
// did not have.
func (s *KeySpace) attempt(ctx context.Context, what string, keys *Keys, fn func(t pgx.Tx, keys *Keys) error) error {
	t, err := s.pool.Begin(ctx)
	if err != nil {
		return pgxerr.Classify(err, "begin "+what, nil, nil)
	}
	defer func() { _ = t.Rollback(ctx) }()
	// Every word a bot may read is sealed, so whoever writes one writes it
	// in such a transaction (ADR-0475 decision 4).
	if writer := outside.Writer(ctx); writer != "" {
		if _, err := t.Exec(ctx, `SELECT set_config('garam.writer', $1, true)`, writer); err != nil {
			return pgxerr.Classify(err, "say who writes in "+what, nil, nil)
		}
	}
	keys.q = db.New(t)
	if err := fn(t, keys); err != nil || len(keys.missing) > 0 {
		return err
	}
	return pgxerr.Classify(t.Commit(ctx), "commit "+what, nil, nil)
}

// WithSpaceKeys runs fn in one transaction with the space keys, for a
// store that seals under them. As in Transact, fn runs again where a
// key had to be fetched first, and the run that needed it is rolled
// back whatever fn answered.
func (s *KeySpace) WithSpaceKeys(ctx context.Context, what string, fn func(t pgx.Tx, keys seal.Keys) error) error {
	return s.Transact(ctx, what, func(t pgx.Tx, keys *Keys) error { return fn(t, keys) })
}

// Scoped answers the keys of scope alone, for a store that seals under
// them.
func (s *KeySpace) Scoped(scope seal.Scope) *ScopedKeys { return &ScopedKeys{space: s, scope: scope} }

// ScopedKeys are the space keys as one scope derives from them.
type ScopedKeys struct {
	space *KeySpace
	scope seal.Scope
}

// WithPages runs fn in one transaction with the scope's keys. As in
// Transact, fn runs again where a key had to be fetched first, and the
// run that needed it is rolled back whatever fn answered.
func (k *ScopedKeys) WithPages(ctx context.Context, what string, fn func(t pgx.Tx, keys seal.PageKeys) error) error {
	return k.space.Transact(ctx, what, func(t pgx.Tx, keys *Keys) error { return fn(t, pageKeys{keys, k.scope}) })
}

// pageKeys are a transaction's keys of one scope.
type pageKeys struct {
	keys  *Keys
	scope seal.Scope
}

func (k pageKeys) Write(ctx context.Context, owner seal.Owner, id string) (*seal.Page, error) {
	key, err := k.keys.Write(ctx, owner)
	if err != nil {
		return nil, err
	}
	return key.Derive(k.scope, id)
}

func (k pageKeys) Version(ctx context.Context, owner seal.Owner, version int32, id string) (*seal.Page, error) {
	key, err := k.keys.Version(ctx, owner, version)
	if err != nil {
		return nil, err
	}
	return key.Derive(k.scope, id)
}
