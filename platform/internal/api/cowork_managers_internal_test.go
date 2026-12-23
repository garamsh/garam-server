package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/garamsh/garam/lib/grn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
)

// candidatesStore is a page store that has so many members who may
// manage any page.
type candidatesStore struct {
	document.NodeStore
	members int
}

func (s candidatesStore) ManagerCandidates(_ context.Context, org grn.GRN, _ string, most int) ([]grn.GRN, error) {
	out := make([]grn.GRN, min(s.members, most))
	for i := range out {
		out[i] = grn.New("acme", "user", strconv.Itoa(i))
	}
	return out, nil
}

// allowAll is a policy service that allows whatever it is asked and
// counts the questions.
type allowAll struct {
	policydecision.Service
	asked *int
}

func (a allowAll) Evaluations(_ context.Context, qs []policydecision.Question) ([]policydecision.Decision, error) {
	*a.asked += len(qs)
	out := make([]policydecision.Decision, len(qs))
	for i := range out {
		out[i].Allowed = true
	}
	return out, nil
}

// TestManagersOf_AsksNoMoreThanItsBoundAndSaysWhereItCutOff holds the
// managers' read to one bounded batch, and to saying that more members
// were left than it asked about.
func TestManagersOf_AsksNoMoreThanItsBoundAndSaysWhereItCutOff(t *testing.T) {
	// Internal: the bound is the handler's own, and reaching it through
	// the surface would take that many members of a live organization.
	for _, c := range []struct {
		members int
		partial bool
	}{{managersAsked, false}, {managersAsked + 1, true}} {
		asked := 0
		s := &Server{cowork: candidatesStore{members: c.members}, decisions: allowAll{asked: &asked}}
		r := httptest.NewRequest(http.MethodGet, "/", nil)

		managers, partial, err := s.managersOf(r, &caller{org: grn.New("acme", "org", "acme")}, "page")

		require.NoError(t, err)
		assert.Len(t, managers, managersAsked)
		assert.Equal(t, managersAsked, asked)
		assert.Equal(t, c.partial, partial, "%d members", c.members)
	}
}
