package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/outside"
)

const pagesRoute = "GET /v1/orgs/{org}/cowork/pages"

// servedRun answers route to a run with what handler writes.
func servedRun(route string, run botrun.Standing, handler func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
	rec, s := httptest.NewRecorder(), &Server{}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Pattern = route
	WithOutsideWords(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := s.enterRun(r, run); err != nil {
			writeError(w, err)
			return
		}
		handler(w, r)
	})).ServeHTTP(rec, r)
	return rec
}

// TestWithOutsideWords_HoldsBackWhatNobodySaidTheMarkOf holds that a route
// that forgets the mark gives a run nothing, and that everything else
// passes.
func TestWithOutsideWords_HoldsBackWhatNobodySaidTheMarkOf(t *testing.T) {
	run := botrun.Standing{ID: "r", Kind: botrun.KindChat, Outside: true}
	forgets := func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, "their words") }

	rec := servedRun(pagesRoute, run, forgets)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "their words")
	rec = servedRun(pagesRoute, run, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("their words")) })
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "their words")

	for name, rec := range map[string]*httptest.ResponseRecorder{
		"no run":                            servedRun(pagesRoute, botrun.Standing{}, forgets),
		"a route that gives nobody's words": servedRun("PUT /v1/orgs/{org}/registered-bots/{bot}/presence", run, forgets),
		"a route marked whole":              servedRun("GET /v1/orgs/{org}/cowork/pages/{page}/task", run, forgets),
		"one that said it": servedRun(pagesRoute, run, func(w http.ResponseWriter, r *http.Request) {
			saysOwn(r)
			forgets(w, r)
		}),
	} {
		assert.Equal(t, http.StatusOK, rec.Code, name)
		assert.Contains(t, rec.Body.String(), "their words", name)
	}
	assert.Equal(t, http.StatusNoContent, servedRun(pagesRoute, run, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusNoContent, nil) }).Code)
	assert.Equal(t, http.StatusNotFound, servedRun(pagesRoute, run, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusNotFound, nil) }).Code)
}

// TestEnterRun_ARouteOutsideTheTableIsMarkedWhole, and a run is not served
// without the place its mark is kept in.
func TestEnterRun_ARouteOutsideTheTableIsMarkedWhole(t *testing.T) {
	given := func(http.ResponseWriter, *http.Request) { t.Error("it was answered") }
	rec := servedRun("GET /v1/of-tomorrow", botrun.Standing{ID: "r", Kind: botrun.KindWait, Outside: true}, given)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "bot.outside_words")
	rec = servedRun("GET /v1/of-tomorrow", botrun.Standing{ID: "r", Kind: botrun.KindChat}, given)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code, "nothing keeps the mark")

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	require.ErrorIs(t, (&Server{}).enterRun(r, botrun.Standing{ID: "r"}), errRunUnread)
	assert.Empty(t, outside.Writer(r.Context()))
}
