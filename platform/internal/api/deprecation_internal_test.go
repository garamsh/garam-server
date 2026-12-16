package api

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestDeprecatedRoutes_GiveTheNoticeThePolicyPromises holds every entry
// of the surface's table to the notice ADR-0327 promises a caller: a
// route keeps answering at least ninety days after it is marked.
func TestDeprecatedRoutes_GiveTheNoticeThePolicyPromises(t *testing.T) {
	// Internal: the table is the surface's own and is not exported.
	for route, d := range deprecatedRoutes {
		assert.GreaterOrEqual(t, d.Sunset.Sub(d.Since), deprecationNotice, route)
	}
}
