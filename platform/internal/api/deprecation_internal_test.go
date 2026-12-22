package api

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	garamapi "github.com/garamsh/garam/api"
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

// TestDeprecatedRoutes_NameEveryDeprecatedCoworkOperation holds the
// table to the specification: each Cowork operation the specification
// marks deprecated is in the table, so the old node family answers over
// the pages with its Sunset (ADR-0363), and the table names nothing the
// specification does not mark.
func TestDeprecatedRoutes_NameEveryDeprecatedCoworkOperation(t *testing.T) {
	var doc struct {
		Paths map[string]map[string]struct {
			Deprecated bool `yaml:"deprecated"`
		} `yaml:"paths"`
	}
	require.NoError(t, yaml.Unmarshal(garamapi.OpenAPI, &doc))
	marked := map[string]bool{}
	for path, methods := range doc.Paths {
		if !strings.Contains(path, "/cowork/") {
			continue
		}
		for method, op := range methods {
			if op.Deprecated {
				marked[strings.ToUpper(method)+" "+path] = true
			}
		}
	}
	require.NotEmpty(t, marked)
	for route := range marked {
		assert.Contains(t, deprecatedRoutes, route, "marked deprecated by the specification")
	}
	for route := range deprecatedRoutes {
		assert.True(t, marked[route], "%s is not marked deprecated by the specification", route)
	}
}
