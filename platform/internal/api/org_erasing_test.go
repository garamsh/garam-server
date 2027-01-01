package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
)

// slowServices answer done once done is set.
type slowServices struct{ done atomic.Bool }

func (s *slowServices) Ask(context.Context, orgservice.Subject) (bool, error) {
	return s.done.Load(), nil
}

// TestDeleteOrg_OneBeingErasedIsClosedUntilEveryServiceIsDone holds
// ADR-0467 decision 15: a deletion whose services have not said done
// answers org.services_busy, every other route of the organization then
// answers org.deleting, and the deletion is finished without anybody
// asking again. That the store holds a deletion back until then is
// TestErasing_AServiceThatDoesNotAnswerHoldsNoDateBack's.
func TestDeleteOrg_OneBeingErasedIsClosedUntilEveryServiceIsDone(t *testing.T) {
	f := newFixture(t)
	f.answers(func(policydecision.Question) (bool, error) { return true, nil })
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	services := &slowServices{}
	f.server.WithErasing(services)

	rec := f.do(t, "DELETE", "/orgs/"+slug, "", owner)
	assert.Contains(t, rec.Body.String(), "org.services_busy")

	mux := http.NewServeMux()
	reached := f.server.Closed(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	mux.Handle("GET /v1/orgs/{org}", reached)
	mux.Handle("DELETE /v1/orgs/{org}", reached)
	answer := func(method string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, "/v1/orgs/"+slug, nil))
		return rec
	}
	assert.Contains(t, answer(http.MethodGet).Body.String(), "org.deleting")
	assert.Equal(t, http.StatusOK, answer(http.MethodDelete).Code, "the deletion is asked again")

	assert.Equal(t, http.StatusOK, f.do(t, "GET", "/orgs/"+slug, "", owner).Code, "it stands while a service has not said done")
	services.done.Store(true)
	require.NoError(t, f.server.FinishErasing(t.Context()))
	assert.NotEqual(t, http.StatusOK, f.do(t, "GET", "/orgs/"+slug, "", owner).Code)
}
