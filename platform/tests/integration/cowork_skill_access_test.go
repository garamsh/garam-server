//go:build policyservice

package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/registration"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/seat"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
)

// seatedBot puts a bot of bob's in a seat and makes "bot" the caller
// that holds its registration's credential. It answers the seat's skills
// path.
func (w *accessWorld) seatedBot() string {
	w.t.Helper()
	ctx := context.Background()
	seats := seatpg.New(w.pool, keySpace(w.t, w.pool))
	made, err := seats.Create(ctx, w.acme, w.user("ada"), seat.Draft{Terms: seatTerms, InstructionsShown: true})
	require.NoError(w.t, err)
	asked, err := seats.Ask(ctx, w.acme, made.GRN, w.user("ada"), w.user("bob"), made.Last.Number, nil)
	require.NoError(w.t, err)
	mine, err := seats.Accept(ctx, w.acme, w.user("bob"), asked.Request.ID, acceptance(asked.Last.Number, laptop))
	require.NoError(w.t, err)
	credential, err := registration.NewCredential()
	require.NoError(w.t, err)
	require.NoError(w.t, registrationpg.New(w.pool, keySpace(w.t, w.pool)).IssueCredential(ctx, mine.Bot, credential.Hash))
	w.rp.deliver(w.t)
	w.tokens["bot"] = credential.Token
	return "/v1/orgs/acme/seats/" + made.GRN.Identifier + "/skills"
}

// TestDocumentAccess_OrgSkillsReachASeatsBotUntilItsOwnerIsSuspended
// holds ADR-0429 decisions 6 and 8 and ADR-0366 decision 2 from the
// routes to the rows.
func TestDocumentAccess_OrgSkillsReachASeatsBotUntilItsOwnerIsSuspended(t *testing.T) {
	ctx := context.Background()
	w := newAccessWorld(t)
	base := w.seatedBot()
	id, at := w.written("Refunds", "Ask first.\n")
	status, out := w.apply("ada", id, at, 0, skillsAll)
	require.Equal(t, http.StatusCreated, status, out)
	const list = "/v1/orgs/acme/bot-skills"
	accept := func(who string, version int) (int, map[string]any) {
		return w.as(who, http.MethodPost, base+"/acceptance",
			map[string]any{"items": []any{map[string]any{"skill": id, "version": version}}})
	}
	given := func() []any {
		status, out := w.as("bot", http.MethodGet, list, nil)
		require.Equal(t, http.StatusOK, status, out)
		return out["items"].([]any)
	}
	rows := func() int { return countRows(t, w.pool, `SELECT count(*) FROM org_skill_acceptances`) }

	status, out = accept("bot", 1)
	assert.Equal(t, http.StatusUnauthorized, status, "the route is a person's own: %v", out)
	assert.Zero(t, rows())
	assert.Empty(t, given(), "nothing is accepted yet")
	status, out = accept("bob", 1)
	require.Equal(t, http.StatusNoContent, status, out)
	require.Len(t, given(), 1)
	status, out = w.as("bot", http.MethodGet, list+"/"+id, nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "Ask first.\n", out["body"])

	_, err := orgpg.New(w.pool).SuspendMember(ctx, w.acme, w.user("bob"), "")
	require.NoError(t, err)
	w.rp.deliver(t)
	at = w.write(id, "Ask twice.\n")
	status, out = w.apply("ada", id, at, 1, nil)
	require.Equal(t, http.StatusCreated, status, out)

	status, out = w.as("bot", http.MethodGet, list, nil)
	if status == http.StatusOK {
		assert.Empty(t, out["items"])
	}
	status, out = w.as("bot", http.MethodGet, list+"/"+id, nil)
	assert.NotEqual(t, http.StatusOK, status, "%v", out)
	status, out = w.as("bob", http.MethodGet, base, nil)
	assert.NotEqual(t, http.StatusOK, status, "%v", out)
	assert.NotContains(t, out, "items")
	status, out = accept("bob", 2)
	assert.NotEqual(t, http.StatusNoContent, status, "%v", out)
	assert.Equal(t, 1, rows())

	_, err = orgpg.New(w.pool).ResumeMember(ctx, w.acme, w.user("bob"), "")
	require.NoError(t, err)
	w.rp.deliver(t)
	status, out = w.as("bot", http.MethodGet, list+"/"+id, nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "Ask first.\n", out["body"])
}

// TestDocumentAccess_OrgSkillsAreNoneOfAnErrands holds that the token
// of an errand reads and accepts no skill.
func TestDocumentAccess_OrgSkillsAreNoneOfAnErrands(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	base := w.seatedBot()
	id, at := w.written("Refunds", "Ask first.\n")
	status, out := w.apply("ada", id, at, 0, skillsAll)
	require.Equal(t, http.StatusCreated, status, out)
	page := w.page("Ship", "page")["id"].(string)
	status, out = w.assign("ada", page, w.user("bob").String())
	require.Equal(t, http.StatusOK, status, out)
	r := w.begins(page)

	for _, call := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/v1/orgs/acme/bot-skills", nil},
		{http.MethodGet, "/v1/orgs/acme/bot-skills/" + id, nil},
		{http.MethodGet, base, nil},
		{http.MethodPost, base + "/acceptance", map[string]any{"items": []any{map[string]any{"skill": id, "version": 1}}}},
	} {
		status, out := r.asRun(call.method, call.path, call.body)
		assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, status, "%s %s: %v", call.method, call.path, out)
	}
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM org_skill_acceptances`))
}
