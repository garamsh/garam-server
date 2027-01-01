package postgres

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
)

// TableState is how the rows of one sealed table stand.
type TableState struct {
	Table string
	// Message is that its rows are what people and bots write to one
	// another, none of which goes by itself. The live edits and the wakes
	// of the Cowork do.
	Message bool
	Rows    int64
	// Plain are the rows in plaintext, and Unopened those sealed that do
	// not open where they stand.
	Plain    int64
	Unopened int64
}

// Rows counts the rows of each sealed table the database has. It reads
// no column, so it answers over a schema from before the sealing too.
func (s *Passes) Rows(ctx context.Context) (map[string]int64, error) {
	out := map[string]int64{}
	for _, t := range s.tables {
		if _, counted := out[t.Name]; counted {
			continue
		}
		var there bool
		if err := s.space.pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, t.Name).Scan(&there); err != nil {
			return nil, pgxerr.Classify(err, "look for "+t.Name, nil, nil)
		}
		if !there {
			continue
		}
		var n int64
		if err := s.space.pool.QueryRow(ctx, `SELECT count(*) FROM `+t.Name).Scan(&n); err != nil {
			return nil, pgxerr.Classify(err, "count the rows of "+t.Name, nil, nil)
		}
		out[t.Name] = n
	}
	return out, nil
}

// Check opens every sealed row, all as they stood at one moment, and
// answers how each table's stand. It changes and holds none, and logs
// one that does not open by its table and id.
func (s *Passes) Check(ctx context.Context) ([]TableState, error) {
	var out []TableState
	err := s.space.Transact(ctx, "check the sealed rows", func(tx pgx.Tx, keys *Keys) error {
		out = nil
		if _, err := tx.Exec(ctx, `SET TRANSACTION ISOLATION LEVEL REPEATABLE READ, READ ONLY`); err != nil {
			return pgxerr.Classify(err, "check the sealed rows", nil, nil)
		}
		all, err := listSpaceKeys(ctx, keys)
		if err != nil {
			return err
		}
		// Every key is asked for first, so that one more run has them all.
		var broken []SpaceKey
		opening := slices.DeleteFunc(all, func(k SpaceKey) bool {
			_, asked := keys.Version(ctx, k.owner, k.Version)
			switch {
			case errorx.IsKind(asked, errorx.KindDataLoss):
				broken = append(broken, k)
				return true
			case asked != nil && !errors.Is(asked, ErrNotFetched):
				err = asked
			}
			return false
		})
		if err != nil {
			return err
		}
		if len(keys.missing) > 0 {
			return ErrNotFetched
		}
		for _, k := range broken {
			slog.ErrorContext(ctx, "the rows under a space key that does not open are not opened",
				slog.String("owner", k.Owner), slog.Int64("version", int64(k.Version)))
		}
		at := map[string]int{}
		for _, t := range s.tables {
			i, met := at[t.Name]
			if !met {
				i = len(out)
				at[t.Name] = i
				state := TableState{Table: t.Name, Message: t.Message}
				// Until they are opened below, the sealed ones are not.
				if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE key_version > 0) FROM `+t.Name).
					Scan(&state.Rows, &state.Unopened); err != nil {
					return pgxerr.Classify(err, "count the rows of "+t.Name, nil, nil)
				}
				out = append(out, state)
			}
			if !t.Stays && !t.NeverPlain && !t.Word {
				var plain int64
				if err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT count(*) FROM %s WHERE t.key_version = 0`, t.From)).Scan(&plain); err != nil {
					return pgxerr.Classify(err, "count the rows of "+t.Name, nil, nil)
				}
				out[i].Plain += plain
			}
			for _, k := range opening {
				if t.Person != k.owner.Person {
					continue
				}
				opened, err := t.opened(ctx, tx, keys, k)
				if err != nil {
					return err
				}
				out[i].Unopened -= opened
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// opened counts the rows of t under k that open.
func (t Table) opened(ctx context.Context, tx pgx.Tx, keys *Keys, k SpaceKey) (int64, error) {
	n, after := int64(0), t.first()
	for {
		rows, err := t.read(ctx, tx, k.owner, k.Version, after, false)
		if err != nil {
			return 0, err
		}
		for _, r := range rows {
			_, err := t.open(ctx, keys, k.owner, r)
			switch {
			case errorx.IsKind(err, errorx.KindDataLoss):
				t.logUnopened(ctx, r, err)
			case err != nil:
				return 0, err
			default:
				n++
			}
		}
		if len(rows) < t.batch() {
			return n, nil
		}
		last := rows[len(rows)-1]
		after = cursor{last.key, last.sub}
	}
}
