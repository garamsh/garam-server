package api

import (
	"net/http"
	"strconv"
	"time"
)

// deprecatedNodes is the deprecation of the Cowork node operations,
// which the page operations replace (ADR-0363 decision 1): marked on
// 2026-12-21, answering for 90 days, until 2027-03-21.
var deprecatedNodes = Deprecation{
	Since:  time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC),
	Sunset: time.Date(2027, time.March, 21, 0, 0, 0, 0, time.UTC),
}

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
// by the route pattern the router matched (`GET /v1/orgs/{org}`). A
// route enters it in the change that marks the operation `deprecated:
// true` in api/openapi.yaml, and leaves it with the route.
var deprecatedRoutes = map[string]Deprecation{
	"GET /v1/orgs/{org}/cowork/nodes":                                       deprecatedNodes, // ListCoworkNodes
	"POST /v1/orgs/{org}/cowork/nodes":                                      deprecatedNodes, // CreateCoworkNode
	"GET /v1/orgs/{org}/cowork/nodes/{node}":                                deprecatedNodes, // GetCoworkNode
	"PATCH /v1/orgs/{org}/cowork/nodes/{node}":                              deprecatedNodes, // ChangeCoworkNode
	"DELETE /v1/orgs/{org}/cowork/nodes/{node}":                             deprecatedNodes, // TrashCoworkNode
	"POST /v1/orgs/{org}/cowork/nodes/{node}/live/updates":                  deprecatedNodes, // PushCoworkLive
	"POST /v1/orgs/{org}/cowork/nodes/{node}/move":                          deprecatedNodes, // MoveCoworkNode
	"POST /v1/orgs/{org}/cowork/nodes/{node}/restore":                       deprecatedNodes, // RestoreCoworkNode
	"GET /v1/orgs/{org}/cowork/nodes/{node}/versions":                       deprecatedNodes, // ListCoworkNodeVersions
	"GET /v1/orgs/{org}/cowork/nodes/{node}/versions/{version}":             deprecatedNodes, // GetCoworkNodeVersion
	"PUT /v1/orgs/{org}/cowork/nodes/{node}/file":                           deprecatedNodes, // PutCoworkFile
	"GET /v1/orgs/{org}/cowork/search":                                      deprecatedNodes, // SearchCowork
	"GET /v1/orgs/{org}/cowork/nodes/{node}/backlinks":                      deprecatedNodes, // ListCoworkBacklinks
	"GET /v1/orgs/{org}/cowork/memory/{bot}":                                deprecatedNodes, // ListCoworkMemory
	"POST /v1/orgs/{org}/cowork/memory/{bot}":                               deprecatedNodes, // RememberCowork
	"GET /v1/orgs/{org}/cowork/memory/{bot}/{node}":                         deprecatedNodes, // GetCoworkMemory
	"PATCH /v1/orgs/{org}/cowork/memory/{bot}/{node}":                       deprecatedNodes, // ChangeCoworkMemory
	"GET /v1/orgs/{org}/cowork/tree":                                        deprecatedNodes, // GetCoworkTree
	"GET /v1/orgs/{org}/cowork/pins":                                        deprecatedNodes, // ListCoworkPins
	"POST /v1/orgs/{org}/cowork/nodes/{node}/room/meetings":                 deprecatedNodes, // StartCoworkMeeting
	"POST /v1/orgs/{org}/cowork/nodes/{node}/room/meetings/{meeting}/todos": deprecatedNodes, // AddCoworkMeetingTodo
	"GET /v1/orgs/{org}/cowork/my-schedule":                                 deprecatedNodes, // ListMyCoworkSchedule
	"GET /v1/orgs/{org}/cowork/my-todos":                                    deprecatedNodes, // ListMyCoworkTodos
	"POST /v1/orgs/{org}/registered-bots/{bot}/cowork/nodes/{node}/runs":    deprecatedNodes, // RecordCoworkTodoRun
}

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
