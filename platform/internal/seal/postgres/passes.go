package postgres

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/outside"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/seal/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
)

// The sealing brings the rows written before it, and those under an
// older space key, under each owner's latest key (ADR-0356 decision 11,
// ADR-0379). It runs in every process that serves the api and takes
// rows other sessions do not hold, so processes share the work, and
// what a row stands under is the row's own, so a stopped one leaves
// nothing to resume.

// Passes go over every sealed table: the base's and those each service
// gave. A version of a key is deleted once none of them holds a row
// under it, so a table left out loses its rows with the key.
type Passes struct {
	space  *KeySpace
	tables []Table

	mu sync.Mutex
	// resting is until when this process leaves an older space key be.
	resting map[keyNeed]time.Time
}

// errNoServiceTables refuses passes that would count the base's rows
// alone and delete a key a service's rows stand under.
var errNoServiceTables = errorx.New(errorx.KindInvalidArgument, "cowork: the passes were given no service's tables")

// NewPasses constructs the passes over the base's tables and the
// services', which may not be none.
func NewPasses(space *KeySpace, services []Table) (*Passes, error) {
	if len(services) == 0 {
		return nil, errNoServiceTables
	}
	return &Passes{space: space, tables: slices.Concat(services, baseTables()), resting: map[keyNeed]time.Time{}}, nil
}

// sealingLock is the advisory lock the sealing's transactions share and
// Unseal takes alone, so that nothing seals what it is unsealing.
const sealingLock int64 = 0x6761_7261_6d02

// errUnsealing stops a pass while the plaintext is written back.
var errUnsealing = errorx.New(errorx.KindFailedPrecondition, "cowork: the rows are being unsealed")

// rewrite brings owner's rows of t under one version to their latest
// key, or to plaintext where plain is set, a batch in a transaction. A
// row that does not open is logged by where it stands and left as it
// is; an error is the owner's keys', or stops every owner's rows. It
// answers how many rows it wrote.
func (s *Passes) rewrite(ctx context.Context, t Table, owner seal.Owner, version int32, plain bool) (int, error) {
	ctx = outside.Passing(ctx)
	written, after, full := 0, t.first(), true
	for full {
		batch := 0
		err := s.space.Transact(ctx, "seal "+t.Name, func(tx pgx.Tx, keys *Keys) error {
			batch = 0
			if !plain {
				var free bool
				if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock_shared($1)`, sealingLock).Scan(&free); err != nil {
					return pgxerr.Classify(err, "start sealing", nil, nil)
				}
				if !free {
					return errUnsealing
				}
			}
			// Taken before the rows, as a deletion of an older version
			// waits for it and holds none.
			var key seal.SpaceKey
			if !plain {
				var err error
				if key, err = keys.Write(ctx, owner); err != nil {
					return err
				}
			}
			if version > 0 {
				if _, err := keys.Version(ctx, owner, version); err != nil {
					return err
				}
			}
			rows, err := t.read(ctx, tx, owner, version, after, true)
			if err != nil {
				return err
			}
			resized := map[string]bool{}
			for _, r := range rows {
				values, err := t.open(ctx, keys, owner, r)
				if errorx.IsKind(err, errorx.KindDataLoss) {
					t.logUnopened(ctx, r, err)
					continue
				}
				if err != nil {
					return err
				}
				if err := t.write(ctx, tx, key, r, values); err != nil {
					return err
				}
				batch++
				resized[r.page] = true
			}
			if t.Resize != nil {
				for page := range resized {
					var id pgtype.UUID
					if err := id.Scan(page); err != nil {
						return errorx.Wrap(err, "read the page to resize")
					}
					if err := t.Resize(ctx, tx, id); err != nil {
						return err
					}
				}
			}
			if full = len(rows) == t.batch(); full {
				last := rows[len(rows)-1]
				after = cursor{last.key, last.sub}
			}
			return nil
		})
		if err != nil {
			return written, err
		}
		written += batch
	}
	return written, nil
}

// write puts a row's plaintext values back under key, or as they are
// where key is none.
func (t Table) write(ctx context.Context, tx pgx.Tx, key seal.SpaceKey, r sealedRow, values [][]byte) error {
	args := []any{r.key, r.sub, key.Version()}
	if key.Version() == 0 {
		for _, v := range values {
			args = append(args, v)
		}
	} else {
		page, err := t.keyOf(key, r.page)
		if err != nil {
			return err
		}
		for i, c := range t.Columns {
			if t.nothing(i, values) {
				args = append(args, nil)
				continue
			}
			sealed, err := page.Seal(seal.Place{Column: c.Bound, Row: r.row}, values[i])
			if err != nil {
				return err
			}
			args = append(args, sealed)
		}
	}
	// Says that the write seals and changes nothing, which a table that
	// is otherwise held as it was lets through.
	if _, err := tx.Exec(ctx, `SELECT set_config('garam.resealing', 'on', true)`); err != nil {
		return pgxerr.Classify(err, "write a row of "+t.Name, nil, nil)
	}
	_, err := tx.Exec(ctx, t.change(key.Version()), args...)
	return pgxerr.Classify(err, "write a row of "+t.Name, nil, nil)
}

// owners answers whose rows of t stand where the condition holds of
// their key version, with how many.
func (s *Passes) owners(ctx context.Context, t Table, condition string) (map[seal.Owner]int64, error) {
	rows, err := s.space.pool.Query(ctx, fmt.Sprintf(`SELECT %s, count(*) FROM %s WHERE t.key_version %s GROUP BY 1`, t.Owner, t.From, condition))
	if err != nil {
		return nil, pgxerr.Classify(err, "count rows of "+t.Name, nil, nil)
	}
	out := map[seal.Owner]int64{}
	var name string
	var n int64
	_, err = pgx.ForEachRow(rows, []any{&name, &n}, func() error {
		out[seal.Owner{GRN: name, Person: t.Person}] = n
		return nil
	})
	return out, pgxerr.Classify(err, "count rows of "+t.Name, nil, nil)
}

// leaves is whether the rows of t in plaintext stay so: words, until
// they are written sealed.
func (s *Passes) leaves(t Table) bool { return t.Word && !s.space.keys.SealsWords() }

// Unsealed counts, by table, the rows in plaintext that a pass seals.
func (s *Passes) Unsealed(ctx context.Context) (map[string]int64, error) {
	return s.count(ctx, slices.DeleteFunc(slices.Clone(s.tables), s.leaves), "= 0")
}

// Left counts, by table, the rows in plaintext that every pass leaves.
func (s *Passes) Left(ctx context.Context) (map[string]int64, error) {
	return s.count(ctx, slices.DeleteFunc(slices.Clone(s.tables), func(t Table) bool { return !s.leaves(t) }), "= 0")
}

func (s *Passes) count(ctx context.Context, tables []Table, condition string) (map[string]int64, error) {
	out := map[string]int64{}
	for _, t := range tables {
		if t.Stays {
			continue
		}
		by, err := s.owners(ctx, t, condition)
		if err != nil {
			return nil, err
		}
		out[t.Name] += 0
		for _, n := range by {
			out[t.Name] += n
		}
	}
	return out, nil
}

// SpaceKey is one version of an owner's key as it stands.
type SpaceKey struct {
	Owner   string
	Version int32
	// Latest is whether new writes seal under it.
	Latest bool
	// EmptiedAt is since when no row is under an older version.
	EmptiedAt *time.Time

	owner   seal.Owner
	wrapped string
}

// SpaceKeys lists every version of every owner's key.
func (s *Passes) SpaceKeys(ctx context.Context) ([]SpaceKey, error) {
	return listSpaceKeys(ctx, s.space.Reads())
}

func listSpaceKeys(ctx context.Context, keys *Keys) ([]SpaceKey, error) {
	rows, err := keys.q.AllSpaceKeys(ctx)
	if err != nil {
		return nil, pgxerr.Classify(err, "list the space keys", nil, nil)
	}
	out := make([]SpaceKey, len(rows))
	for i, r := range rows {
		out[i] = SpaceKey{
			Owner: r.OwnerGrn, Version: r.Version, Latest: i == 0 || rows[i-1].OwnerGrn != r.OwnerGrn,
			owner: seal.Owner{GRN: r.OwnerGrn, Person: r.Person}, wrapped: r.Wrapped,
		}
		if r.EmptiedAt.Valid {
			at := r.EmptiedAt.Time
			out[i].EmptiedAt = &at
		}
	}
	return out, nil
}

// keepEmptied is how long a version no row is under stays, past the
// reads that began before the last row left it.
const keepEmptied = 10 * time.Minute

// Seal is one pass of the sealing: it makes the key of each
// organization without one, seals the plaintext rows, brings the rows
// under an older key to the latest, and deletes the versions left
// without a row. It stops where the root key cannot be used, leaving
// the rows as they are, and goes past an owner whose own keys do not
// open.
func (s *Passes) Seal(ctx context.Context) error {
	past := skipped{}
	missing, err := s.space.Reads().q.OrgsWithoutSpaceKey(ctx)
	if err != nil {
		return pgxerr.Classify(err, "read the organizations without a space key", nil, nil)
	}
	for _, name := range missing {
		owner := seal.Owner{GRN: name}
		if err := s.skip(ctx, past, owner, s.space.Reads().make(ctx, owner, 1)); err != nil {
			return err
		}
	}
	for _, t := range s.tables {
		if t.NeverPlain || s.leaves(t) {
			continue
		}
		if err := s.settle(ctx, t); err != nil {
			return err
		}
		by, err := s.owners(ctx, t, "= 0")
		if err != nil {
			return err
		}
		for owner := range by {
			if past[owner] {
				continue
			}
			_, err := s.rewrite(ctx, t, owner, 0, false)
			if err := s.skip(ctx, past, owner, err); err != nil {
				return err
			}
		}
	}
	keys, err := s.SpaceKeys(ctx)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if k.Latest || past[k.owner] || s.rests(k) {
			continue
		}
		if err := s.skip(ctx, past, k.owner, s.retire(ctx, k)); err != nil {
			return err
		}
	}
	return nil
}

// settle runs what t has settled of its rows before they are sealed, a
// batch in a transaction.
func (s *Passes) settle(ctx context.Context, t Table) error {
	for _, statement := range t.Settles {
		for {
			done, err := s.space.pool.Exec(ctx, statement, t.batch())
			if err != nil {
				return pgxerr.Classify(err, "settle the rows of "+t.Name, nil, nil)
			}
			if done.RowsAffected() == 0 {
				break
			}
		}
	}
	return nil
}

// skipped are the owners a pass goes no further with.
type skipped map[seal.Owner]bool

// skip answers nothing for an error that is owner's alone, which it
// logs and marks in past, and the error where it stops the pass. A root
// key that is gone opens no owner's key, as a broken wrapped key does
// not, and is told from one by whether it still wraps.
func (s *Passes) skip(ctx context.Context, past skipped, owner seal.Owner, err error) error {
	switch errorx.KindOf(err) {
	case errorx.KindDataLoss:
		if reach := s.space.keys.Reach(ctx); reach != nil {
			return reach
		}
	case errorx.KindNotFound, errorx.KindInvalidArgument:
		// The owner was deleted meanwhile, or a row of it is one the
		// table does not take.
	default:
		return err
	}
	past[owner] = true
	slog.ErrorContext(ctx, "the sealing goes past an owner", slog.String("owner", owner.GRN),
		slog.String("kind", errorx.KindOf(err).String()), slog.String("error", err.Error()))
	return nil
}

// rests is whether the older version k needs no look yet: its rows are
// gone and it is kept for the reads that began before, or its last look
// here moved none of those left. Finding a version's rows reads whole
// tables.
func (s *Passes) rests(k SpaceKey) bool {
	if k.EmptiedAt != nil {
		return time.Since(*k.EmptiedAt) < keepEmptied
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Now().Before(s.resting[keyNeed{k.owner, k.Version, ""}])
}

// rest puts the next look at k off.
func (s *Passes) rest(k SpaceKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resting[keyNeed{k.owner, k.Version, ""}] = time.Now().Add(keepEmptied)
}

// retire brings the rows under an older version to the latest one, and
// deletes the version once none is left and keepEmptied has passed.
func (s *Passes) retire(ctx context.Context, k SpaceKey) error {
	moved := 0
	for _, t := range s.tables {
		if t.Person != k.owner.Person {
			continue
		}
		n, err := s.rewrite(ctx, t, k.owner, k.Version, false)
		if err != nil {
			return err
		}
		moved += n
	}
	var left bool
	err := s.space.Transact(ctx, "retire a space key", func(tx pgx.Tx, keys *Keys) error {
		// Held from here, the version gains no row: a writer that seals
		// under it holds it until what it wrote is seen.
		_, err := keys.q.LockEmptiedSpaceKey(ctx, db.LockEmptiedSpaceKeyParams{
			OwnerGrn: k.Owner, Version: k.Version, KeepSeconds: keepEmptied.Seconds(),
		})
		held := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return pgxerr.Classify(err, "retire a space key", nil, nil)
		}
		if left, err = s.used(ctx, tx, k); err != nil {
			return err
		}
		if held && !left && moved == 0 {
			return pgxerr.Classify(keys.q.DeleteSpaceKey(ctx, db.DeleteSpaceKeyParams{OwnerGrn: k.Owner, Version: k.Version}), "retire a space key", nil, nil)
		}
		// Rows that came under it since it was emptied begin its time
		// again.
		empty := !left && !held
		return pgxerr.Classify(keys.q.MarkSpaceKeyEmptied(ctx, db.MarkSpaceKeyEmptiedParams{Empty: empty, OwnerGrn: k.Owner, Version: k.Version}),
			"retire a space key", nil, nil)
	})
	if err == nil && left && moved == 0 {
		s.rest(k)
	}
	return err
}

// used is whether a row stands under the version.
func (s *Passes) used(ctx context.Context, tx pgx.Tx, k SpaceKey) (bool, error) {
	for _, t := range s.tables {
		if t.Person != k.owner.Person {
			continue
		}
		var found bool
		if err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE %s = $1 AND t.key_version = $2)`, t.From, t.Owner),
			k.Owner, k.Version).Scan(&found); err != nil {
			return false, pgxerr.Classify(err, "count the rows under a space key", nil, nil)
		}
		if found {
			return true, nil
		}
	}
	return false, nil
}

// Rotate gives owner's key its next version, which writes seal under
// from then on and the sealing brings the owner's rows to.
func (s *Passes) Rotate(ctx context.Context, k SpaceKey) (int32, error) {
	next := k.Version + 1
	return next, s.space.Reads().make(ctx, k.owner, next)
}

// Opens answers an error where k's wrapped form does not open.
func (s *Passes) Opens(ctx context.Context, k SpaceKey) error {
	_, err := s.space.keys.Open(ctx, k.owner, k.Version, k.wrapped)
	return err
}

// Rewrap brings k's wrapped form to the root key's latest version.
func (s *Passes) Rewrap(ctx context.Context, k SpaceKey) error {
	wrapped, err := s.space.keys.Rewrap(ctx, k.wrapped)
	if err != nil {
		return err
	}
	_, err = s.space.Reads().q.RewrapSpaceKey(ctx, db.RewrapSpaceKeyParams{Wrapped: wrapped, OwnerGrn: k.Owner, Version: k.Version, Was: k.wrapped})
	return pgxerr.Classify(err, "rewrap a space key", nil, nil)
}

// unsealPasses is how often Unseal goes over the tables, unsealPause
// apart, for rows a transaction that was ending held or wrote sealed.
const (
	unsealPasses = 5
	unsealPause  = time.Second
)

// giveBack is how long Unseal takes at most to give its lock back.
const giveBack = 5 * time.Second

// Unseal writes every sealed row but a file's back in plaintext, so
// that the server before the sealing can read them (ADR-0356 decision
// 11), and answers
// an error while a row is left sealed. No process may serve the api
// meanwhile: it would go on sealing what it writes, and seal the rest
// again once this returns.
func (s *Passes) Unseal(ctx context.Context) error { return s.unseal(ctx, s.tables) }

// UnsealMessages is Unseal for the rows people and bots write to one
// another alone, for the release that seals the Cowork and not them. No
// process may serve the api or the machines meanwhile.
func (s *Passes) UnsealMessages(ctx context.Context) error {
	return s.unseal(ctx, slices.DeleteFunc(slices.Clone(s.tables), func(t Table) bool { return !t.Message }))
}

// UnsealWords is Unseal for what bots are told and the words of an
// order alone, for the release that keeps them in plaintext. No process
// may serve the api or the machines meanwhile.
func (s *Passes) UnsealWords(ctx context.Context) error {
	return s.unseal(ctx, slices.DeleteFunc(slices.Clone(s.tables), func(t Table) bool { return !t.Word }))
}

func (s *Passes) unseal(ctx context.Context, tables []Table) error {
	conn, err := s.space.pool.Acquire(ctx)
	if err != nil {
		return pgxerr.Classify(err, "unseal", nil, nil)
	}
	// The lock is the connection's, so closing it gives the lock back
	// whatever this ends with. The database sees a closed connection a
	// moment later, so the lock is given back first: a sealing that
	// follows this would else find it taken.
	held := conn.Hijack()
	defer func() {
		ending, done := context.WithTimeout(context.WithoutCancel(ctx), giveBack)
		defer done()
		_, _ = held.Exec(ending, `SELECT pg_advisory_unlock($1)`, sealingLock)
		_ = held.Close(ending)
	}()
	if _, err := held.Exec(ctx, `SELECT pg_advisory_lock($1)`, sealingLock); err != nil {
		return pgxerr.Classify(err, "unseal", nil, nil)
	}
	keys, err := s.SpaceKeys(ctx)
	if err != nil {
		return err
	}
	for pass := 1; ; pass++ {
		for _, k := range keys {
			for _, t := range tables {
				if t.Person != k.owner.Person || t.Stays {
					continue
				}
				if _, err := s.rewrite(ctx, t, k.owner, k.Version, true); err != nil {
					// The owner's other versions may open.
					if err := s.skip(ctx, skipped{}, k.owner, err); err != nil {
						return err
					}
					break
				}
			}
		}
		left, err := s.count(ctx, tables, "> 0")
		if err != nil {
			return err
		}
		total := int64(0)
		for _, n := range left {
			total += n
		}
		if total == 0 {
			return nil
		}
		if pass == unsealPasses {
			break
		}
		select {
		case <-ctx.Done():
			return pgxerr.Classify(ctx.Err(), "unseal", nil, nil)
		case <-time.After(unsealPause):
		}
	}
	return errorx.New(errorx.KindFailedPrecondition,
		"cowork: rows are left sealed; stop every process that writes them and see the owners and the rows logged as not opening")
}
