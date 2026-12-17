package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/api"
)

// TestWithDeprecations_MarksOnlyTheRoutesItNames serves two routes
// through a router, since the table is keyed by the pattern the router
// matched: the one the table names answers with both headers, and the
// one it does not is the control that the headers are not on every
// answer.
func TestWithDeprecations_MarksOnlyTheRoutesItNames(t *testing.T) {
	since := time.Date(2027, 1, 4, 9, 30, 0, 0, time.FixedZone("KST", 9*60*60))
	sunset := since.Add(90 * 24 * time.Hour)
	mark := api.WithDeprecations(map[string]api.Deprecation{
		"GET /v1/orgs/{org}": {Since: since, Sunset: sunset},
	})
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux := http.NewServeMux()
	mux.Handle("GET /v1/orgs/{org}", mark(ok))
	mux.Handle("GET /v1/orgs", mark(ok))

	deprecated := httptest.NewRecorder()
	mux.ServeHTTP(deprecated, httptest.NewRequest(http.MethodGet, "/v1/orgs/acme", nil))
	assert.Equal(t, http.StatusOK, deprecated.Code)
	assert.Equal(t, "@1799022600", deprecated.Header().Get("Deprecation"))
	assert.Equal(t, "Sun, 04 Apr 2027 00:30:00 GMT", deprecated.Header().Get("Sunset"))

	current := httptest.NewRecorder()
	mux.ServeHTTP(current, httptest.NewRequest(http.MethodGet, "/v1/orgs", nil))
	assert.Equal(t, http.StatusOK, current.Code)
	assert.Empty(t, current.Header().Values("Deprecation"))
	assert.Empty(t, current.Header().Values("Sunset"))
}
