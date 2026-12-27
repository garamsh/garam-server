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

// TestStartBotWorkspace_WritesTheWordOfOneWhoMayPlaceTheBot holds the
// start route (garam-bot ADR 0093): a member without iam:bot.place on
// the bot's instance is refused 403, a bot whose workspace its place did
// not stop is 409, a bot declared nowhere 404, and the owner's word is
// written as the bot's spec.workspaceStart at its next generation.
func TestStartBotWorkspace_WritesTheWordOfOneWhoMayPlaceTheBot(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	var placed []policydecision.Question
	f.answers(func(q policydecision.Question) (bool, error) {
		if q.Action == org.ActionBotPlace {
			placed = append(placed, q)
		}
		return q.Subject != userGRNOf("member-sub") || q.Action != org.ActionBotPlace, nil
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
	keepDefinitionsRelease(f, place, bot.DeclarationsRelease)
	stopped := bot.Availability{
		Bot: bot.BotGRN(slug, "rev"), Place: place, Since: time.Now(), Version: 2,
		Verdict: bot.Verdict{Status: bot.AvailabilityFalse, Reason: bot.ReasonEgressLimit},
	}
	path := "/orgs/" + slug + "/bots/rev/start"

	f.availability.set(stopped)
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", path, "", member).Code, "a member without iam:bot.place")
	require.Len(t, placed, 1)
	assert.Equal(t, instance, placed[0].Resource.String(), "decided on the bot's instance")

	running := stopped
	running.Verdict = bot.Verdict{Status: bot.AvailabilityTrue, Reason: "Available"}
	f.availability.set(running)
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", path, "", owner).Code, "a bot its place did not stop")

	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", "/orgs/"+slug+"/bots/nobody/start", "", owner).Code)

	f.availability.set(stopped)
	asked := time.Now().UTC().Truncate(time.Second)
	rec = f.do(t, "POST", path, "", owner)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	held, err := f.declared.GetDeclaration(testCtx(t), place, "rev")
	require.NoError(t, err)
	assert.Equal(t, int64(2), held.Generation)
	var object struct {
		Spec struct {
			WorkspaceStart time.Time `json:"workspaceStart"`
		} `json:"spec"`
	}
	require.NoError(t, json.Unmarshal(held.Object.JSON(), &object))
	assert.False(t, object.Spec.WorkspaceStart.Before(asked), "the word is the time it was given")

	full := stopped
	full.Verdict = bot.Verdict{Status: bot.AvailabilityFalse, Reason: bot.ReasonDiskFull}
	f.availability.set(full)
	rec = f.do(t, "POST", path, "", owner)
	require.Equal(t, http.StatusNoContent, rec.Code, "a Machine stopped for a full disk (garam#2941)")
	held, err = f.declared.GetDeclaration(testCtx(t), place, "rev")
	require.NoError(t, err)
	assert.Equal(t, int64(3), held.Generation)
}
