package postgres

import (
	"context"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/garamsh/garam/lib/errorx"
)

// HeldMetric is how much the files of companies' data hold together,
// against the most they may.
const HeldMetric = "garam_org_exports_held_bytes"

// scrapeTimeout bounds the sum of one scrape.
const scrapeTimeout = 5 * time.Second

// collector sums the rows at each scrape, so that every replica reports
// all of them.
type collector struct {
	store *Store
	held  *prometheus.Desc
}

// RegisterMetrics registers what the files of s hold together.
func (s *Store) RegisterMetrics(registerer prometheus.Registerer) error {
	c := &collector{store: s, held: prometheus.NewDesc(HeldMetric,
		"Bytes the files of companies' data hold together, one that is being prepared as what its organization keeps.", nil, nil)}
	if err := registerer.Register(c); err != nil {
		return errorx.Wrap(err, "register the collector of companies' files", errorx.KindInternal)
	}
	return nil
}

// Describe sends the descriptor of the metric.
func (c *collector) Describe(ch chan<- *prometheus.Desc) { ch <- c.held }

// Collect sums the rows. A sum that fails is sent as the error of the
// scrape, so it does not read as none.
func (c *collector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), scrapeTimeout)
	defer cancel()
	n, err := c.store.HeldBytes(ctx)
	if err != nil {
		ch <- prometheus.NewInvalidMetric(c.held, err)
		return
	}
	ch <- prometheus.MustNewConstMetric(c.held, prometheus.GaugeValue, float64(n))
}
