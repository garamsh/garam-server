package orgchange

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam/lib/errorx"
)

// Numbering answers the number of the change a request is recording,
// its row's ID in org_changes, so that what the request writes in
// another service can name it (ADR-0473 decision 9). A number is in
// decimal, and empty where there is none.
type Numbering interface {
	// Standing answers the number of the first row the request under
	// ctx has recorded, and none where it has recorded no row yet or
	// ctx serves no request.
	Standing(ctx context.Context) (string, error)
	// Taken answers Standing, and where the request has recorded no
	// row yet draws the number its next one is written under. It is
	// for what is written elsewhere before the change itself.
	Taken(ctx context.Context) (string, error)
}

type numbers struct{ pool *pgxpool.Pool }

// Numbers is the [Numbering] over pool's org_changes.
func Numbers(pool *pgxpool.Pool) Numbering { return numbers{pool: pool} }

func (n numbers) Standing(ctx context.Context) (string, error) {
	request, _ := requestOf(ctx)
	if request == "" {
		return "", nil
	}
	var id int64
	err := n.pool.QueryRow(ctx,
		"SELECT id FROM org_changes WHERE request_id = $1 AND event IS NULL ORDER BY id LIMIT 1",
		request).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", errorx.Wrap(err, "read the change's number", errorx.KindUnavailable)
	}
	return strconv.FormatInt(id, 10), nil
}

func (n numbers) Taken(ctx context.Context) (string, error) {
	request, taken := requestOf(ctx)
	if request == "" {
		return "", nil
	}
	if taken != 0 {
		return strconv.FormatInt(taken, 10), nil
	}
	standing, err := n.Standing(ctx)
	if err != nil || standing != "" {
		return standing, err
	}
	var id int64
	if err := n.pool.QueryRow(ctx, "SELECT nextval(pg_get_serial_sequence('org_changes', 'id'))").Scan(&id); err != nil {
		return "", errorx.Wrap(err, "take a change's number", errorx.KindUnavailable)
	}
	take(ctx, id)
	return strconv.FormatInt(id, 10), nil
}

// requestOf is the request whose writes ctx records, and the number
// drawn for its next row.
func requestOf(ctx context.Context) (request string, taken int64) {
	c, ok := ctx.Value(key{}).(*cell)
	if !ok {
		return "", 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.act.Request, c.act.Number
}

// take keeps number for the row ctx records next.
func take(ctx context.Context, number int64) {
	if c, ok := ctx.Value(key{}).(*cell); ok {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.act.Number = number
	}
}
