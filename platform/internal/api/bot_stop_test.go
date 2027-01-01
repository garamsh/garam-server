package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// TestStopBotWorkspace_HoldsTheBotUntilOneWhoMayPlaceItStartsIt holds
// the stop and the start of a running bot (garam-bot ADR 0154): a
// member without iam:bot.place on the bot's instance can do neither, a
// cluster that does not stop a bot is 409 with nothing written, and a
// bot that was stopped is started whatever its place reported last.
func TestStopBotWorkspace_HoldsTheBotUntilOneWhoMayPlaceItStartsIt(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	var placed []string
	f.answers(func(q policydecision.Question) (bool, error) {
		if q.Action != org.ActionBotPlace {
			return true, nil
		}
		placed = append(placed, q.Resource.String())
		return q.Subject != userGRNOf("member-sub"), nil
	})
	member := f.sessionCookieFor(t, "member-sub", "Member")
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRNOf(slug), userGRNOf("member-sub"), org.RoleMember)))
	installConnector(t, f, slug, owner)
	rec := f.do(t, "POST", connectorPath(slug)+"/instances", `{}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code)
	instance := decodeBody[apigen.CreatedInstance](t, rec).Instance.Grn
	f.declare(t, instance, "rev", "reviewer")
	place, err := grn.Parse(instance)
	require.NoError(t, err)
	f.availability.set(bot.Availability{
		Bot: bot.BotGRN(slug, "rev"), Place: place, Since: time.Now(), Version: 2,
		Verdict: bot.Verdict{Status: bot.AvailabilityTrue, Reason: "Available"},
	})
	stop, start := "/orgs/"+slug+"/bots/rev/stop", "/orgs/"+slug+"/bots/rev/start"
	held := func() (generation int64, words struct{ WorkspaceStop, WorkspaceStart time.Time }) {
		t.Helper()
		d, err := f.declared.GetDeclaration(testCtx(t), place, "rev")
		require.NoError(t, err)
		object := struct{ Spec any }{&words}
		require.NoError(t, json.Unmarshal(d.Object.JSON(), &object))
		return d.Generation, words
	}

	keepDefinitionsRelease(f, place, bot.DeclarationsRelease)
	rec = f.do(t, "POST", stop, "", owner)
	assert.Equal(t, http.StatusConflict, rec.Code, "a cluster that would leave the bot running")
	assert.Contains(t, rec.Body.String(), bot.ReasonClusterUpdateNeeded)
	assert.Contains(t, rec.Body.String(), bot.StopRelease)
	keepDefinitionsRelease(f, place, bot.StopRelease)
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", "/orgs/"+slug+"/bots/nobody/stop", "", owner).Code)
	placed = nil
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", stop, "", member).Code, "a member without iam:bot.place")
	assert.Equal(t, []string{instance}, placed, "decided on the bot's instance")
	generation, _ := held()
	assert.Equal(t, int64(1), generation, "no refused stop writes")

	rec = f.do(t, "POST", stop, "", owner)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	generation, words := held()
	assert.Equal(t, int64(2), generation)
	assert.False(t, words.WorkspaceStop.IsZero())
	assert.Equal(t, http.StatusNoContent, f.do(t, "POST", stop, "", owner).Code, "a bot that is stopped already")
	generation, _ = held()
	assert.Equal(t, int64(2), generation)

	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", start, "", member).Code, "a member without iam:bot.place")
	rec = f.do(t, "POST", start, "", owner)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	generation, words = held()
	assert.Equal(t, int64(3), generation)
	assert.True(t, words.WorkspaceStart.After(words.WorkspaceStop), "the start is the later word")
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", start, "", owner).Code, "a bot nobody stopped")
}
