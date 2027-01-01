package postgres

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// eraseWithin bounds one try of one service.
const eraseWithin = time.Minute

// Erasures asks every service to erase, and keeps what each answered in
// service_erasures.
type Erasures struct {
	pool     *pgxpool.Pool
	services map[string]orgservice.Erasure
	// failed is told of each try that failed.
	failed func(service string, subject grn.GRN, err error)
}

// NewErasures asks the services, by their names.
func NewErasures(pool *pgxpool.Pool, services map[string]orgservice.Erasure, failed func(string, grn.GRN, error)) *Erasures {
	return &Erasures{pool: pool, services: services, failed: failed}
}

func (e *Erasures) names() []string { return slices.Sorted(maps.Keys(e.services)) }

// knowsAll refuses where there are rows of a service this program does
// not know, whose rows it could not erase.
func (e *Erasures) knowsAll(ctx context.Context, db querier) error {
	const op = "look for unknown services"
	var unknown int
	err := db.QueryRow(ctx, `SELECT count(*) FROM service_erasures WHERE NOT (service = ANY($1::text[]))`, e.names()).Scan(&unknown)
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	if unknown > 0 {
		return errorx.New(errorx.KindFailedPrecondition, "a service this program does not know was asked to erase; run the newer release")
	}
	return nil
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Forget takes away the rows of an organization of this name that was
// erased before, as the erasing of one begins.
func (e *Erasures) Forget(ctx context.Context, tx pgx.Tx, subject grn.GRN) error {
	_, err := tx.Exec(ctx, `DELETE FROM service_erasures WHERE subject_grn = $1`, subject.String())
	return pgxerr.Classify(err, "forget what services erased before", nil, nil)
}

// Ask asks every service that has not said done, and answers whether each
// now has. One that fails is told of and asked again by the next Ask.
func (e *Erasures) Ask(ctx context.Context, s orgservice.Subject) (bool, error) {
	const op = "ask services to erase"
	if err := e.knowsAll(ctx, e.pool); err != nil {
		return false, err
	}
	all := true
	for _, name := range e.names() {
		var done bool
		err := e.pool.QueryRow(ctx, `
			INSERT INTO service_erasures (subject_grn, service) VALUES ($1, $2)
			ON CONFLICT (subject_grn, service) DO UPDATE SET service = EXCLUDED.service
			RETURNING done_at IS NOT NULL`, s.GRN.String(), name).Scan(&done)
		if err != nil {
			return false, pgxerr.Classify(err, op, nil, nil)
		}
		if done {
			continue
		}
		try, cancel := context.WithTimeout(ctx, eraseWithin)
		done, err = e.services[name].Erase(try, s)
		cancel()
		if err != nil {
			e.failed(name, s.GRN, err)
		}
		if err != nil || !done {
			all = false
			continue
		}
		if _, err := e.pool.Exec(ctx, `UPDATE service_erasures SET done_at = now() WHERE subject_grn = $1 AND service = $2`,
			s.GRN.String(), name); err != nil {
			return false, pgxerr.Classify(err, op, nil, nil)
		}
	}
	return all, nil
}

// Finish makes sure, in the transaction that ends the erasing, that every
// service is done with s. For a person each declaration runs once more,
// for what was written after the service said done. One that is not done
// has its declaration run here once [orgservice.DeclaredAfter] has passed
// since date, or since the services were first asked where date is zero;
// before that Finish answers [orgservice.ErrStillErasing].
func (e *Erasures) Finish(ctx context.Context, tx pgx.Tx, s orgservice.Subject, date time.Time) error {
	const op = "finish what services erase"
	if err := e.knowsAll(ctx, tx); err != nil {
		return err
	}
	for _, name := range e.names() {
		var done, due bool
		err := tx.QueryRow(ctx, `
			INSERT INTO service_erasures (subject_grn, service) VALUES ($1, $2)
			ON CONFLICT (subject_grn, service) DO UPDATE SET service = EXCLUDED.service
			RETURNING done_at IS NOT NULL, now() >= coalesce($3::timestamptz, asked_at) + make_interval(secs => $4)`,
			s.GRN.String(), name, optional(date), orgservice.DeclaredAfter.Seconds()).Scan(&done, &due)
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if done {
			if !s.Org {
				if err := e.services[name].EraseDeclared(ctx, tx, s); err != nil {
					return err
				}
			}
			continue
		}
		if !due {
			return orgservice.ErrStillErasing
		}
		if err := e.services[name].EraseDeclared(ctx, tx, s); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE service_erasures SET done_at = now(), declared = true WHERE subject_grn = $1 AND service = $2`,
			s.GRN.String(), name); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
	}
	return nil
}

func optional(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
