package orgchange

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/garamsh/garam/lib/errorx"
)

// UnknownActorMetric is how many rows of org_changes name nobody as
// having made the change, those brought from the earlier tables left
// out.
const UnknownActorMetric = "garam_org_changes_unknown_actor_rows"

// scrapeTimeout bounds the count of one scrape.
const scrapeTimeout = 5 * time.Second

// collector counts the rows at each scrape, so that every replica
// reports the whole table.
type collector struct {
	pool *pgxpool.Pool
	rows *prometheus.Desc
}

// RegisterMetrics registers the count of the rows of no known actor.
func RegisterMetrics(registerer prometheus.Registerer, pool *pgxpool.Pool) error {
	c := &collector{pool: pool, rows: prometheus.NewDesc(UnknownActorMetric,
		"Rows of org_changes that name nobody as having made the change.", nil, nil)}
	if err := registerer.Register(c); err != nil {
		return errorx.Wrap(err, "register org changes collector", errorx.KindInternal)
	}
	return nil
}

// Describe sends the descriptor of the metric.
func (c *collector) Describe(ch chan<- *prometheus.Desc) { ch <- c.rows }

// Collect counts the rows. A count that fails is sent as the error of
// the scrape, so it does not read as none.
func (c *collector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), scrapeTimeout)
	defer cancel()
	var n int64
	if err := c.pool.QueryRow(ctx, "SELECT count(*) FROM org_changes WHERE actor_kind = 'unknown' AND NOT carried").Scan(&n); err != nil {
		ch <- prometheus.NewInvalidMetric(c.rows, err)
		return
	}
	ch <- prometheus.MustNewConstMetric(c.rows, prometheus.GaugeValue, float64(n))
}

// Recorder is the [Record] that writes to pool.
func Recorder(pool *pgxpool.Pool) Record {
	return func(ctx context.Context, org, kind, item string) error {
		_, err := pool.Exec(ctx, "INSERT INTO org_changes (org_grn, kind, item) VALUES ($1, $2, $3)", org, kind, item)
		if err != nil {
			return errorx.Wrap(err, "record a change", errorx.KindUnavailable)
		}
		return nil
	}
}
