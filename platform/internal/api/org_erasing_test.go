package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// slowServices answer done once done is set. They count how often they
// were asked, and run then, where set, as they are.
type slowServices struct {
	done  atomic.Bool
	asked atomic.Int32
	then  func(grn.GRN)
}

func (s *slowServices) Ask(_ context.Context, of orgservice.Subject) (bool, error) {
	s.asked.Add(1)
	if s.then != nil {
		s.then(of.GRN)
	}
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
	_, err := f.server.FinishErasing(t.Context())
	require.NoError(t, err)
	assert.NotEqual(t, http.StatusOK, f.do(t, "GET", "/orgs/"+slug, "", owner).Code)
}

// An organization an hour into being erased is counted as stuck, and past
// the half hour its services are not asked again.
func TestDeleteOrg_OneErasedTooLongIsCountedAndItsServicesNotAsked(t *testing.T) {
	f := newFixture(t)
	f.answers(func(policydecision.Question) (bool, error) { return true, nil })
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	services := &slowServices{}
	f.server.WithErasing(services)
	f.do(t, "DELETE", "/orgs/"+slug, "", owner)
	f.orgs.deleteErr = orgservice.ErrStillErasing
	pass := func(ago time.Duration) (int, int32) {
		f.orgs.erasingSince = time.Now().Add(-ago)
		before := services.asked.Load()
		stuck, err := f.server.FinishErasing(t.Context())
		require.NoError(t, err, "waiting for a service is no failure")
		return stuck, services.asked.Load() - before
	}

	stuck, asked := pass(time.Minute)
	assert.Equal(t, 0, stuck)
	assert.EqualValues(t, 1, asked)
	stuck, asked = pass(45 * time.Minute)
	assert.Equal(t, 0, stuck)
	assert.EqualValues(t, 0, asked)
	stuck, _ = pass(2 * time.Hour)
	assert.Equal(t, 1, stuck)
}

// A deletion another process finished is a deletion that succeeded.
func TestDeleteOrg_OneFinishedMeanwhileSucceeds(t *testing.T) {
	f := newFixture(t)
	f.answers(func(policydecision.Question) (bool, error) { return true, nil })
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	services := &slowServices{then: func(g grn.GRN) { require.NoError(t, f.orgs.DeleteOrg(t.Context(), g)) }}
	services.done.Store(true)
	f.server.WithErasing(services)

	rec := f.do(t, "DELETE", "/orgs/"+slug, "", owner)

	assert.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	// The list still names it, as one read before it went would.
	_, err := f.server.FinishErasing(t.Context())
	assert.NoError(t, err)
}
