package api

import (
	"net/http"
	"strconv"
	"time"
)

// Deprecation is when a route of this surface was deprecated and when
// it stops answering (ADR-0327). Sunset is at least deprecationNotice
// after Since.
type Deprecation struct {
	Since  time.Time
	Sunset time.Time
}

// deprecationNotice is the shortest time a deprecated route keeps
// answering after it is marked (ADR-0327).
const deprecationNotice = 90 * 24 * time.Hour

// deprecatedRoutes is the surface's table of deprecated routes, keyed
// by the route pattern the router matched (`GET /v1/orgs/{org}`). It is
// empty: nothing under /v1 is deprecated yet. A route enters it in the
// change that marks the operation `deprecated: true` in
// api/openapi.yaml, and leaves it with the route.
var deprecatedRoutes = map[string]Deprecation{}

// Deprecations marks every answer of a deprecated route of this
// surface with its Deprecation and Sunset headers.
func Deprecations(next http.Handler) http.Handler {
	return WithDeprecations(deprecatedRoutes)(next)
}

// WithDeprecations answers a route table names with
// `Deprecation: @<unix seconds>` (RFC 9745), the time it was
// deprecated, and `Sunset: <HTTP-date>` (RFC 8594), the time it stops
// answering. The route is the pattern the router matched, so it runs
// behind the router, where r.Pattern is set; a route the table does
// not name is answered untouched.
func WithDeprecations(table map[string]Deprecation) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if d, ok := table[r.Pattern]; ok {
				w.Header().Set("Deprecation", "@"+strconv.FormatInt(d.Since.Unix(), 10))
				w.Header().Set("Sunset", d.Sunset.UTC().Format(http.TimeFormat))
			}
			next.ServeHTTP(w, r)
		})
	}
}
