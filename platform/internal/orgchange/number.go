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
// decimal, and empty where there is none. It names a row of one
// organization's log, so it is answered for a write in org alone where
// that row is org's: a write elsewhere that named it would be left out
// of the log it belongs to.
type Numbering interface {
	// Standing answers the number of the first row of org the request
	// under ctx has recorded, and none where it has recorded no such
	// row yet or ctx serves no request.
	Standing(ctx context.Context, org string) (string, error)
	// Taken answers Standing, and where the request has recorded no
	// row yet draws the number its next one is written under, if the
	// request is of org. It is for what is written elsewhere before
	// the change itself, by a caller that records the change whatever
	// becomes of the rest.
	Taken(ctx context.Context, org string) (string, error)
}

type numbers struct{ pool *pgxpool.Pool }

// Numbers is the [Numbering] over pool's org_changes.
func Numbers(pool *pgxpool.Pool) Numbering { return numbers{pool: pool} }

func (n numbers) Standing(ctx context.Context, org string) (string, error) {
	request := requestOf(ctx).Request
	if request == "" {
		return "", nil
	}
	var id int64
	err := n.pool.QueryRow(ctx,
		"SELECT id FROM org_changes WHERE request_id = $1 AND org_grn = $2 AND event IS NULL ORDER BY id LIMIT 1",
		request, org).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", errorx.Wrap(err, "read the change's number", errorx.KindUnavailable)
	}
	return strconv.FormatInt(id, 10), nil
}

func (n numbers) Taken(ctx context.Context, org string) (string, error) {
	act := requestOf(ctx)
	if act.Request == "" {
		return "", nil
	}
	if act.Org == org && act.Number != 0 {
		return strconv.FormatInt(act.Number, 10), nil
	}
	standing, err := n.Standing(ctx, org)
	if err != nil || standing != "" || act.Org != org {
		return standing, err
	}
	var id int64
	if err := n.pool.QueryRow(ctx, "SELECT nextval(pg_get_serial_sequence('org_changes', 'id'))").Scan(&id); err != nil {
		return "", errorx.Wrap(err, "take a change's number", errorx.KindUnavailable)
	}
	take(ctx, id)
	return strconv.FormatInt(id, 10), nil
}

// requestOf is what ctx says of the request whose writes it records.
func requestOf(ctx context.Context) Act {
	c, ok := ctx.Value(key{}).(*cell)
	if !ok {
		return Act{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.act
}

// take keeps number for the row ctx records next.
func take(ctx context.Context, number int64) {
	if c, ok := ctx.Value(key{}).(*cell); ok {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.act.Number = number
	}
}
