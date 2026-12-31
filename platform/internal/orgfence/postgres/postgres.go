// Package postgres implements orgfence.Store and orgfence.Writes against
// PostgreSQL via jackc/pgx.
package postgres

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/orgfence"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// noteLasts is how long after it was noted a standing can be compared,
// and heldLasts how long after a write the next one of the same request
// may follow. A row of org_marks stays for longer than either once it is
// settled (forgetSettled in internal/policyfeed/postgres).
const (
	noteLasts = 30 * time.Second
	heldLasts = 50 * time.Second
)

// Store implements orgfence.Store and orgfence.Writes.
type Store struct {
	pool *pgxpool.Pool
	// lapses is how long a write of the policy service is waited for.
	lapses time.Duration
}

var (
	_ orgfence.Store  = (*Store)(nil)
	_ orgfence.Writes = (*Store)(nil)
)

// New constructs a Store. A write of the policy service that was not
// answered within lapses is not waited for any longer.
func New(pool *pgxpool.Pool, lapses time.Duration) *Store {
	return &Store{pool: pool, lapses: lapses}
}

// lockOrg is LockPages of internal/org.
const lockOrg = `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`

// readStanding reads it all in one statement, so that what is noted is
// of one moment. A mark that is not in policy_outbox any more was
// carried by a server of before, which does not settle it here.
const readStanding = `
SELECT clock_timestamp(),
	COALESCE((SELECT policy_writes FROM org_fences WHERE org_grn = $1), 0),
	COALESCE((SELECT marks FROM org_fences WHERE org_grn = $1), 0),
	EXISTS (SELECT 1 FROM org_policy_writes WHERE org_grn = $1 AND lapses_at > clock_timestamp()),
	EXISTS (SELECT 1 FROM org_marks m
		JOIN policy_outbox o ON o.entity_type = m.entity_type AND o.entity_id = m.entity_id
			AND o.generation >= m.generation AND o.set_aside_at IS NULL
		WHERE m.org_grn = $1
			AND string_to_array(m.entity_id, ' ') && ARRAY(SELECT org_near($1, $2::text[])))`

// Read implements orgfence.Store.
func (s *Store) Read(ctx context.Context, org grn.GRN, of []grn.GRN) (orgfence.Standing, error) {
	var at orgfence.Standing
	err := s.pool.QueryRow(ctx, readStanding, org.String(), named(of)).
		Scan(&at.At, &at.Writes, &at.Marks, &at.Writing, &at.Behind)
	return at, pgxerr.Classify(err, "read how the organization stands", nil, nil)
}

// readReach reads whom each page and those above it are shared with
// (cowork_reach), in the order they were named.
const readReach = `
SELECT ARRAY(SELECT cowork_reach(p.id) FROM unnest($1::text[]::uuid[]) WITH ORDINALITY AS p(id, at) ORDER BY p.at)`

// Reach implements orgfence.Store.
func (s *Store) Reach(ctx context.Context, pages []uuid.UUID) ([]string, error) {
	var out []string
	err := s.pool.QueryRow(ctx, readReach, texts(pages)).Scan(&out)
	return out, pgxerr.Classify(err, "read whom the pages are shared with", nil, nil)
}

// changedSince reads whether what a Change rests on was changed since
// its standing was noted: by a write of the policy service, which $5
// leaves out for one that takes a right away, by a mark, or by a page
// shared otherwise. A page is shared and moved under the same lock.
const changedSince = `
SELECT clock_timestamp(), COALESCE((SELECT marks FROM org_fences WHERE org_grn = $1), 0),
	clock_timestamp() - $2::timestamptz > $6::interval
	OR ($5 AND COALESCE((SELECT policy_writes FROM org_fences WHERE org_grn = $1), 0) <> $3)
	OR EXISTS (SELECT 1 FROM org_marks m
		WHERE m.org_grn = $1 AND m.number > $4
			AND string_to_array(m.entity_id, ' ') && ARRAY(SELECT org_near($1, $7::text[])))
	OR EXISTS (SELECT 1 FROM unnest($8::text[]::uuid[], $9::text[]) AS p(id, reach)
		WHERE cowork_reach(p.id) <> p.reach)`

// askerChangedSince reads whether a mark was raised on who asks since
// the request's write before.
const askerChangedSince = `
SELECT clock_timestamp(), COALESCE((SELECT marks FROM org_fences WHERE org_grn = $1), 0),
	clock_timestamp() - $2::timestamptz > $4::interval
	OR EXISTS (SELECT 1 FROM org_marks m
		WHERE m.org_grn = $1 AND m.number > $3
			AND string_to_array(m.entity_id, ' ') && array_remove($5::text[], $1))`

// Hold takes the organization's lock in tx, which has no row yet, and
// ends an attempt whose question rests on what was changed since
// (orgfence.Change). Where ctx is of no request that manages an
// organization, it takes the lock alone. A transaction that may be given
// up and run again takes it by Holding.
func Hold(ctx context.Context, tx pgx.Tx, org grn.GRN) error {
	if _, err := tx.Exec(ctx, lockOrg, org.String()); err != nil {
		return pgxerr.Classify(err, "hold the organization", nil, nil)
	}
	c := orgfence.In(ctx)
	if c == nil {
		return nil
	}
	return c.Hold(org, func(further bool) (orgfence.Look, error) {
		var row pgx.Row
		if further {
			row = tx.QueryRow(ctx, askerChangedSince, c.Org.String(), c.Noted.At, c.Noted.Marks, heldLasts, named(c.Askers))
		} else {
			row = tx.QueryRow(ctx, changedSince, c.Org.String(), c.Noted.At, c.Noted.Writes, c.Noted.Marks,
				!c.TakesAway, noteLasts, named(c.Of), texts(c.Pages), append([]string{}, c.Reach...))
		}
		var found orgfence.Look
		err := row.Scan(&found.At, &found.Marks, &found.Changed)
		return found, pgxerr.Classify(err, "read what changed of the organization", nil, nil)
	})
}

// Holding answers Hold of org for a transaction that may be given up and
// run again from its start. Each run is held to the same.
func Holding(org grn.GRN) func(ctx context.Context, tx pgx.Tx) error {
	ran := false
	return func(ctx context.Context, tx pgx.Tx) error {
		if ran {
			orgfence.In(ctx).LetGo()
		}
		ran = true
		return Hold(ctx, tx, org)
	}
}

// BeginHeld begins a transaction whose first act is Hold.
func BeginHeld(ctx context.Context, pool *pgxpool.Pool, org grn.GRN) (pgx.Tx, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, errorx.Wrap(err, "begin", errorx.KindUnavailable)
	}
	if err := Hold(ctx, tx, org); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

// Hold implements orgfence.Store.
func (s *Store) Hold(ctx context.Context, org grn.GRN) error {
	tx, err := BeginHeld(ctx, s.pool, org)
	if err != nil {
		return err
	}
	return pgxerr.Classify(tx.Commit(ctx), "let go of the organization", nil, nil)
}

// Begin implements orgfence.Writes. It counts under the organization's
// lock, so that a change that is being written comes before the policy
// service hears of the write, or is asked about again.
func (s *Store) Begin(ctx context.Context, org grn.GRN) (func(), error) {
	var id string
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, lockOrg, org.String()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO org_fences AS f (org_grn, policy_writes) VALUES ($1, 1)
			ON CONFLICT (org_grn) DO UPDATE SET policy_writes = f.policy_writes + 1`, org.String()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM org_policy_writes WHERE org_grn = $1 AND lapses_at <= clock_timestamp()`,
			org.String()); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO org_policy_writes (org_grn, lapses_at)
			VALUES ($1, clock_timestamp() + $2::interval) RETURNING id::text`, org.String(), s.lapses).Scan(&id)
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "count a write of the policy service", nil, nil)
	}
	return func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if _, err := s.pool.Exec(ctx, `DELETE FROM org_policy_writes WHERE id = $1::uuid`, id); err != nil {
			slog.WarnContext(ctx, "a write of the policy service is waited for until it lapses",
				slog.String("org", org.String()), slog.String("error", err.Error()))
		}
	}, nil
}

// texts are the pages as an array, never null.
func texts(pages []uuid.UUID) []string {
	out := make([]string, 0, len(pages))
	for _, p := range pages {
		out = append(out, p.String())
	}
	return out
}

// named are the GRNs as an array, never null.
func named(of []grn.GRN) []string {
	out := make([]string, 0, len(of))
	for _, g := range of {
		out = append(out, g.String())
	}
	return out
}
