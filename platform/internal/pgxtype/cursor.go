package pgxtype

import (
	"math"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
)

// AfterTime binds the time of a cursor a list ordered by time answered:
// absent for the start, and listfilter.ErrToken for a key that holds no
// time.
func AfterTime(c listfilter.Cursor) (pgtype.Timestamptz, error) {
	if c.IsZero() {
		return pgtype.Timestamptz{}, nil
	}
	t, err := c.Time()
	if err != nil {
		return pgtype.Timestamptz{}, err
	}
	return Timestamptz(t), nil
}

// AfterUUID binds a cursor's id where the list's rows are identified by
// a UUID: the zero UUID for the start, and listfilter.ErrToken for an id
// that is none.
func AfterUUID(c listfilter.Cursor) (pgtype.UUID, error) {
	if c.IsZero() {
		return pgtype.UUID{Valid: true}, nil
	}
	u, err := uuid.Parse(c.ID)
	if err != nil {
		return pgtype.UUID{}, listfilter.ErrToken
	}
	return pgtype.UUID{Bytes: u, Valid: true}, nil
}

// AfterInt64 binds a cursor's id where the list's rows are identified
// by a number: 0 for the start, and listfilter.ErrToken for an id that
// is none.
func AfterInt64(c listfilter.Cursor) (int64, error) {
	if c.IsZero() {
		return 0, nil
	}
	n, err := strconv.ParseInt(c.ID, 10, 64)
	if err != nil {
		return 0, listfilter.ErrToken
	}
	return n, nil
}

// BeforeTime binds the time of a cursor a newest-first list answered as
// the bound its next page is read below: infinity for the start, so the
// first page is the latest, and listfilter.ErrToken for a key that holds
// no time.
func BeforeTime(c listfilter.Cursor) (pgtype.Timestamptz, error) {
	if c.IsZero() {
		return pgtype.Timestamptz{InfinityModifier: pgtype.Infinity, Valid: true}, nil
	}
	return AfterTime(c)
}

// Rows is a Filter's limit as a query's LIMIT: no limit, 0, is every row.
func Rows(limit int) int32 {
	if limit <= 0 || limit > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(limit)
}
