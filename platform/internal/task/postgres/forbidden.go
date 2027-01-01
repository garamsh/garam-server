package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ForbiddenOrg is an organization the move leaves, and the names of the
// rules it is left for.
type ForbiddenOrg struct {
	Org   string
	Rules []string
}

func (s *Store) forbidding(ctx context.Context, op string, fn func(*db.Queries) error) error {
	return s.keys.WithPages(ctx, op, func(t pgx.Tx, _ seal.PageKeys) error {
		return pgxerr.Classify(fn(db.New(t)), op, nil, nil)
	})
}

// MoveChecked reports whether the move of org is begun or passed, so that
// its rules are not read.
func (s *Store) MoveChecked(ctx context.Context, org grn.GRN) (checked bool, err error) {
	err = s.forbidding(ctx, "read whether the rules were read", func(q *db.Queries) error {
		checked, err = q.MoveChecked(ctx, org.String())
		return err
	})
	return checked, err
}

// NoteForbidden keeps the rules org is left unmoved for, and forgets
// them where there are none.
func (s *Store) NoteForbidden(ctx context.Context, org grn.GRN, rules []string) error {
	return s.forbidding(ctx, "note the rules the move is held for", func(q *db.Queries) error {
		if len(rules) == 0 {
			return q.ClearForbidden(ctx, org.String())
		}
		return q.NoteForbidden(ctx, db.NoteForbiddenParams{OrgGrn: org.String(), Rules: rules})
	})
}

// Forbidden answers the organizations the move leaves for their rules.
func (s *Store) Forbidden(ctx context.Context) (out []ForbiddenOrg, err error) {
	err = s.forbidding(ctx, "read the held organizations", func(q *db.Queries) error {
		rows, err := q.Forbidden(ctx)
		out = out[:0]
		for _, r := range rows {
			out = append(out, ForbiddenOrg{Org: r.OrgGrn, Rules: r.Rules})
		}
		return err
	})
	return out, err
}

// Pass has the move take org whatever its rules say, and reports whether
// it was left for them.
func (s *Store) Pass(ctx context.Context, org grn.GRN) (passed bool, err error) {
	err = s.forbidding(ctx, "pass an organization", func(q *db.Queries) error {
		n, err := q.PassForbidden(ctx, org.String())
		passed = n > 0
		return err
	})
	return passed, err
}

// OldestOwner answers the oldest active owner of org, who reads its rules
// for the move, and false where it has none.
func (s *Store) OldestOwner(ctx context.Context, org grn.GRN) (owner grn.GRN, found bool, err error) {
	var who string
	err = s.forbidding(ctx, "read the owner of an organization", func(q *db.Queries) error {
		who, err = q.OldestOwner(ctx, org.String())
		if errors.Is(err, pgx.ErrNoRows) {
			who, err = "", nil
		}
		return err
	})
	if err != nil || who == "" {
		return grn.GRN{}, false, err
	}
	g, err := grn.Parse(who)
	if err != nil {
		return grn.GRN{}, false, errorx.Wrap(err, "stored owner", errorx.KindInternal)
	}
	return g, true, nil
}
