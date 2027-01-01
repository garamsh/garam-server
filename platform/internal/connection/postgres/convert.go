package postgres

import (
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam/lib/grn"
)

func uid(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }

func interval(d time.Duration) pgtype.Interval {
	return pgtype.Interval{Microseconds: d.Microseconds(), Valid: true}
}

func texts(of []grn.GRN) []string {
	out := make([]string, len(of))
	for i, g := range of {
		out[i] = g.String()
	}
	return out
}

func parsed(of []string) ([]grn.GRN, error) {
	out := make([]grn.GRN, len(of))
	for i, s := range of {
		g, err := grn.Parse(s)
		if err != nil {
			return nil, err
		}
		out[i] = g
	}
	return out, nil
}
