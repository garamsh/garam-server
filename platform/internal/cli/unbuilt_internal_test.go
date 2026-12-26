package cli

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/api"
)

// Internal: apiHandler is the composition root's. A skill is made on
// this path and not yet listed, which the mux alone answers 405.
func TestAPIHandler_AnUnbuiltMethodOfAServedPathIsNotFound(t *testing.T) {
	srv := api.NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, api.Config{SessionTTL: time.Hour})
	var out lines
	rec := httptest.NewRecorder()

	recordingObservability(&out).apiHandler(srv, nil).ServeHTTP(rec,
		httptest.NewRequest(http.MethodGet, "/v1/orgs/acme/skills", nil))

	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, "404 page not found\n", rec.Body.String())
}
