package api_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/policydecision"
)

// A run with somebody else asking in it reads nothing they may
// not (ADR-0475 decision 6), whatever the route asks the policy service.
func TestRun_ARouteRefusesWhatWhoAskedMayNot(t *testing.T) {
	d := newRunReading(t)
	reader := userGRNOf("reader-sub")
	d.runs.askers = []string{userGRNOf("member-sub").String(), reader.String()}
	d.f.probe = func(q policydecision.Question) bool { return q.Subject != reader }
	d.f.grants = d.f.probe

	path := "/cowork/pages/" + cleanPage
	rec := d.as(t, byItself, http.MethodGet, path, "")
	assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, rec.Code, rec.Body.String())
	// The owner's turn is bound the same way where another asked in it.
	rec = d.as(t, byPerson, http.MethodGet, path, "")
	assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, rec.Code, rec.Body.String())
	d.runs.askers = []string{userGRNOf("member-sub").String()}
	rec = d.as(t, byPerson, http.MethodGet, path, "")
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}
