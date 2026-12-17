package api_test

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// TestSearchTeams_AsksMoreThanTheServiceAnswersInSeveralCalls finds
// 1001 groups, one past what the policy service answers in one
// Evaluations call, and refuses the first and the last. A list's page
// is bounded well below that, so a search, which matches the whole
// list before it shows a few, is what asks this many. The first is
// asked in the first call and the last alone in the second: two calls
// of 1000 and 1, and each answer is matched to its own group, so both
// refused groups are hidden and the other 999 are found.
func TestSearchTeams_AsksMoreThanTheServiceAnswersInSeveralCalls(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")

	// Teams alone are searched, so every other kind is left out.
	f.decisions.EXPECT().Evaluate(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, q policydecision.Question) (policydecision.Decision, error) {
			return policydecision.Decision{Allowed: q.Action == org.ActionGroupRead}, nil
		})
	slug := createOrg(t, f, owner, "acme")
	orgGRN := grn.Org(slug)

	const total = 1001
	refused := map[string]bool{}
	for i := range total {
		name := fmt.Sprintf("g%04d", i)
		g := grn.New(slug, "group", name)
		require.NoError(t, f.orgs.CreateGroup(testCtx(t), org.NewGroup(g, name, orgGRN)))
		if i == 0 || i == total-1 {
			refused[g.String()] = true
		}
	}

	var mu sync.Mutex
	var sizes []int
	f.decisions.EXPECT().Evaluations(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, qs []policydecision.Question) ([]policydecision.Decision, error) {
			mu.Lock()
			sizes = append(sizes, len(qs))
			mu.Unlock()
			out := make([]policydecision.Decision, len(qs))
			for i, q := range qs {
				out[i] = policydecision.Decision{Allowed: !refused[q.Resource.String()]}
			}
			return out, nil
		})

	rec := f.do(t, http.MethodGet, "/orgs/"+slug+"/search?q=g&limit=20", "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var teams apigen.FoundKind
	for _, k := range decodeBody[apigen.OrgSearch](t, rec).Found {
		if k.Kind == apigen.FoundTeam {
			teams = k
		}
	}

	assert.Equal(t, []int{1000, 1}, sizes, "the questions asked in each call")
	assert.Equal(t, total-len(refused), len(teams.Objects)+teams.More, "every group but the refused two is found")
	for _, g := range teams.Objects {
		assert.NotContains(t, refused, g.Grn, "a refused group is hidden")
	}
}
