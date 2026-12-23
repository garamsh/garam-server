//go:build policyservice

package integration_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// TestDocumentAccess_AnErrandIsTheAssigneesUnlessAPolicyForbidsIt holds
// ADR-0395 decision 11 against the real policy: a member's role lets
// them have a bot of their own do a task of theirs, whoever is not its
// assignee is refused, a policy that forbids it refuses the assignee,
// and the task says which of these the caller is told.
func TestDocumentAccess_AnErrandIsTheAssigneesUnlessAPolicyForbidsIt(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	id := w.page("Ship", "page")["id"].(string)
	status, task := w.assign("ada", id, w.user("bob").String())
	require.Equal(t, http.StatusOK, status, task)
	bots := postgres.New(w.pool)
	bot := declarePersonal(t, bots, w.user("bob"), "Scout")
	adas := declarePersonal(t, bots, w.user("ada"), "Clerk")
	pick := func(who string, bot botrecord.PersonalBot) (int, map[string]any) {
		return w.as(who, http.MethodPut, tasks+"/"+id+"/errand", map[string]any{
			"id": uuid.NewString(), "bot": bot.GRN.String(), "over": task["last"].(map[string]any)["id"],
		})
	}
	status, out := pick("ada", adas)
	require.Equal(t, http.StatusForbidden, status, out)
	assert.Equal(t, "cowork.task_party", reason(out))
	status, out = pick("ada", bot)
	require.Equal(t, http.StatusNotFound, status, out)

	status, out = pick("bob", bot)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "yes", out["mayErrand"])
	errand := out["errand"].(map[string]any)
	assert.Equal(t, "waiting", errand["state"])
	assert.Equal(t, "Scout", errand["bot"].(map[string]any)["name"])
	assert.Contains(t, errand, "since")

	_, out = w.as("ada", http.MethodGet, pages+"/"+id+"/task", nil)
	errand = out["errand"].(map[string]any)
	assert.NotContains(t, errand, "since")
	assert.NotContains(t, errand, "run")
	assert.Equal(t, "not_assignee", out["mayErrand"])

	status, _ = w.as("bob", http.MethodDelete, tasks+"/"+id+"/errand", nil)
	require.Equal(t, http.StatusNoContent, status)

	_, task = w.as("bob", http.MethodGet, pages+"/"+id+"/task", nil)
	require.Equal(t, "yes", task["mayErrand"], "control: nothing forbids it yet")
	w.guards("no-errand-on-ship", `forbid (principal, action == Iam::Action::"document.errand", resource == Iam::Document::"`+
		grn.New("acme", "document", id).String()+`");`)
	status, out = pick("bob", bot)
	require.Equal(t, http.StatusForbidden, status, out)
	assert.Equal(t, "cowork.errand_forbidden", reason(out))
	_, out = w.as("bob", http.MethodGet, pages+"/"+id+"/task", nil)
	assert.Equal(t, "forbidden", out["mayErrand"])
}
