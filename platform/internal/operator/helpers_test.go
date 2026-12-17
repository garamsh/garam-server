package operator_test

import (
	"time"

	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/grn"
)

func operatorGRN(org, id string) grn.GRN {
	return grn.New(org, operator.ServiceType, id)
}

func botGRN(org, id string) grn.GRN {
	return grn.New(org, "bot", id)
}

// clock is a time a test holds still and moves itself.
type clock struct{ at time.Time }

func (c *clock) now() time.Time { return c.at }
