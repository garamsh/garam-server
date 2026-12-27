package operator_test

import (
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/grn"
)

func operatorGRN(org, id string) grn.GRN {
	return grn.New(org, operator.ServiceType, id)
}

func botGRN(org, id string) grn.GRN {
	return grn.New(org, "bot", id)
}
