// Package postgres keeps the kept secrets, each answer sealed under its
// organization's space key.
package postgres

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/keptsecret"
	"github.com/garamsh/garam-server/platform/internal/keptsecret/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/grn"
)

// Store keeps the secrets in Postgres.
type Store struct {
	q    *db.Queries
	keys sealedtext.KeySpace
}

var _ keptsecret.Store = (*Store)(nil)

// New constructs a Store.
func New(pool *pgxpool.Pool, keys sealedtext.KeySpace) *Store {
	return &Store{q: db.New(pool), keys: keys}
}

// Keep implements keptsecret.Store.
func (s *Store) Keep(ctx context.Context, n keptsecret.New) (keptsecret.Secret, error) {
	if err := keptsecret.Check(n.Operation, n.Answer); err != nil {
		return keptsecret.Secret{}, err
	}
	id := uuid.New()
	out := keptsecret.Secret{
		ID: id.String(), Org: n.Org, For: n.For, Bot: n.Bot, Operation: n.Operation, Of: n.Of,
	}
	until := pgtype.Timestamptz{Time: n.Until, Valid: !n.Until.IsZero()}
	err := s.keys.WithSpaceKeys(ctx, "keep a secret", func(t pgx.Tx, keys seal.Keys) error {
		q := db.New(t)
		expires, err := q.Expiry(ctx, db.ExpiryParams{LongestSeconds: keptsecret.Longest.Seconds(), Until: until})
		if err != nil {
			return pgxerr.Classify(err, "keep a secret", nil, nil)
		}
		page, err := writing(ctx, keys, n.Org, out.ID)
		if err != nil {
			return err
		}
		answer, err := page.Seal(answerOf(bound{out.ID, string(n.Operation), n.For, n.Of, expires.Time}), n.Answer)
		if err != nil {
			return err
		}
		created, err := q.Keep(ctx, db.KeepParams{
			ID: pgtype.UUID{Bytes: id, Valid: true}, OrgGrn: n.Org.String(), ForGrn: n.For.String(),
			BotGrn: n.Bot.String(), Operation: string(n.Operation), OfGrn: n.Of,
			Answer: answer, KeyVersion: page.Version(), ExpiresAt: expires,
		})
		if err != nil {
			return pgxerr.Classify(err, "keep a secret", nil, nil)
		}
		out.CreatedAt, out.ExpiresAt = created.Time, expires.Time
		return nil
	})
	return out, err
}

// Waiting implements keptsecret.Store.
func (s *Store) Waiting(ctx context.Context, org, person grn.GRN) ([]keptsecret.Secret, error) {
	rows, err := s.q.Waiting(ctx, db.WaitingParams{OrgGrn: org.String(), ForGrn: person.String()})
	if err != nil {
		return nil, pgxerr.Classify(err, "list what waits", nil, nil)
	}
	out := make([]keptsecret.Secret, 0, len(rows))
	for _, r := range rows {
		one, err := secret(org, person, db.FindRow(r))
		if err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, nil
}

// Find implements keptsecret.Store.
func (s *Store) Find(ctx context.Context, org, person grn.GRN, id string) (keptsecret.Secret, error) {
	key, ok := rowID(id)
	if !ok {
		return keptsecret.Secret{}, keptsecret.ErrNotFound
	}
	row, err := s.q.Find(ctx, db.FindParams{ID: key, OrgGrn: org.String(), ForGrn: person.String()})
	if err != nil {
		return keptsecret.Secret{}, pgxerr.Classify(err, "find a kept secret", keptsecret.ErrNotFound, nil)
	}
	return secret(org, person, row)
}

// Read implements keptsecret.Store.
func (s *Store) Read(ctx context.Context, org, person grn.GRN, id string) ([]byte, error) {
	return s.open(ctx, org, person, id, "read a kept secret", func(q *db.Queries, key pgtype.UUID) (db.OpenRow, error) {
		return q.Open(ctx, db.OpenParams{ID: key, OrgGrn: org.String(), ForGrn: person.String()})
	})
}

// Take implements keptsecret.Store. The row is deleted in the
// transaction that opens it, so one that does not open is kept.
func (s *Store) Take(ctx context.Context, org, person grn.GRN, id string) ([]byte, error) {
	return s.open(ctx, org, person, id, "take a secret", func(q *db.Queries, key pgtype.UUID) (db.OpenRow, error) {
		row, err := q.Take(ctx, db.TakeParams{ID: key, OrgGrn: org.String(), ForGrn: person.String()})
		return db.OpenRow(row), err
	})
}

// open answers the answer of the row get reads, opened.
func (s *Store) open(ctx context.Context, org, person grn.GRN, id, op string,
	get func(*db.Queries, pgtype.UUID) (db.OpenRow, error)) ([]byte, error) {
	key, ok := rowID(id)
	if !ok {
		return nil, keptsecret.ErrNotFound
	}
	var out []byte
	err := s.keys.WithSpaceKeys(ctx, op, func(t pgx.Tx, keys seal.Keys) error {
		row, err := get(db.New(t), key)
		if err != nil {
			return pgxerr.Classify(err, op, keptsecret.ErrNotFound, nil)
		}
		space, err := keys.Version(ctx, seal.Owner{GRN: org.String()}, row.KeyVersion)
		if err != nil {
			return err
		}
		name := uuid.UUID(key.Bytes).String()
		page, err := space.Derive(seal.KeptSecrets, name)
		if err != nil {
			return err
		}
		out, err = page.Open(answerOf(bound{name, row.Operation, person, row.OfGrn, row.ExpiresAt.Time}), row.Answer)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Forget implements keptsecret.Store.
func (s *Store) Forget(ctx context.Context) error {
	return pgxerr.Classify(s.q.Forget(ctx), "forget expired secrets", nil, nil)
}

// writing answers what the row's answer is sealed under now.
func writing(ctx context.Context, keys seal.Keys, org grn.GRN, id string) (*seal.Page, error) {
	space, err := keys.Write(ctx, seal.Owner{GRN: org.String()})
	if err != nil {
		return nil, err
	}
	return space.Derive(seal.KeptSecrets, id)
}

// bound is what of a row its answer is sealed to: under another of any,
// it does not open.
type bound struct {
	id, operation string
	person        grn.GRN
	of            string
	expires       time.Time
}

// answerOf is where a row's answer stands.
func answerOf(b bound) seal.Place {
	// seal/postgres states the same in SQL, for a key's renewal.
	row := strings.Join([]string{b.id, b.operation, b.person.String(), b.of,
		strconv.FormatInt(b.expires.UnixMicro(), 10)}, " ")
	return seal.Place{Column: keptsecret.ColumnAnswer, Row: row}
}

// rowID reads an ID a caller sent.
func rowID(id string) (pgtype.UUID, bool) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return pgtype.UUID{}, false
	}
	return pgtype.UUID{Bytes: parsed, Valid: true}, true
}

func secret(org, person grn.GRN, r db.FindRow) (keptsecret.Secret, error) {
	bot, err := grn.Parse(r.BotGrn)
	if err != nil {
		return keptsecret.Secret{}, err
	}
	return keptsecret.Secret{
		ID: uuid.UUID(r.ID.Bytes).String(), Org: org, For: person, Bot: bot,
		Operation: keptsecret.Operation(r.Operation), Of: r.OfGrn,
		CreatedAt: r.CreatedAt.Time, ExpiresAt: r.ExpiresAt.Time,
	}, nil
}
